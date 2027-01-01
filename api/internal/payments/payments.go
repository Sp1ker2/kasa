// Package payments takes money through a payment provider and gives it back.
//
// The rules that keep money safe:
//
//   - We never see a card. The buyer pays on the provider's page.
//   - What the browser says after paying means nothing. Only the provider's
//     signed webhook turns a payment into "succeeded".
//   - A webhook is written down first and processed second, and the same
//     one delivered twice changes nothing the second time.
//   - An order has at most one successful payment: the database enforces it.
//
// The package does not know what was bought. When money arrives or leaves
// it tells the Hooks, which the checkout package implements.
package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/jobs"
	"kasa/api/internal/platform/web"
)

// ── The provider ──────────────────────────────────────────────────────────

// Invoice is what we ask a provider to collect.
type Invoice struct {
	PaymentID   string // our id; the provider sends it back in webhooks
	Amount      int    // kopecks
	Description string
	ReturnURL   string // where the buyer lands after paying
	WebhookURL  string
	ValidFor    time.Duration
}

const (
	Succeeded       = "payment.succeeded"
	Failed          = "payment.failed"
	RefundSucceeded = "refund.succeeded"
	RefundFailed    = "refund.failed"
	Ignored         = "" // a status we do not act on, e.g. "processing"
)

// Event is one thing a provider told us, in our own words.
type Event struct {
	ID        string // unique per provider; a repeated delivery has the same one
	Kind      string
	PaymentID string // our payment id
	Amount    int    // kopecks; 0 if the provider did not say
	Reason    string
}

// Provider is everything we need from a payment company. Adding one means
// writing these four methods; nothing else in the code changes.
type Provider interface {
	Name() string
	// Create opens an invoice and returns the provider's id for it and the
	// page where the buyer pays.
	Create(ctx context.Context, inv Invoice) (ref, checkoutURL string, err error)
	// Webhook checks that a notification really comes from the provider and
	// reads it. An invalid signature is an error.
	Webhook(header http.Header, body []byte) (Event, error)
	// Refund returns money. done=false means the provider will confirm
	// later with a webhook. Repeating a call with the same refundID must
	// not refund twice.
	Refund(ctx context.Context, p Payment, refundID string, amount int) (done bool, err error)
}

// ── Our records ───────────────────────────────────────────────────────────

type Payment struct {
	ID            string    `db:"id" json:"id"`
	OrganizerID   string    `db:"organizer_id" json:"organizer_id"`
	OrderID       string    `db:"order_id" json:"order_id"`
	Provider      string    `db:"provider" json:"provider"`
	ProviderRef   string    `db:"provider_ref" json:"provider_ref"`
	Status        string    `db:"status" json:"status"`
	Amount        int       `db:"amount" json:"amount"`
	CheckoutURL   string    `db:"checkout_url" json:"-"`
	FailureReason string    `db:"failure_reason" json:"failure_reason"`
	CreatedAt     time.Time `db:"created_at" json:"created_at"`
	UpdatedAt     time.Time `db:"updated_at" json:"updated_at"`
}

const paymentColumns = `id, organizer_id, order_id, provider, provider_ref, status, amount, checkout_url,
	failure_reason, created_at, updated_at`

