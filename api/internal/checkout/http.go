package checkout

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"kasa/api/internal/audit"
	"kasa/api/internal/catalog"
	"kasa/api/internal/identity"
	"kasa/api/internal/ledger"
	"kasa/api/internal/orders"
	"kasa/api/internal/payments"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/jobs"
	"kasa/api/internal/platform/mail"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
	"kasa/api/internal/tickets"
)

func (s *Service) Routes(mux *http.ServeMux) {
	staff := s.tenants.Member(tenancy.Staff...)
	platform := identity.Platform("admin", "support")

	// The buyer: no account, the signed link is the key.
	mux.Handle("POST /api/o/{slug}/quote", web.Handler(s.handleQuote))
	mux.Handle("POST /api/o/{slug}/orders", web.Handler(s.handlePlace))
	mux.Handle("GET /api/orders/{id}", web.Handler(s.handleOrder))
	mux.Handle("POST /api/orders/{id}/pay", web.Handler(s.handlePay))
	mux.Handle("POST /api/orders/{id}/cancel", web.Handler(s.handleCancel))

	// The organizer's cabinet.
	mux.Handle("GET /api/admin/{org}/dashboard", staff(web.Handler(s.handleDashboard)))
	mux.Handle("GET /api/admin/{org}/orders", staff(web.Handler(s.handleOrders)))
	mux.Handle("GET /api/admin/{org}/orders.csv", staff(web.Handler(s.handleExport)))
	mux.Handle("GET /api/admin/{org}/orders/{id}", staff(web.Handler(s.handleAdminOrder)))
	mux.Handle("POST /api/admin/{org}/orders/{id}/refund", staff(web.Handler(s.handleRefund)))
	mux.Handle("POST /api/admin/{org}/orders/{id}/resend", staff(web.Handler(s.handleResend)))

	// The platform's admin: what moves under the hood.
	mux.Handle("GET /api/platform/overview", platform(web.Handler(s.handleOverview)))
	mux.Handle("GET /api/platform/webhooks", platform(web.Handler(s.handleWebhooks)))
	mux.Handle("GET /api/platform/jobs", platform(web.Handler(s.handleJobs)))
	mux.Handle("POST /api/platform/jobs/{id}/retry", identity.Platform("admin")(web.Handler(s.handleJobRetry)))
	mux.Handle("GET /api/platform/emails", platform(web.Handler(s.handleEmails)))
}

// ── The buyer ─────────────────────────────────────────────────────────────

func (s *Service) organizer(r *http.Request) (tenancy.Organizer, error) {
	var org tenancy.Organizer
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		org, e = tenancy.BySlug(r.Context(), tx, r.PathValue("slug"))
		return e
	})
	if db.NotFound(err) || (err == nil && org.Status != "active") {
		return org, web.ErrNotFound
	}
	return org, err
}

// Quote answers "how much will it be?" while the buyer fills the form.
func (s *Service) handleQuote(w http.ResponseWriter, r *http.Request) error {
	var in Request
	if err := web.Read(r, &in); err != nil {
		return err
	}
	org, err := s.organizer(r)
	if err != nil {
		return err
	}
	var quote Quote
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) (e error) {
		quote, e = price(r.Context(), tx, in.EventID, in.Items, in.Promo)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, quote)
}

func (s *Service) handlePlace(w http.ResponseWriter, r *http.Request) error {
	var in Request
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if ok, wait := s.limiter.Allow(s.auth.IP(r)); !ok {
		return web.ErrTooMany(wait)
	}
	org, err := s.organizer(r)
	if err != nil {
		return err
	}
	order, err := s.Place(r.Context(), org, in)
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"id": order.ID, "key": s.signer.Sign("order", order.ID), "status": order.Status})
}

// authorized checks the signature of an order link.
func (s *Service) authorized(r *http.Request) (orderID string, err error) {
	if orderID, err = web.ID(r, "id"); err != nil {
		return "", err
	}
	if !s.signer.Valid("order", orderID, r.URL.Query().Get("key")) {
		return "", web.ErrNotFound
	}
	return orderID, nil
}

