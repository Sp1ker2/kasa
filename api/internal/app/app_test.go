package app_test

// These tests run the whole server against a real PostgreSQL, with a fake
// payment provider. They check the promises the README makes: nobody sees
// another organizer's data, the last ticket is sold once, a webhook
// delivered twice charges once, and the books always balance.
//
//	TEST_DATABASE_URL=postgres://kasa:kasa@127.0.0.1:5432/kasa_test go test ./...
//
// The database is wiped at the start. Without the variable the tests skip.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"kasa/api/internal/app"
	"kasa/api/internal/catalog"
	"kasa/api/internal/checkout"
	"kasa/api/internal/identity"
	"kasa/api/internal/ledger"
	"kasa/api/internal/orders"
	"kasa/api/internal/payments"
	"kasa/api/internal/platform/config"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
	"kasa/api/migrations"
)

// fakeProvider stands in for a payment company.
type fakeProvider struct {
	mu       sync.Mutex
	invoices []payments.Invoice
	refunds  []string
	failNext error // the next Refund call fails with it
}

func (f *fakeProvider) Name() string { return "fake" }

func (f *fakeProvider) Create(_ context.Context, inv payments.Invoice) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invoices = append(f.invoices, inv)
	return "ref-" + inv.PaymentID, "https://pay.test/" + inv.PaymentID, nil
}

func (f *fakeProvider) Webhook(http.Header, []byte) (payments.Event, error) {
	return payments.Event{}, errors.New("not used")
}

func (f *fakeProvider) Refund(_ context.Context, p payments.Payment, refundID string, _ int) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failNext; err != nil {
		f.failNext = nil
		return false, err
	}
	f.refunds = append(f.refunds, p.ID)
	return true, nil
}

var (
	a        *app.App
	provider = &fakeProvider{}
	server   *httptest.Server
	ctx      = context.Background()
	counter  atomic.Int64
)

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		fmt.Println("TEST_DATABASE_URL is not set: the tests that need PostgreSQL are skipped")
		os.Exit(0)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		panic(err)
	}
	var almighty bool
	if err := conn.QueryRow(ctx, `select rolsuper or rolbypassrls from pg_roles where rolname = current_user`).Scan(&almighty); err != nil {
		panic(err)
	}
	if almighty {
		fmt.Println("TEST_DATABASE_URL connects as a superuser; row level security does not apply to one. Use an ordinary role.")
		os.Exit(1)
	}
	if _, err := conn.Exec(ctx, `drop schema public cascade; create schema public`); err != nil {
		panic(err)
	}
	conn.Close(ctx)
	database, err := db.Open(ctx, url)
	if err != nil {
		panic(err)
	}
	if _, err := database.Migrate(ctx, migrations.Files); err != nil {
		panic(err)
	}
	cfg := config.Config{
		Env: "dev", RootDomain: "kasa.test", Scheme: "http", Secret: []byte("test-secret-test-secret-test-secret"),
		Provider: "fake", PublicAPIURL: "http://api.test", DefaultFeeBps: 500, OrderHold: 15 * time.Minute,
		MailFrom: "Каса <no-reply@kasa.test>",
	}
	a = app.New(cfg, database, provider)
	server = httptest.NewServer(a.Handler)
	code := m.Run()
	server.Close()
	database.Close()
	os.Exit(code)
}

// ── Helpers ───────────────────────────────────────────────────────────────

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type shop struct {
	org    tenancy.Organizer
	owner  *client
	event  string
	ticket string // the id of its one ticket type
}