type Refund struct {
	ID        string    `db:"id" json:"id"`
	PaymentID string    `db:"payment_id" json:"payment_id"`
	Amount    int       `db:"amount" json:"amount"`
	Status    string    `db:"status" json:"status"`
	Reason    string    `db:"reason" json:"reason"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// Hooks is how the rest of the system hears about money.
type Hooks interface {
	// PaymentSucceeded runs in the transaction that records the payment.
	// Returning ErrCannotFulfil makes us send the money straight back.
	PaymentSucceeded(ctx context.Context, tx db.Tx, p Payment) error
	PaymentRefunded(ctx context.Context, tx db.Tx, p Payment, reason string) error
}

// ErrCannotFulfil: the money came, but there is nothing to give for it
// (the order expired and the seats went to somebody else).
var ErrCannotFulfil = errors.New("payments: order cannot be fulfilled")

const refundJob = "payments.refund"

type Service struct {
	db         *db.DB
	provider   Provider
	queue      *jobs.Queue
	hooks      Hooks
	webhookURL string
}

func New(d *db.DB, provider Provider, queue *jobs.Queue, publicAPIURL string) *Service {
	s := &Service{db: d, provider: provider, queue: queue,
		webhookURL: publicAPIURL + "/api/webhooks/" + provider.Name()}
	queue.Register(refundJob, s.runRefund)
	return s
}

// SetHooks connects the listener. It is separate from New because the
// listener itself needs the service.
func (s *Service) SetHooks(h Hooks) { s.hooks = h }

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("POST /api/webhooks/{provider}", web.Handler(s.handleWebhook))
}

// ── Taking money ──────────────────────────────────────────────────────────

// Start returns the page where the buyer pays for an order. Pressing "pay"
// again returns the same page and does not open a second invoice.
func (s *Service) Start(ctx context.Context, organizerID, orderID string, amount int, description, returnURL string, validFor time.Duration) (string, error) {
	var p Payment
	err := s.db.Tenant(ctx, organizerID, func(tx db.Tx) error {
		var err error
		p, err = db.One[Payment](ctx, tx, `select `+paymentColumns+` from payments
			where order_id = $1 and status = 'created' and provider = $2 order by created_at desc limit 1`, orderID, s.provider.Name())
		if !db.NotFound(err) {
			return err
		}
		p, err = db.One[Payment](ctx, tx, `insert into payments (id, organizer_id, order_id, provider, amount)
			values ($1, $2, $3, $4, $5) returning `+paymentColumns, web.NewID(), organizerID, orderID, s.provider.Name(), amount)
		return err
	})
	if err != nil {
		return "", err
	}
	if p.CheckoutURL != "" {
		return p.CheckoutURL, nil
	}
	// The provider is called outside a transaction: a slow bank must not
	// hold a database connection. Our payment id makes the call repeatable.
	ref, url, err := s.provider.Create(ctx, Invoice{
		PaymentID: p.ID, Amount: amount, Description: description,
		ReturnURL: returnURL, WebhookURL: s.webhookURL, ValidFor: validFor,
	})
	if err != nil {
		slog.Error("provider refused an invoice", "payment", p.ID, "err", err)
		return "", web.E(502, "provider_down", "Платіжна система не відповідає. Спробуйте за хвилину")
	}
	err = s.db.Tenant(ctx, organizerID, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `update payments set provider_ref = $2, checkout_url = $3, updated_at = now()
			where id = $1 and status = 'created'`, p.ID, ref, url)
		return err
	})
	return url, err
}

// ── Webhooks ──────────────────────────────────────────────────────────────

func (s *Service) handleWebhook(w http.ResponseWriter, r *http.Request) error {
	if r.PathValue("provider") != s.provider.Name() {
		return web.ErrNotFound
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	event, err := s.provider.Webhook(r.Header, body)
	if err != nil {
		slog.Warn("webhook rejected", "provider", s.provider.Name(), "err", err)
		return web.E(400, "bad_signature", "Підпис не збігається")
	}
	if err := s.Receive(r.Context(), event, body); err != nil {
		return err // 500: the provider will deliver it again
	}
	return web.NoContent(w)
}

// Receive stores an event and applies it. It is safe to call any number of
// times with the same event.
func (s *Service) Receive(ctx context.Context, event Event, raw []byte) error {
	if !json.Valid(raw) {
		raw, _ = json.Marshal(string(raw)) // LiqPay sends a form, not JSON
	}
	// Step 1: write it down. Even if processing fails, the record stays and
	// the platform's admin shows what came and why it did not go through.
	err := s.db.System(ctx, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `insert into webhook_events (id, provider, event_id, kind, payload)
			values ($1, $2, $3, $4, $5) on conflict (provider, event_id) do nothing`,
			web.NewID(), s.provider.Name(), event.ID, event.Kind, raw)
		return err
	})
	if err != nil {
		return err
	}
	// Step 2: apply it once. The row lock makes two simultaneous deliveries
	// of one event wait for each other; the second finds it processed.
	applyErr := s.db.System(ctx, func(tx db.Tx) error {
		var processed *time.Time
		if err := tx.QueryRow(ctx, `select processed_at from webhook_events
			where provider = $1 and event_id = $2 for update`, s.provider.Name(), event.ID).Scan(&processed); err != nil {
			return err
		}
		if processed != nil {
			return nil
		}
		if err := s.apply(ctx, tx, event); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update webhook_events set processed_at = now(), error = ''
			where provider = $1 and event_id = $2`, s.provider.Name(), event.ID)
		return err
	})
	if applyErr != nil {
		s.db.System(ctx, func(tx db.Tx) error {
			_, err := tx.Exec(ctx, `update webhook_events set error = $3 where provider = $1 and event_id = $2`,
				s.provider.Name(), event.ID, applyErr.Error())
			return err
		})
		return applyErr
	}
	s.queue.Poke()
	return nil
}

