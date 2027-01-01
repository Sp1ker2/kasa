// Package orders stores orders and guards their states. It has no HTTP and
// calls nobody: the checkout package decides when an order moves on.
//
//	pending ──► paid ──► refunded
//	   │
//	   ├──► expired     nobody paid in time; the seats went back on sale
//	   └──► cancelled   the buyer changed their mind
//
// A late payment may still turn an expired or cancelled order into a paid
// one, if its seats are still free.
package orders

import (
	"context"
	"time"

	"kasa/api/internal/platform/db"
)

type Order struct {
	ID          string     `db:"id" json:"id"`
	OrganizerID string     `db:"organizer_id" json:"organizer_id"`
	EventID     string     `db:"event_id" json:"event_id"`
	Number      string     `db:"number" json:"number"`
	Status      string     `db:"status" json:"status"`
	BuyerEmail  string     `db:"buyer_email" json:"buyer_email"`
	BuyerName   string     `db:"buyer_name" json:"buyer_name"`
	Subtotal    int        `db:"subtotal" json:"subtotal"`
	Discount    int        `db:"discount" json:"discount"`
	Total       int        `db:"total" json:"total"`
	Fee         int        `db:"fee" json:"fee"`
	PromoCodeID *string    `db:"promo_code_id" json:"-"`
	ExpiresAt   time.Time  `db:"expires_at" json:"expires_at"`
	PaidAt      *time.Time `db:"paid_at" json:"paid_at"`
	CreatedAt   time.Time  `db:"created_at" json:"created_at"`
}

const columns = `id, organizer_id, event_id, number, status, buyer_email, buyer_name, subtotal, discount,
	total, fee, promo_code_id, expires_at, paid_at, created_at`

type Item struct {
	ID           string `db:"id" json:"id"`
	TicketTypeID string `db:"ticket_type_id" json:"ticket_type_id"`
	Name         string `db:"name" json:"name"`
	UnitPrice    int    `db:"unit_price" json:"unit_price"`
	Quantity     int    `db:"quantity" json:"quantity"`
	// The seats the buyer picked, for a ticket type with a plan of the hall.
	SeatIDs []string `db:"seat_ids" json:"-"`
}