// newShop makes an active organizer with one published event.
func newShop(t *testing.T, seats, price int) shop {
	t.Helper()
	n := counter.Add(1)
	s := shop{event: web.NewID(), ticket: web.NewID()}
	email := fmt.Sprintf("owner%d@kasa.test", n)
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		user, err := identity.Create(ctx, tx, email, "Власник", "long-password-1", nil)
		if err != nil {
			return err
		}
		if s.org, err = tenancy.Create(ctx, tx, fmt.Sprintf("shop-%d", n), "Крамниця", email, 500, "active"); err != nil {
			return err
		}
		if err := tenancy.AddMember(ctx, tx, s.org.ID, user.ID, tenancy.Owner); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update organizers set iban = 'UA703052995985640109789072095' where id = $1`, s.org.ID); err != nil {
			return err
		}
		s.org.IBAN = "UA703052995985640109789072095"
		if _, err := tx.Exec(ctx, `insert into events (id, organizer_id, slug, title, venue, city, starts_at, status)
			values ($1, $2, 'koncert', 'Концерт', 'Клуб', 'Київ', now() + interval '10 days', 'published')`, s.event, s.org.ID); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into ticket_types (id, organizer_id, event_id, name, price, capacity)
			values ($1, $2, $3, 'Вхідний', $4, $5)`, s.ticket, s.org.ID, s.event, price, seats)
		return err
	}))
	s.owner = login(t, email, "long-password-1")
	return s
}

func (s shop) place(quantity int) (orders.Order, error) {
	return a.Checkout.Place(ctx, s.org, checkout.Request{
		EventID: s.event, Email: "buyer@example.com", Name: "Покупець",
		Items: []checkout.Want{{TypeID: s.ticket, Quantity: quantity}},
	})
}

// invoice opens a payment for an order and returns our payment id.
func (s shop) invoice(t *testing.T, o orders.Order) string {
	t.Helper()
	_, err := a.Payments.Start(ctx, s.org.ID, o.ID, o.Total, "test", "http://kasa.test/back", time.Minute)
	must(t, err)
	var id string
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `select id from payments where order_id = $1 order by created_at desc limit 1`, o.ID).Scan(&id)
	}))
	return id
}

// webhook delivers an event as the provider would.
func webhook(eventID, kind, paymentID string, amount int) error {
	return a.Payments.Receive(ctx, payments.Event{ID: eventID, Kind: kind, PaymentID: paymentID, Amount: amount}, []byte(`{}`))
}

func (s shop) buy(t *testing.T, quantity int) orders.Order {
	t.Helper()
	o, err := s.place(quantity)
	must(t, err)
	must(t, webhook("paid-"+o.ID, payments.Succeeded, s.invoice(t, o), o.Total))
	return o
}

func scalar[T any](t *testing.T, sql string, args ...any) (v T) {
	t.Helper()
	must(t, a.DB.System(ctx, func(tx db.Tx) error { return tx.QueryRow(ctx, sql, args...).Scan(&v) }))
	return v
}

func (s shop) seats(t *testing.T) (sold, held int) {
	t.Helper()
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `select sold, held from ticket_types where id = $1`, s.ticket).Scan(&sold, &held)
	}))
	return
}

// drain runs the background jobs that are ready now.
func drain() {
	for a.Queue.RunOne(ctx) {
	}
}

// client is a browser with a cookie jar.
type client struct{ http *http.Client }

func newClient() *client {
	jar, _ := cookiejar.New(nil)
	return &client{http: &http.Client{Jar: jar}}
}

func login(t *testing.T, email, password string) *client {
	t.Helper()
	c := newClient()
	if status, body := c.do("POST", "/api/auth/login", map[string]string{"email": email, "password": password}, nil); status != 200 {
		t.Fatalf("login: %d %s", status, body)
	}
	return c
}

// do sends a request and decodes a JSON answer into out, if given.
func (c *client) do(method, path string, in, out any, headers ...string) (int, string) {
	var body io.Reader
	if in != nil {
		raw, _ := json.Marshal(in)
		body = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, server.URL+path, body)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode/100 == 2 {
		json.Unmarshal(raw, out)
	}
	return res.StatusCode, string(raw)
}

// ── Isolation ─────────────────────────────────────────────────────────────