func (s *Service) apply(ctx context.Context, tx db.Tx, event Event) error {
	if event.Kind == Ignored {
		return nil
	}
	p, err := db.One[Payment](ctx, tx, `select `+paymentColumns+` from payments where id = $1 for update`, event.PaymentID)
	if db.NotFound(err) {
		return fmt.Errorf("webhook for an unknown payment %q", event.PaymentID)
	}
	if err != nil {
		return err
	}
	switch event.Kind {
	case Succeeded:
		if p.Status == "succeeded" || p.Status == "refunded" {
			return nil // we already know
		}
		if event.Amount != 0 && event.Amount != p.Amount {
			return fmt.Errorf("payment %s: provider took %d, we asked %d", p.ID, event.Amount, p.Amount)
		}
		// "failed" then "succeeded" is possible: the first card was declined,
		// the second one worked. The provider has the last word.
		if p, err = setStatus(ctx, tx, p.ID, "succeeded", ""); err != nil {
			return err
		}
		err = s.hooks.PaymentSucceeded(ctx, tx, p)
		if errors.Is(err, ErrCannotFulfil) {
			_, err = s.Refund(ctx, tx, p, "Замовлення вже було скасовано, гроші повертаємо", "")
		}
		return err
	case Failed:
		if p.Status == "created" {
			_, err = setStatus(ctx, tx, p.ID, "failed", event.Reason)
		}
		return err
	case RefundSucceeded:
		return s.finishRefund(ctx, tx, p)
	case RefundFailed:
		_, err = tx.Exec(ctx, `update refunds set status = 'failed', updated_at = now()
			where payment_id = $1 and status = 'pending'`, p.ID)
		return err
	}
	return nil
}

func setStatus(ctx context.Context, tx db.Tx, id, status, reason string) (Payment, error) {
	return db.One[Payment](ctx, tx, `update payments set status = $2, failure_reason = $3, updated_at = now()
		where id = $1 returning `+paymentColumns, id, status, reason)
}

// ── Giving money back ─────────────────────────────────────────────────────

// Succeeded returns the successful payment of an order.
func SucceededFor(ctx context.Context, tx db.Tx, orderID string) (Payment, error) {
	return db.One[Payment](ctx, tx, `select `+paymentColumns+` from payments
		where order_id = $1 and status = 'succeeded' for update`, orderID)
}