type orderView struct {
	orders.Order
	Items     []orders.Item    `json:"items"`
	Tickets   []tickets.Ticket `json:"tickets"`
	Event     catalog.Event    `json:"event"`
	Organizer tenancy.Public   `json:"organizer"`
	// What the buyer should know about the money.
	PaymentFailed string `json:"payment_failed"` // the reason of the last declined attempt
	Refunding     bool   `json:"refunding"`
}

func (s *Service) handleOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := s.authorized(r)
	if err != nil {
		return err
	}
	var v orderView
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		var err error
		if v.Order, err = orders.ByID(r.Context(), tx, id); err != nil {
			return err
		}
		if v.Items, err = orders.Items(r.Context(), tx, id); err != nil {
			return err
		}
		if v.Event, err = catalog.EventByID(r.Context(), tx, v.EventID); err != nil {
			return err
		}
		v.Event.Description = ""
		org, err := tenancy.ByID(r.Context(), tx, v.OrganizerID)
		if err != nil {
			return err
		}
		v.Organizer = tenancy.Public{ID: org.ID, Slug: org.Slug, Name: org.Name, Accent: org.Accent, URL: s.cfg.OrganizerURL(org.Slug)}
		v.Tickets = []tickets.Ticket{}
		if v.Status == "paid" {
			if v.Tickets, err = s.tickets.ForOrder(r.Context(), tx, id); err != nil {
				return err
			}
		}
		pays, refunds, err := payments.ForOrder(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if n := len(pays); n > 0 && pays[n-1].Status == "failed" && v.Status == "pending" {
			v.PaymentFailed = pays[n-1].FailureReason
			if v.PaymentFailed == "" {
				v.PaymentFailed = "Банк відхилив платіж"
			}
		}
		for _, refund := range refunds {
			v.Refunding = v.Refunding || refund.Status == "pending"
		}
		return nil
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	return web.OK(w, v)
}