func TestDatabaseHidesOtherOrganizers(t *testing.T) {
	mine, theirs := newShop(t, 10, 100_00), newShop(t, 10, 100_00)
	theirs.buy(t, 2)

	count := func(run func(func(db.Tx) error) error, table string) (n int) {
		must(t, run(func(tx db.Tx) error { return tx.QueryRow(ctx, "select count(*) from "+table).Scan(&n) }))
		return
	}
	asMe := func(fn func(db.Tx) error) error { return a.DB.Tenant(ctx, mine.org.ID, fn) }
	asThem := func(fn func(db.Tx) error) error { return a.DB.Tenant(ctx, theirs.org.ID, fn) }
	for _, table := range []string{"orders", "order_items", "payments", "tickets"} {
		// No WHERE at all: the database itself does the filtering.
		if n := count(asMe, table); n != 0 {
			t.Errorf("%s: I see %d rows of another organizer", table, n)
		}
		if n := count(asThem, table); n == 0 {
			t.Errorf("%s: the owner sees nothing", table)
		}
	}
	if n := count(asMe, "events"); n != 1 {
		t.Errorf("events: want only my 1, got %d", n)
	}

	// Writing into another organizer is refused too.
	err := a.DB.Tenant(ctx, mine.org.ID, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `insert into promo_codes (id, organizer_id, code, percent) values ($1, $2, 'STEAL', 100)`,
			web.NewID(), theirs.org.ID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("insert into a foreign organizer: %v", err)
	}
	err = a.DB.Tenant(ctx, mine.org.ID, func(tx db.Tx) error {
		tag, err := tx.Exec(ctx, `update ticket_types set price = 1 where id = $1`, theirs.ticket)
		if err == nil && tag.RowsAffected() != 0 {
			return errors.New("changed a foreign price")
		}
		return err
	})
	must(t, err)
}

func TestCabinetOfAnotherOrganizerDoesNotExist(t *testing.T) {
	mine, theirs := newShop(t, 10, 100_00), newShop(t, 10, 100_00)
	order := theirs.buy(t, 1)
	for _, path := range []string{"", "/orders", "/events", "/finance", "/team", "/domains", "/orders/" + order.ID, "/events/" + theirs.event} {
		if status, _ := mine.owner.do("GET", "/api/admin/"+theirs.org.ID+path, nil, nil); status != 404 {
			t.Errorf("GET %s of a foreign cabinet: %d, want 404", path, status)
		}
	}
	// My own cabinet, but an id that belongs to them.
	if status, _ := mine.owner.do("GET", "/api/admin/"+mine.org.ID+"/orders/"+order.ID, nil, nil); status != 404 {
		t.Errorf("a foreign order through my cabinet: %d, want 404", status)
	}
	if status, _ := mine.owner.do("POST", "/api/admin/"+mine.org.ID+"/orders/"+order.ID+"/refund", map[string]string{}, nil); status != 404 {
		t.Errorf("refund of a foreign order: %d, want 404", status)
	}
	if status, _ := newClient().do("GET", "/api/admin/"+mine.org.ID+"/orders", nil, nil); status != 401 {
		t.Errorf("a guest in a cabinet: %d, want 401", status)
	}
}

func TestRoles(t *testing.T) {
	s := newShop(t, 10, 100_00)
	n := counter.Add(1)
	email := fmt.Sprintf("door%d@kasa.test", n)
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		u, err := identity.Create(ctx, tx, email, "Контролер", "long-password-1", nil)
		if err != nil {
			return err
		}
		return tenancy.AddMember(ctx, tx, s.org.ID, u.ID, tenancy.Checker)
	}))
	door := login(t, email, "long-password-1")
	base := "/api/admin/" + s.org.ID
	for path, want := range map[string]int{"/events": 200, "/orders": 403, "/finance": 403, "/team": 403, "/promos": 403} {
		if status, _ := door.do("GET", base+path, nil, nil); status != want {
			t.Errorf("checker GET %s: %d, want %d", path, status, want)
		}
	}
	if status, _ := door.do("POST", base+"/payouts", map[string]int{"amount": 100_00}, nil); status != 403 {
		t.Errorf("checker asked for a payout: %d", status)
	}
	if status, _ := s.owner.do("GET", "/api/platform/organizers", nil, nil); status != 403 {
		t.Errorf("an organizer in the platform's admin: %d", status)
	}
}