// Refund records the decision to return a whole payment and schedules the
// call to the provider. The money is "returned" only when the provider
// confirms; until then the payment stays "succeeded".
func (s *Service) Refund(ctx context.Context, tx db.Tx, p Payment, reason, byUserID string) (Refund, error) {
	if p.Status != "succeeded" {
		return Refund{}, web.Conflict("not_paid", "Це замовлення не оплачене")
	}
	refund, err := db.One[Refund](ctx, tx, `insert into refunds (id, organizer_id, payment_id, amount, reason, created_by)
		values ($1, $2, $3, $4, $5, nullif($6, '')::uuid) returning id, payment_id, amount, status, reason, created_at`,
		web.NewID(), p.OrganizerID, p.ID, p.Amount, reason, byUserID)
	if _, dup := db.IsUnique(err); dup {
		return refund, web.Conflict("refund_exists", "Повернення вже виконується")
	}
	if err != nil {
		return refund, err
	}
	return refund, s.queue.Add(ctx, tx, refundJob, map[string]string{"refund": refund.ID}, time.Now())
}

func (s *Service) runRefund(ctx context.Context, tx db.Tx, payload json.RawMessage) error {
	var in struct{ Refund string }
	if err := json.Unmarshal(payload, &in); err != nil {
		return err
	}
	var paymentID string
	var amount int
	err := tx.QueryRow(ctx, `select payment_id, amount from refunds where id = $1 and status = 'pending' for update`, in.Refund).
		Scan(&paymentID, &amount)
	if db.NotFound(err) {
		return nil // a webhook was faster
	}
	if err != nil {
		return err
	}
	p, err := db.One[Payment](ctx, tx, `select `+paymentColumns+` from payments where id = $1 for update`, paymentID)
	if err != nil {
		return err
	}
	done, err := s.provider.Refund(ctx, p, in.Refund, amount)
	if err != nil {
		return fmt.Errorf("provider refund: %w", err) // the queue tries again
	}
	if !done {
		return nil // the webhook will finish it
	}
	return s.finishRefund(ctx, tx, p)
}

func (s *Service) finishRefund(ctx context.Context, tx db.Tx, p Payment) error {
	var reason string
	err := tx.QueryRow(ctx, `update refunds set status = 'succeeded', updated_at = now()
		where payment_id = $1 and status = 'pending' returning reason`, p.ID).Scan(&reason)
	if db.NotFound(err) {
		return nil // already finished, or refunded from the provider's own cabinet
	}
	if err != nil {
		return err
	}
	if p, err = setStatus(ctx, tx, p.ID, "refunded", ""); err != nil {
		return err
	}
	return s.hooks.PaymentRefunded(ctx, tx, p, reason)
}

// ── For the admin pages ───────────────────────────────────────────────────

func ForOrder(ctx context.Context, tx db.Tx, orderID string) ([]Payment, []Refund, error) {
	list, err := db.All[Payment](ctx, tx, `select `+paymentColumns+` from payments where order_id = $1 order by created_at`, orderID)
	if err != nil {
		return nil, nil, err
	}
	refunds, err := db.All[Refund](ctx, tx, `select r.id, r.payment_id, r.amount, r.status, r.reason, r.created_at
		from refunds r join payments p on p.id = r.payment_id where p.order_id = $1 order by r.created_at`, orderID)
	return list, refunds, err
}

type WebhookRecord struct {
	ID          string          `db:"id" json:"id"`
	Provider    string          `db:"provider" json:"provider"`
	EventID     string          `db:"event_id" json:"event_id"`
	Kind        string          `db:"kind" json:"kind"`
	Payload     json.RawMessage `db:"payload" json:"payload"`
	ReceivedAt  time.Time       `db:"received_at" json:"received_at"`
	ProcessedAt *time.Time      `db:"processed_at" json:"processed_at"`
	Error       string          `db:"error" json:"error"`
}

func Webhooks(ctx context.Context, tx db.Tx, limit, offset int) ([]WebhookRecord, error) {
	return db.All[WebhookRecord](ctx, tx, `select id, provider, event_id, kind, payload, received_at, processed_at, error
		from webhook_events order by received_at desc limit $1 offset $2`, limit, offset)
}