// Pay returns the address of the provider's page. The buyer comes back to
// the same site they bought on, which may be the organizer's own domain.
func (s *Service) handlePay(w http.ResponseWriter, r *http.Request) error {
	id, err := s.authorized(r)
	if err != nil {
		return err
	}
	var in struct {
		Origin string `json:"origin"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	var order orders.Order
	var org tenancy.Organizer
	var title string
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		var err error
		if order, err = orders.ByID(r.Context(), tx, id); err != nil {
			return err
		}
		if org, err = tenancy.ByID(r.Context(), tx, order.OrganizerID); err != nil {
			return err
		}
		event, err := catalog.EventByID(r.Context(), tx, order.EventID)
		title = event.Title
		return err
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	if order.Status != "pending" || time.Now().After(order.ExpiresAt) {
		return web.Conflict("not_payable", "Час на оплату вийшов. Оформіть замовлення ще раз")
	}
	// The return address is ours to build. A page of our own, and of this
	// organizer, is the only place a buyer may be sent back to: otherwise
	// the link would be an open redirect.
	site := s.cfg.OrganizerURL(org.Slug)
	if u, err := url.Parse(in.Origin); err == nil && u.Host != "" {
		if found, err := s.tenants.Resolve(r.Context(), u.Host); err == nil && found.Organizer != nil && found.Organizer.ID == org.ID {
			site = s.cfg.Scheme + "://" + u.Host
		}
	}
	checkoutURL, err := s.payments.Start(r.Context(), org.ID, order.ID, order.Total,
		fmt.Sprintf("%s: квитки, замовлення %s", title, order.Number),
		s.OrderURL(site, order.ID), time.Until(order.ExpiresAt))
	if err != nil {
		return err
	}
	return web.OK(w, map[string]string{"checkout_url": checkoutURL})
}

func (s *Service) handleCancel(w http.ResponseWriter, r *http.Request) error {
	id, err := s.authorized(r)
	if err != nil {
		return err
	}
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		order, err := orders.Lock(r.Context(), tx, id)
		if err != nil {
			return err
		}
		if order.Status != "pending" {
			return web.Conflict("not_pending", "Це замовлення вже не можна скасувати")
		}
		return s.release(r.Context(), tx, order, "cancelled")
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

// ── The cabinet ───────────────────────────────────────────────────────────

func (s *Service) handleDashboard(w http.ResponseWriter, r *http.Request) error {
	org := tenancy.AccessOf(r.Context()).Organizer
	var stats orders.Stats
	var balance int64
	var recent []orders.Row
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var err error
		if stats, err = orders.Summary(r.Context(), tx); err != nil {
			return err
		}
		if balance, err = ledger.Balance(r.Context(), tx, org.ID); err != nil {
			return err
		}
		recent, err = orders.List(r.Context(), tx, orders.Filter{Status: "paid", Limit: 6})
		return err
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"stats": stats, "balance": balance, "recent": recent})
}

func filterOf(r *http.Request) (orders.Filter, error) {
	q := r.URL.Query()
	f := orders.Filter{Status: q.Get("status"), EventID: q.Get("event"), Query: strings.TrimSpace(q.Get("q"))}
	f.Limit, f.Offset = web.Page(r)
	if f.EventID != "" && len(f.EventID) != 36 {
		return f, web.BadRequest("Некоректна подія")
	}
	return f, nil
}

func (s *Service) handleOrders(w http.ResponseWriter, r *http.Request) error {
	f, err := filterOf(r)
	if err != nil {
		return err
	}
	var list []orders.Row
	err = s.db.Tenant(r.Context(), tenancy.AccessOf(r.Context()).Organizer.ID, func(tx db.Tx) (e error) {
		list, e = orders.List(r.Context(), tx, f)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

// Export gives the orders as a CSV file that Excel opens correctly.
func (s *Service) handleExport(w http.ResponseWriter, r *http.Request) error {
	f, err := filterOf(r)
	if err != nil {
		return err
	}
	f.Limit, f.Offset = 10_000, 0
	var list []orders.Row
	err = s.db.Tenant(r.Context(), tenancy.AccessOf(r.Context()).Organizer.ID, func(tx db.Tx) (e error) {
		list, e = orders.List(r.Context(), tx, f)
		return e
	})
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="zamovlennya.csv"`)
	w.Write([]byte("\xEF\xBB\xBF")) // the mark that tells Excel the file is UTF-8
	out := csv.NewWriter(w)
	out.Comma = ';'
	out.Write([]string{"Номер", "Дата", "Подія", "Покупець", "Пошта", "Квитків", "Сума, ₴", "Комісія, ₴", "Статус"})
	for _, o := range list {
		out.Write([]string{o.Number, o.CreatedAt.In(kyiv).Format("02.01.2006 15:04"), safeCell(o.EventTitle),
			safeCell(o.BuyerName), safeCell(o.BuyerEmail), fmt.Sprint(o.Tickets), decimal(o.Total), decimal(o.Fee), o.Status})
	}
	out.Flush()
	return out.Error()
}

// safeCell stops a spreadsheet from running a buyer's "name" as a formula:
// a cell that starts with = + - or @ gets an apostrophe in front.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func decimal(kopecks int) string { return fmt.Sprintf("%d,%02d", kopecks/100, kopecks%100) }