func TestForeignSiteCannotUseTheCookie(t *testing.T) {
	s := newShop(t, 10, 100_00)
	path := "/api/admin/" + s.org.ID + "/promos"
	promo := map[string]any{"code": "CSRF", "percent": 50}
	if status, _ := s.owner.do("POST", path, promo, nil, "Origin", "https://evil.example"); status != 403 {
		t.Errorf("a request from a foreign origin: %d, want 403", status)
	}
	if status, body := s.owner.do("POST", path, promo, nil, "Origin", "http://kasa.test"); status != 200 {
		t.Errorf("a request from our own origin: %d %s", status, body)
	}
}

// ── Seats ─────────────────────────────────────────────────────────────────

func TestLastTicketIsSoldOnce(t *testing.T) {
	s := newShop(t, 3, 100_00)
	var won, lost atomic.Int64
	var wg sync.WaitGroup
	for range 40 {
		wg.Go(func() {
			_, err := s.place(1)
			switch {
			case err == nil:
				won.Add(1)
			case errors.Is(err, catalog.ErrSoldOut):
				lost.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won.Load() != 3 || lost.Load() != 37 {
		t.Fatalf("3 seats, 40 buyers: %d got one, %d were refused", won.Load(), lost.Load())
	}
	if sold, held := s.seats(t); sold != 0 || held != 3 {
		t.Errorf("sold %d held %d, want 0 and 3", sold, held)
	}
}

func TestUnpaidOrderReturnsItsSeats(t *testing.T) {
	s := newShop(t, 5, 100_00)
	o, err := s.place(2)
	must(t, err)
	// Nobody pays; time passes.
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `update jobs set run_at = now() where payload->>'order' = $1`, o.ID)
		return err
	}))
	drain()
	if status := scalar[string](t, `select status from orders where id = $1`, o.ID); status != "expired" {
		t.Fatalf("order is %s, want expired", status)
	}
	if sold, held := s.seats(t); sold != 0 || held != 0 {
		t.Errorf("sold %d held %d, want 0 and 0", sold, held)
	}
}

// ── Money ─────────────────────────────────────────────────────────────────

func TestWebhookDeliveredTwiceChargesOnce(t *testing.T) {
	s := newShop(t, 10, 250_00)
	o, err := s.place(2)
	must(t, err)
	payment := s.invoice(t, o)

	var wg sync.WaitGroup
	for range 8 { // the same event, at the same moment, eight times
		wg.Go(func() {
			if err := webhook("evt-"+o.ID, payments.Succeeded, payment, o.Total); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := scalar[int](t, `select count(*) from tickets where order_id = $1`, o.ID); n != 2 {
		t.Errorf("%d tickets issued, want 2", n)
	}
	if n := scalar[int](t, `select count(*) from ledger_entries where ref_id = $1`, o.ID); n != 1 {
		t.Errorf("%d ledger entries, want 1", n)
	}
	if sold, held := s.seats(t); sold != 2 || held != 0 {
		t.Errorf("sold %d held %d, want 2 and 0", sold, held)
	}
	drain()
	if n := scalar[int](t, `select count(*) from emails where body like '%' || $1 || '%'`, o.Number); n != 1 {
		t.Errorf("%d letters with tickets, want 1", n)
	}
	// 2 × 250 ₴ = 500 ₴, the fee is 5%: the organizer is owed 475 ₴.
	must(t, a.DB.Tenant(ctx, s.org.ID, func(tx db.Tx) error {
		balance, err := ledger.Balance(ctx, tx, s.org.ID)
		if balance != 475_00 {
			t.Errorf("balance %d, want 47500", balance)
		}
		return err
	}))
}

func TestWebhookWithAnotherAmountIsRefused(t *testing.T) {
	s := newShop(t, 10, 250_00)
	o, err := s.place(1)
	must(t, err)
	if err := webhook("cheap-"+o.ID, payments.Succeeded, s.invoice(t, o), 1_00); err == nil {
		t.Fatal("a payment of 1 ₴ for a 250 ₴ order was accepted")
	}
	if status := scalar[string](t, `select status from orders where id = $1`, o.ID); status != "pending" {
		t.Errorf("order is %s, want pending", status)
	}
	if note := scalar[string](t, `select error from webhook_events where event_id = $1`, "cheap-"+o.ID); note == "" {
		t.Error("the refused webhook left no trace")
	}
}

func TestLatePaymentGetsTheSeatsIfTheyAreFree(t *testing.T) {
	s := newShop(t, 2, 100_00)
	o, err := s.place(2)
	must(t, err)
	payment := s.invoice(t, o)
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `update jobs set run_at = now() where payload->>'order' = $1`, o.ID)
		return err
	}))
	drain() // expired, seats are free again
	must(t, webhook("late-"+o.ID, payments.Succeeded, payment, o.Total))
	if status := scalar[string](t, `select status from orders where id = $1`, o.ID); status != "paid" {
		t.Fatalf("order is %s, want paid", status)
	}
	if sold, held := s.seats(t); sold != 2 || held != 0 {
		t.Errorf("sold %d held %d, want 2 and 0", sold, held)
	}
}