func Insert(ctx context.Context, tx db.Tx, o Order, items []Item) error {
	_, err := tx.Exec(ctx, `insert into orders (id, organizer_id, event_id, number, buyer_email, buyer_name,
		subtotal, discount, total, fee, promo_code_id, expires_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		o.ID, o.OrganizerID, o.EventID, o.Number, o.BuyerEmail, o.BuyerName,
		o.Subtotal, o.Discount, o.Total, o.Fee, o.PromoCodeID, o.ExpiresAt)
	if err != nil {
		return err
	}
	for _, item := range items {
		if _, err := tx.Exec(ctx, `insert into order_items (id, organizer_id, order_id, ticket_type_id, name, unit_price, quantity, seat_ids)
			values ($1, $2, $3, $4, $5, $6, $7, $8::text[]::uuid[])`,
			item.ID, o.OrganizerID, o.ID, item.TicketTypeID, item.Name, item.UnitPrice, item.Quantity, seatIDs(item)); err != nil {
			return err
		}
	}
	return nil
}

func seatIDs(item Item) []string {
	if item.SeatIDs == nil {
		return []string{}
	}
	return item.SeatIDs
}

func ByID(ctx context.Context, tx db.Tx, id string) (Order, error) {
	return db.One[Order](ctx, tx, `select `+columns+` from orders where id = $1`, id)
}

// Lock reads an order and makes every other change of it wait until this
// transaction ends. Each state change starts with it, so a webhook, the
// expiry job and a buyer pressing "cancel" at one moment run one by one.
func Lock(ctx context.Context, tx db.Tx, id string) (Order, error) {
	return db.One[Order](ctx, tx, `select `+columns+` from orders where id = $1 for update`, id)
}

func Items(ctx context.Context, tx db.Tx, orderID string) ([]Item, error) {
	return db.All[Item](ctx, tx, `select id, ticket_type_id, name, unit_price, quantity, seat_ids::text[] as seat_ids
		from order_items where order_id = $1 order by unit_price desc, name`, orderID)
}

// SetStatus moves a locked order to a new state.
func SetStatus(ctx context.Context, tx db.Tx, id, status string) error {
	_, err := tx.Exec(ctx, `update orders set status = $2,
		paid_at = case when $2 = 'paid' then now() else paid_at end where id = $1`, id, status)
	return err
}

// Fee is the platform's share of a total: basis points, rounded half up.
func Fee(total, feeBps int) int {
	return (total*feeBps + 5000) / 10000
}

// ── Reading for the cabinet ───────────────────────────────────────────────

type Row struct {
	Order
	EventTitle string `db:"event_title" json:"event_title"`
	Tickets    int    `db:"tickets" json:"tickets"`
}

type Filter struct {
	Status  string
	EventID string
	Query   string // number, e-mail or name
	Limit   int
	Offset  int
}

// List returns the orders of the current tenant, newest first. Orders
// nobody paid for are noise and are shown only when asked for by status.
func List(ctx context.Context, tx db.Tx, f Filter) ([]Row, error) {
	return db.All[Row](ctx, tx, `select o.id, o.organizer_id, o.event_id, o.number, o.status, o.buyer_email, o.buyer_name,
		o.subtotal, o.discount, o.total, o.fee, o.promo_code_id, o.expires_at, o.paid_at, o.created_at,
		e.title as event_title,
		(select coalesce(sum(quantity), 0) from order_items i where i.order_id = o.id)::int as tickets
		from orders o join events e on e.id = o.event_id
		where (($1 = '' and o.status in ('paid', 'refunded', 'pending')) or o.status = $1)
		and ($2 = '' or o.event_id = nullif($2, '')::uuid)
		and ($3 = '' or o.number ilike $3 || '%' or o.buyer_email ilike '%' || $3 || '%' or o.buyer_name ilike '%' || $3 || '%')
		order by o.created_at desc limit $4 offset $5`, f.Status, f.EventID, f.Query, f.Limit, f.Offset)
}

type Day struct {
	Day     time.Time `db:"day" json:"day"`
	Revenue int64     `db:"revenue" json:"revenue"`
	Tickets int       `db:"tickets" json:"tickets"`
}

type Stats struct {
	Revenue      int64 `json:"revenue"`       // paid orders, all time
	Tickets      int   `json:"tickets"`       // tickets in paid orders
	Orders       int   `json:"orders"`        // paid orders
	Unpaid       int   `json:"unpaid"`        // expired and cancelled
	Refunded     int   `json:"refunded"`      // refunded orders
	Days         []Day `json:"days"`          // the last 30 days, every day present
	RevenueMonth int64 `json:"revenue_month"` // the sum of Days
}

// Summary counts the sales of the current tenant.
func Summary(ctx context.Context, tx db.Tx) (Stats, error) {
	var s Stats
	err := tx.QueryRow(ctx, `select
		coalesce(sum(total) filter (where status = 'paid'), 0),
		count(*) filter (where status = 'paid'),
		count(*) filter (where status in ('expired', 'cancelled')),
		count(*) filter (where status = 'refunded')
		from orders`).Scan(&s.Revenue, &s.Orders, &s.Unpaid, &s.Refunded)
	if err != nil {
		return s, err
	}
	if err := tx.QueryRow(ctx, `select coalesce(sum(i.quantity), 0) from order_items i
		join orders o on o.id = i.order_id where o.status = 'paid'`).Scan(&s.Tickets); err != nil {
		return s, err
	}
	// generate_series gives a row for every day, so a day without sales is
	// a zero on the chart and not a gap.
	s.Days, err = db.All[Day](ctx, tx, `select d::timestamptz as day,
		coalesce(sum(o.total), 0)::bigint as revenue,
		coalesce(sum((select sum(quantity) from order_items i where i.order_id = o.id)), 0)::int as tickets
		from generate_series(date_trunc('day', now() at time zone 'Europe/Kyiv') - interval '29 days',
		                     date_trunc('day', now() at time zone 'Europe/Kyiv'), interval '1 day') d
		left join orders o on o.status = 'paid'
			and date_trunc('day', o.paid_at at time zone 'Europe/Kyiv') = d
		group by d order by d`)
	for _, day := range s.Days {
		s.RevenueMonth += day.Revenue
	}
	return s, err
}