func (s *Service) handleAdminOrder(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	out := map[string]any{}
	err = s.db.Tenant(r.Context(), tenancy.AccessOf(r.Context()).Organizer.ID, func(tx db.Tx) error {
		order, err := orders.ByID(r.Context(), tx, id)
		if err != nil {
			return err
		}
		items, err := orders.Items(r.Context(), tx, id)
		if err != nil {
			return err
		}
		event, err := catalog.EventByID(r.Context(), tx, order.EventID)
		if err != nil {
			return err
		}
		issued, err := s.tickets.ForOrder(r.Context(), tx, id)
		if err != nil {
			return err
		}
		pays, refunds, err := payments.ForOrder(r.Context(), tx, id)
		if err != nil {
			return err
		}
		out = map[string]any{"order": order, "items": items, "event": event, "tickets": issued,
			"payments": pays, "refunds": refunds, "buyer_url": s.OrderURL(s.cfg.RootURL(), id)}
		return nil
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	return web.OK(w, out)
}

// Refund returns the whole order. The organizer pays it from their
// balance, so it must still be there: money already sent to their bank
// cannot be given to a buyer.
func (s *Service) handleRefund(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if len([]rune(in.Reason)) > 300 {
		return web.Invalid{"reason": "Не більше 300 символів"}.Err()
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	user, _ := identity.Current(r.Context())
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		if err := ledger.Lock(r.Context(), tx, org.ID); err != nil {
			return err
		}
		order, err := orders.Lock(r.Context(), tx, id)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if order.Status != "paid" {
			return web.Conflict("not_paid", "Повернути можна лише оплачене замовлення")
		}
		if order.Total == 0 {
			return web.Conflict("free", "Безкоштовне замовлення не має що повертати")
		}
		available, err := ledger.Available(r.Context(), tx, org.ID)
		if err != nil {
			return err
		}
		if int64(order.Total-order.Fee) > available {
			return web.Conflict("no_funds", "На балансі замало коштів: частину вже виплачено на ваш рахунок")
		}
		p, err := payments.SucceededFor(r.Context(), tx, order.ID)
		if err != nil {
			return err
		}
		if _, err := s.payments.Refund(r.Context(), tx, p, strings.TrimSpace(in.Reason), user.ID); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "order.refund", order.Number,
			map[string]any{"amount": order.Total, "reason": in.Reason})
	})
	if err != nil {
		return err
	}
	s.queue.Poke()
	return web.NoContent(w)
}

// Resend sends the tickets again: the buyer lost the letter.
func (s *Service) handleResend(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	err = s.db.Tenant(r.Context(), tenancy.AccessOf(r.Context()).Organizer.ID, func(tx db.Tx) error {
		order, err := orders.ByID(r.Context(), tx, id)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if order.Status != "paid" {
			return web.Conflict("not_paid", "Квитки є лише в оплаченому замовленні")
		}
		return s.mail.Send(r.Context(), tx, order.BuyerEmail, "Ваші квитки: замовлення "+order.Number,
			"Ваші квитки тут:\n"+s.OrderURL(s.cfg.RootURL(), order.ID)+"\n")
	})
	if err != nil {
		return err
	}
	s.queue.Poke()
	return web.NoContent(w)
}

// ── The platform ──────────────────────────────────────────────────────────

func (s *Service) handleOverview(w http.ResponseWriter, r *http.Request) error {
	out := map[string]any{}
	err := s.db.System(r.Context(), func(tx db.Tx) error {
		stats, err := orders.Summary(r.Context(), tx)
		if err != nil {
			return err
		}
		totals, err := ledger.Reconcile(r.Context(), tx)
		if err != nil {
			return err
		}
		var organizers, pending, events, failedJobs, stuckWebhooks int
		if err := tx.QueryRow(r.Context(), `select
			(select count(*) from organizers where status = 'active'),
			(select count(*) from organizers where status = 'pending'),
			(select count(*) from events where status = 'published'),
			(select count(*) from jobs where failed_at is not null),
			(select count(*) from webhook_events where processed_at is null)`).
			Scan(&organizers, &pending, &events, &failedJobs, &stuckWebhooks); err != nil {
			return err
		}
		out = map[string]any{"stats": stats, "ledger": totals, "organizers": organizers, "pending": pending,
			"events": events, "failed_jobs": failedJobs, "stuck_webhooks": stuckWebhooks, "provider": s.cfg.Provider}
		return nil
	})
	if err != nil {
		return err
	}
	return web.OK(w, out)
}

func (s *Service) handleWebhooks(w http.ResponseWriter, r *http.Request) error {
	limit, offset := web.Page(r)
	var list []payments.WebhookRecord
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = payments.Webhooks(r.Context(), tx, limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

func (s *Service) handleJobs(w http.ResponseWriter, r *http.Request) error {
	limit, offset := web.Page(r)
	var list []jobs.Job
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = jobs.List(r.Context(), tx, limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

func (s *Service) handleJobRetry(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		if err := jobs.Retry(r.Context(), tx, id); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), "", "job.retry", id, nil)
	})
	if err != nil {
		return err
	}
	s.queue.Poke()
	return web.NoContent(w)
}

func (s *Service) handleEmails(w http.ResponseWriter, r *http.Request) error {
	limit, offset := web.Page(r)
	var list []mail.Email
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = mail.List(r.Context(), tx, limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}