func TestLatePaymentIsReturnedIfTheSeatsAreGone(t *testing.T) {
	s := newShop(t, 2, 100_00)
	late, err := s.place(2)
	must(t, err)
	payment := s.invoice(t, late)
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `update jobs set run_at = now() where payload->>'order' = $1`, late.ID)
		return err
	}))
	drain()
	s.buy(t, 2) // somebody else takes both seats

	must(t, webhook("late-"+late.ID, payments.Succeeded, payment, late.Total))
	drain() // the refund job calls the provider
	if status := scalar[string](t, `select status from payments where id = $1`, payment); status != "refunded" {
		t.Errorf("late payment is %s, want refunded", status)
	}
	if status := scalar[string](t, `select status from orders where id = $1`, late.ID); status != "expired" {
		t.Errorf("late order is %s, want expired", status)
	}
	if sold, _ := s.seats(t); sold != 2 {
		t.Errorf("sold %d, want 2: the other buyer keeps the seats", sold)
	}
	if n := scalar[int](t, `select count(*) from tickets where order_id = $1`, late.ID); n != 0 {
		t.Errorf("%d tickets for money that was returned", n)
	}
}

func TestSecondPaymentForOneOrderIsReturned(t *testing.T) {
	s := newShop(t, 10, 100_00)
	o, err := s.place(1)
	must(t, err)
	first := s.invoice(t, o)
	must(t, webhook("fail-"+o.ID, payments.Failed, first, 0)) // the card was declined
	second := s.invoice(t, o)                                 // the buyer tries again
	if first == second {
		t.Fatal("a failed payment was reused")
	}
	must(t, webhook("ok2-"+o.ID, payments.Succeeded, second, o.Total))
	// ...and then pays the first invoice too, from a tab left open.
	must(t, webhook("ok1-"+o.ID, payments.Succeeded, first, o.Total))
	drain()
	if status := scalar[string](t, `select status from payments where id = $1`, first); status != "refunded" {
		t.Errorf("the extra payment is %s, want refunded", status)
	}
	if status := scalar[string](t, `select status from orders where id = $1`, o.ID); status != "paid" {
		t.Errorf("order is %s, want paid", status)
	}
	if n := scalar[int](t, `select count(*) from tickets where order_id = $1 and status = 'valid'`, o.ID); n != 1 {
		t.Errorf("%d valid tickets, want 1", n)
	}
}

