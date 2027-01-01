// Package checkout is the story of a purchase from "I want two tickets" to
// "here they are", and back for a refund. It is the only place that knows
// all the parts: it asks the catalogue for seats, keeps the order, asks the
// payments for a checkout page, and when the money comes it sells the
// seats, issues tickets, books the ledger and sends the letter, all in one
// database transaction.
//
// Imports go one way: checkout → catalog, orders, payments, tickets,
// ledger. None of those knows about checkout or about each other.
package checkout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"kasa/api/internal/catalog"
	"kasa/api/internal/identity"
	"kasa/api/internal/ledger"
	"kasa/api/internal/orders"
	"kasa/api/internal/payments"
	"kasa/api/internal/platform/config"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/jobs"
	"kasa/api/internal/platform/mail"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
	"kasa/api/internal/tickets"
)

const (
	expireJob   = "orders.expire"
	maxPerOrder = 20
)

type Service struct {
	db       *db.DB
	cfg      config.Config
	auth     *identity.Service
	tenants  *tenancy.Service
	payments *payments.Service
	tickets  *tickets.Service
	queue    *jobs.Queue
	mail     *mail.Mailer
	signer   sign.Signer
	limiter  *web.Limiter
}

func New(d *db.DB, cfg config.Config, auth *identity.Service, tenants *tenancy.Service, pay *payments.Service,
	tix *tickets.Service, queue *jobs.Queue, mailer *mail.Mailer, signer sign.Signer) *Service {
	s := &Service{db: d, cfg: cfg, auth: auth, tenants: tenants, payments: pay, tickets: tix, queue: queue,
		mail: mailer, signer: signer, limiter: web.NewLimiter(30, 20*time.Second)}
	queue.Register(expireJob, s.expire)
	pay.SetHooks(s)
	return s
}

// ── Placing an order ──────────────────────────────────────────────────────

type Want struct {
	TypeID   string `json:"ticket_type_id"`
	Quantity int    `json:"quantity"`
	// Seats picked on the map of the hall, for a ticket type that has one.
	Seats []string `json:"seats"`
}