func TestRefundGivesEverythingBack(t *testing.T) {
	s := newShop(t, 10, 400_00)
	o := s.buy(t, 2)
	path := "/api/admin/" + s.org.ID + "/orders/" + o.ID + "/refund"

	provider.mu.Lock()
	provider.failNext = errors.New("the bank is down")
	provider.mu.Unlock()
	if status, body := s.owner.do("POST", path, map[string]string{"reason": "Захворів"}, nil); status != 204 {
		t.Fatalf("refund: %d %s", status, body)
	}
	if status, _ := s.owner.do("POST", path, map[string]string{}, nil); status != 409 {
		t.Errorf("second refund of the same order: %d, want 409", status)
	}
	drain() // the bank is down: nothing changes, the job will try again
	if status := scalar[string](t, `select status from orders where id = $1`, o.ID); status != "paid" {
		t.Fatalf("order is %s while the bank has not confirmed", status)
	}
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `update jobs set run_at = now() where done_at is null and kind = 'payments.refund'`)
		return err
	}))
	drain()
	if status := scalar[string](t, `select status from orders where id = $1`, o.ID); status != "refunded" {
		t.Fatalf("order is %s, want refunded", status)
	}
	if sold, _ := s.seats(t); sold != 0 {
		t.Errorf("sold %d, want 0: the seats are on sale again", sold)
	}
	if n := scalar[int](t, `select count(*) from tickets where order_id = $1 and status = 'void'`, o.ID); n != 2 {
		t.Errorf("%d void tickets, want 2", n)
	}
	must(t, a.DB.Tenant(ctx, s.org.ID, func(tx db.Tx) error {
		balance, err := ledger.Balance(ctx, tx, s.org.ID)
		if balance != 0 {
			t.Errorf("balance %d after a full refund, want 0", balance)
		}
		return err
	}))
}

func TestPayoutsNeverExceedTheBalance(t *testing.T) {
	s := newShop(t, 10, 1000_00)
	o := s.buy(t, 1) // 1000 ₴, 950 ₴ after the fee
	path := "/api/admin/" + s.org.ID + "/payouts"
	var ok, refused atomic.Int64
	var wg sync.WaitGroup
	for range 6 { // six requests for 600 ₴ at once; only one fits
		wg.Go(func() {
			switch status, body := s.owner.do("POST", path, map[string]int{"amount": 600_00}, nil); status {
			case 200:
				ok.Add(1)
			case 422:
				refused.Add(1)
			default:
				t.Errorf("payout: %d %s", status, body)
			}
		})
	}
	wg.Wait()
	if ok.Load() != 1 || refused.Load() != 5 {
		t.Fatalf("%d payouts accepted, %d refused; want 1 and 5", ok.Load(), refused.Load())
	}
	// 350 ₴ are left. Returning the 1000 ₴ order needs 950 ₴ of the
	// organizer's money, and 600 ₴ of it are promised to their bank.
	status, body := s.owner.do("POST", "/api/admin/"+s.org.ID+"/orders/"+o.ID+"/refund", map[string]string{}, nil)
	if status != 409 || !strings.Contains(body, "no_funds") {
		t.Errorf("a refund bigger than the balance: %d %s", status, body)
	}
}

func TestHistoryCannotBeRewritten(t *testing.T) {
	s := newShop(t, 10, 100_00)
	s.buy(t, 1)
	for _, sql := range []string{
		`update ledger_lines set amount = amount * 2`,
		`delete from ledger_entries`,
		`update audit_log set actor_email = 'nobody'`,
	} {
		err := a.DB.System(ctx, func(tx db.Tx) error { _, err := tx.Exec(ctx, sql); return err })
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("%q: %v", sql, err)
		}
	}
	// An entry whose lines do not sum to zero cannot be committed.
	err := a.DB.System(ctx, func(tx db.Tx) error {
		return ledger.Post(ctx, tx, "test", web.NewID(), "crooked",
			ledger.Line{Account: ledger.Provider, Amount: 100}, ledger.Line{Account: ledger.Revenue, Amount: -99})
	})
	if err == nil || !strings.Contains(err.Error(), "does not sum to zero") {
		t.Errorf("a crooked entry: %v", err)
	}
}

// ── The whole purchase over HTTP ──────────────────────────────────────────