type Request struct {
	EventID string `json:"event_id"`
	Items   []Want `json:"items"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	Promo   string `json:"promo"`
}

// Quote is what an order would cost; Place uses the same arithmetic.
type Quote struct {
	Items    []orders.Item `json:"items"`
	Subtotal int           `json:"subtotal"`
	Discount int           `json:"discount"`
	Total    int           `json:"total"`
	Percent  int           `json:"percent"`
	promoID  *string
}

// price reads the chosen ticket types and adds everything up. It does not
// take seats.
func price(ctx context.Context, tx db.Tx, eventID string, wants []Want, promo string) (Quote, error) {
	var q Quote
	if len(wants) == 0 {
		return q, web.BadRequest("Виберіть квитки")
	}
	// The same order of rows in every transaction means no deadlocks
	// between two buyers of the same pair of ticket types.
	sort.Slice(wants, func(i, j int) bool { return wants[i].TypeID < wants[j].TypeID })
	count := 0
	for i, want := range wants {
		if i > 0 && wants[i-1].TypeID == want.TypeID {
			return q, web.BadRequest("Один вид квитків указано двічі")
		}
		t, err := catalog.TypeByID(ctx, tx, want.TypeID)
		if db.NotFound(err) || (err == nil && t.EventID != eventID) {
			return q, web.BadRequest("Таких квитків немає")
		}
		if err != nil {
			return q, err
		}
		if t.Seated() {
			// The seats are the order; their number is the quantity.
			seen := map[string]bool{}
			for _, id := range want.Seats {
				if _, err := uuid.Parse(id); err != nil || seen[id] {
					return q, web.BadRequest("Некоректне місце")
				}
				seen[id] = true
			}
			if len(want.Seats) == 0 {
				return q, web.BadRequest(fmt.Sprintf("«%s»: виберіть місця на схемі зали", t.Name))
			}
			want.Quantity = len(want.Seats)
		} else if len(want.Seats) > 0 {
			return q, web.BadRequest(fmt.Sprintf("«%s» продається без місць", t.Name))
		}
		if want.Quantity < 1 || want.Quantity > t.MaxPerOrder {
			return q, web.Conflict("too_many", fmt.Sprintf("«%s»: не більше %d в одному замовленні", t.Name, t.MaxPerOrder))
		}
		count += want.Quantity
		q.Items = append(q.Items, orders.Item{ID: web.NewID(), TicketTypeID: t.ID, Name: t.Name, UnitPrice: t.Price, Quantity: want.Quantity, SeatIDs: want.Seats})
		q.Subtotal += t.Price * want.Quantity
	}
	if count > maxPerOrder {
		return q, web.Conflict("too_many", fmt.Sprintf("Не більше %d квитків в одному замовленні", maxPerOrder))
	}
	if strings.TrimSpace(promo) != "" {
		p, err := catalog.FindPromo(ctx, tx, promo)
		if err != nil {
			return q, err
		}
		q.promoID, q.Percent = &p.ID, p.Percent
		q.Discount = q.Subtotal * p.Percent / 100
	}
	q.Total = q.Subtotal - q.Discount
	return q, nil
}

// Place creates an unpaid order and holds its seats for a few minutes.
func (s *Service) Place(ctx context.Context, org tenancy.Organizer, in Request) (orders.Order, error) {
	var order orders.Order
	v := web.Invalid{}
	email := identity.NormalizeEmail(in.Email)
	if email == "" {
		v.Add("email", "Вкажіть справжню адресу: на неї прийдуть квитки")
	}
	in.Name = strings.TrimSpace(in.Name)
	if n := len([]rune(in.Name)); n < 2 || n > 80 {
		v.Add("name", "Ім’я: від 2 до 80 символів")
	}
	if err := v.Err(); err != nil {
		return order, err
	}
	err := s.db.Tenant(ctx, org.ID, func(tx db.Tx) error {
		event, err := catalog.EventByID(ctx, tx, in.EventID)
		if db.NotFound(err) || (err == nil && event.Status != "published") {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if event.StartsAt.Before(time.Now()) {
			return web.Conflict("started", "Подія вже почалася, продаж закрито")
		}
		quote, err := price(ctx, tx, event.ID, in.Items, in.Promo)
		if err != nil {
			return err
		}
		for _, item := range quote.Items {
			if err := catalog.Hold(ctx, tx, item.TicketTypeID, item.Quantity); err != nil {
				return err
			}
		}
		if quote.promoID != nil {
			if err := catalog.UsePromo(ctx, tx, *quote.promoID); err != nil {
				return err
			}
		}
		order = orders.Order{
			ID: web.NewID(), OrganizerID: org.ID, EventID: event.ID, Number: "K-" + sign.Code(8), Status: "pending",
			BuyerEmail: email, BuyerName: in.Name,
			Subtotal: quote.Subtotal, Discount: quote.Discount, Total: quote.Total,
			Fee: orders.Fee(quote.Total, org.FeeBps), PromoCodeID: quote.promoID,
			ExpiresAt: time.Now().Add(s.cfg.OrderHold),
		}
		if err := orders.Insert(ctx, tx, order, quote.Items); err != nil {
			return err
		}
		if err := holdSeats(ctx, tx, order.ID, quote.Items); err != nil {
			return err
		}
		if order.Total == 0 {
			// Free tickets need no payment: the order is complete at once.
			return s.fulfil(ctx, tx, order)
		}
		// The job is saved with the order: the seats of an order that
		// nobody pays for are certain to come back.
		return s.queue.Add(ctx, tx, expireJob, map[string]string{"order": order.ID}, order.ExpiresAt.Add(time.Second))
	})
	if err == nil && order.Total == 0 {
		order.Status = "paid"
		s.queue.Poke()
	}
	return order, err
}

// holdSeats takes the seats each item names. One of them gone means the
// whole order fails: the caller's transaction undoes the rest.
func holdSeats(ctx context.Context, tx db.Tx, orderID string, items []orders.Item) error {
	for _, item := range items {
		if len(item.SeatIDs) == 0 {
			continue
		}
		if err := catalog.HoldSeats(ctx, tx, item.TicketTypeID, orderID, item.SeatIDs); err != nil {
			return err
		}
	}
	return nil
}

// ── When money comes ──────────────────────────────────────────────────────

// PaymentSucceeded is called by payments inside the transaction that
// records the payment. Everything a paid order means happens here, or
// nothing does.
func (s *Service) PaymentSucceeded(ctx context.Context, tx db.Tx, p payments.Payment) error {
	order, err := orders.Lock(ctx, tx, p.OrderID)
	if err != nil {
		return err
	}
	switch order.Status {
	case "pending":
		return s.fulfil(ctx, tx, order)
	case "expired", "cancelled":
		// The buyer paid a moment too late. If the seats are still free
		// they get them; otherwise the money goes back.
		if err := s.retake(ctx, tx, order); err != nil {
			return err
		}
		return s.fulfil(ctx, tx, order)
	default:
		// Already paid by another payment, or refunded: a second charge
		// for the same order is returned.
		return payments.ErrCannotFulfil
	}
}

// retake holds the seats of a dead order again, all or none.
func (s *Service) retake(ctx context.Context, tx db.Tx, order orders.Order) error {
	items, err := orders.Items(ctx, tx, order.ID)
	if err != nil {
		return err
	}
	sp, err := tx.Begin(ctx) // a savepoint: a partial hold is undone
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := catalog.Hold(ctx, sp, item.TicketTypeID, item.Quantity); err != nil {
			sp.Rollback(ctx)
			if errors.Is(err, catalog.ErrSoldOut) {
				return payments.ErrCannotFulfil
			}
			return err
		}
	}
	// The very seats the buyer chose, or none: somebody else may sit there now.
	if err := holdSeats(ctx, sp, order.ID, items); err != nil {
		sp.Rollback(ctx)
		if errors.Is(err, catalog.ErrSeatTaken) {
			return payments.ErrCannotFulfil
		}
		return err
	}
	return sp.Commit(ctx)
}

// fulfil turns a locked order with held seats into a paid one.
func (s *Service) fulfil(ctx context.Context, tx db.Tx, order orders.Order) error {
	items, err := orders.Items(ctx, tx, order.ID)
	if err != nil {
		return err
	}
	if err := catalog.SellSeats(ctx, tx, order.ID); err != nil {
		return err
	}
	seats, err := catalog.SeatLabels(ctx, tx, order.ID)
	if err != nil {
		return err
	}
	lines := make([]tickets.Line, 0, len(items))
	for _, item := range items {
		if err := catalog.Sell(ctx, tx, item.TicketTypeID, item.Quantity); err != nil {
			return err
		}
		lines = append(lines, tickets.Line{TypeID: item.TicketTypeID, Name: item.Name, Quantity: item.Quantity, Seats: seats[item.TicketTypeID]})
	}
	if err := orders.SetStatus(ctx, tx, order.ID, "paid"); err != nil {
		return err
	}
	issued, err := s.tickets.Issue(ctx, tx, order.OrganizerID, order.ID, order.EventID, lines)
	if err != nil {
		return err
	}
	event, err := catalog.EventByID(ctx, tx, order.EventID)
	if err != nil {
		return err
	}
	if order.Total > 0 {
		if err := ledger.Sale(ctx, tx, order.ID, order.OrganizerID, "Замовлення "+order.Number, order.Total, order.Fee); err != nil {
			return err
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Вітаємо, %s!\n\nВаші квитки на «%s».\n%s, %s, %s\n\n", order.BuyerName, event.Title,
		Kyiv(event.StartsAt), event.Venue, event.City)
	for i, t := range issued {
		name := t.TypeName
		if t.Seat != "" {
			name += ". " + t.Seat
		}
		fmt.Fprintf(&b, "%d. %s\n   %s\n", i+1, name, t.URL)
	}
	fmt.Fprintf(&b, "\nПокажіть QR-код із квитка на вході. Замовлення %s, сплачено %s.\n%s\n",
		order.Number, ledger.Money(order.Total), s.OrderURL(s.cfg.RootURL(), order.ID))
	return s.mail.Send(ctx, tx, order.BuyerEmail, "Ваші квитки: "+event.Title, b.String())
}

// ── When money goes back ──────────────────────────────────────────────────

// PaymentRefunded is called by payments when the provider has confirmed a refund.
func (s *Service) PaymentRefunded(ctx context.Context, tx db.Tx, p payments.Payment, reason string) error {
	order, err := orders.Lock(ctx, tx, p.OrderID)
	if err != nil {
		return err
	}
	letter := fmt.Sprintf("Ми повернули %s за замовлення %s. Гроші надійдуть на картку протягом кількох днів.\n", ledger.Money(p.Amount), order.Number)
	if reason != "" {
		letter += "\nПричина: " + reason + "\n"
	}
	// A refund of an extra or late payment does not touch the order: its
	// tickets were never issued for this money.
	var paidByThis bool
	if err := tx.QueryRow(ctx, `select not exists(select 1 from payments
		where order_id = $1 and status = 'succeeded' and id <> $2)`, order.ID, p.ID).Scan(&paidByThis); err != nil {
		return err
	}
	if order.Status == "paid" && paidByThis {
		items, err := orders.Items(ctx, tx, order.ID)
		if err != nil {
			return err
		}
		for _, item := range items {
			if err := catalog.Unsell(ctx, tx, item.TicketTypeID, item.Quantity); err != nil {
				return err
			}
		}
		if err := catalog.FreeSeats(ctx, tx, order.ID); err != nil {
			return err
		}
		if err := tickets.Void(ctx, tx, order.ID); err != nil {
			return err
		}
		if err := orders.SetStatus(ctx, tx, order.ID, "refunded"); err != nil {
			return err
		}
		if err := ledger.Refund(ctx, tx, order.ID, order.OrganizerID, "Повернення за "+order.Number, order.Total, order.Fee); err != nil {
			return err
		}
		letter += "Квитки цього замовлення більше не дійсні.\n"
	}
	return s.mail.Send(ctx, tx, order.BuyerEmail, "Повернення коштів: "+order.Number, letter)
}

// ── When nobody pays ──────────────────────────────────────────────────────

func (s *Service) expire(ctx context.Context, tx db.Tx, payload json.RawMessage) error {
	var in struct{ Order string }
	if err := json.Unmarshal(payload, &in); err != nil {
		return err
	}
	order, err := orders.Lock(ctx, tx, in.Order)
	if db.NotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if order.Status != "pending" {
		return nil // paid or cancelled meanwhile
	}
	return s.release(ctx, tx, order, "expired")
}

// release ends an unpaid order and returns what it held.
func (s *Service) release(ctx context.Context, tx db.Tx, order orders.Order, status string) error {
	items, err := orders.Items(ctx, tx, order.ID)
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := catalog.Release(ctx, tx, item.TicketTypeID, item.Quantity); err != nil {
			return err
		}
	}
	if err := catalog.FreeSeats(ctx, tx, order.ID); err != nil {
		return err
	}
	if order.PromoCodeID != nil {
		if err := catalog.ReturnPromo(ctx, tx, *order.PromoCodeID); err != nil {
			return err
		}
	}
	return orders.SetStatus(ctx, tx, order.ID, status)
}

// ── Links ─────────────────────────────────────────────────────────────────

// OrderURL is the buyer's page of an order on a given site.
func (s *Service) OrderURL(site, orderID string) string {
	return site + "/order/" + orderID + "?key=" + s.signer.Sign("order", orderID)
}

var kyiv = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		return time.FixedZone("EET", 2*3600)
	}
	return loc
}()

var months = []string{"січня", "лютого", "березня", "квітня", "травня", "червня",
	"липня", "серпня", "вересня", "жовтня", "листопада", "грудня"}

// Kyiv writes a moment the way a poster does: "14 лютого о 19:00".
func Kyiv(t time.Time) string {
	t = t.In(kyiv)
	return fmt.Sprintf("%d %s о %02d:%02d", t.Day(), months[t.Month()-1], t.Hour(), t.Minute())
}