func TestBuyerJourney(t *testing.T) {
	s := newShop(t, 10, 300_00)
	s.owner.do("POST", "/api/admin/"+s.org.ID+"/promos", map[string]any{"code": "HALF", "percent": 50, "max_uses": 1}, nil)
	buyer := newClient()

	var placed struct{ ID, Key, Status string }
	request := map[string]any{"event_id": s.event, "email": "Olena@Example.com", "name": "Олена", "promo": "half",
		"items": []map[string]any{{"ticket_type_id": s.ticket, "quantity": 2}}}
	if status, body := buyer.do("POST", "/api/o/"+s.org.Slug+"/orders", request, &placed); status != 200 {
		t.Fatalf("order: %d %s", status, body)
	}
	if status, _ := buyer.do("POST", "/api/o/"+s.org.Slug+"/orders", request, nil); status != 422 {
		t.Errorf("a one-use promo code used twice: %d, want 422", status)
	}
	link := "/api/orders/" + placed.ID
	if status, _ := buyer.do("GET", link+"?key=wrong", nil, nil); status != 404 {
		t.Errorf("an order with a wrong key: %d, want 404", status)
	}
	var view struct {
		Total   int
		Tickets []struct{ Code, URL string }
	}
	buyer.do("GET", link+"?key="+placed.Key, nil, &view)
	if view.Total != 300_00 { // 2 × 300 ₴ − 50%
		t.Errorf("total %d, want 30000", view.Total)
	}

	var pay struct {
		CheckoutURL string `json:"checkout_url"`
	}
	// The buyer cannot choose where the bank sends them back.
	if status, body := buyer.do("POST", link+"/pay?key="+placed.Key, map[string]string{"origin": "https://evil.example"}, &pay); status != 200 {
		t.Fatalf("pay: %d %s", status, body)
	}
	provider.mu.Lock()
	inv := provider.invoices[len(provider.invoices)-1]
	provider.mu.Unlock()
	if !strings.HasPrefix(inv.ReturnURL, "http://"+s.org.Slug+".kasa.test/order/") {
		t.Errorf("return address %q leads away from the organizer's site", inv.ReturnURL)
	}
	must(t, webhook("journey-"+placed.ID, payments.Succeeded, inv.PaymentID, inv.Amount))

	buyer.do("GET", link+"?key="+placed.Key, nil, &view)
	if len(view.Tickets) != 2 {
		t.Fatalf("%d tickets on the order page, want 2", len(view.Tickets))
	}

	// At the door: the QR holds the ticket's address.
	check := func(scan string) (result string) {
		var out struct{ Result string }
		s.owner.do("POST", "/api/admin/"+s.org.ID+"/checkin", map[string]string{"scan": scan, "event_id": s.event}, &out)
		return out.Result
	}
	if got := check(view.Tickets[0].URL); got != "ok" {
		t.Errorf("first scan: %s", got)
	}
	if got := check(view.Tickets[0].URL); got != "used" {
		t.Errorf("second scan: %s, want used", got)
	}
	if got := check(view.Tickets[1].Code); got != "ok" {
		t.Errorf("a code typed by hand: %s", got)
	}
	if got := check("http://kasa.test/t/" + view.Tickets[1].Code + "?key=forged"); got != "unknown" {
		t.Errorf("a forged QR: %s, want unknown", got)
	}
	other := newShop(t, 5, 100_00)
	var out struct{ Result string }
	other.owner.do("POST", "/api/admin/"+other.org.ID+"/checkin", map[string]string{"scan": view.Tickets[1].Code}, &out)
	if out.Result != "unknown" {
		t.Errorf("another organizer's door: %s, want unknown", out.Result)
	}
}

func TestLoginIsSlowedDown(t *testing.T) {
	s := newShop(t, 1, 100_00)
	email := scalar[string](t, `select contact_email from organizers where id = $1`, s.org.ID)
	var last int
	for range 8 {
		last, _ = newClient().do("POST", "/api/auth/login", map[string]string{"email": email, "password": "wrong-password"}, nil)
	}
	if last != 429 {
		t.Errorf("the eighth wrong password: %d, want 429", last)
	}
}

// TestZBooksBalance runs last (tests go in the order of the file): after
// everything above, the money counted two ways must agree.
func TestZBooksBalance(t *testing.T) {
	drain()
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		totals, err := ledger.Reconcile(ctx, tx)
		for _, check := range totals.Checks {
			if !check.OK {
				t.Errorf("%s: expected %d, actual %d", check.Name, check.Expected, check.Actual)
			}
		}
		return err
	}))
}
