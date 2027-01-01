// Package catalog holds what is for sale: events, their ticket types with
// the number of seats, and promo codes. It counts seats and nothing more:
// it does not know about orders or money.
package catalog

import (
	"context"
	"strings"
	"time"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
)

var Categories = []string{"concert", "theatre", "standup", "lecture", "festival", "kids", "sport", "other"}

type Event struct {
	ID          string     `db:"id" json:"id"`
	OrganizerID string     `db:"organizer_id" json:"organizer_id"`
	Slug        string     `db:"slug" json:"slug"`
	Title       string     `db:"title" json:"title"`
	Summary     string     `db:"summary" json:"summary"`
	Description string     `db:"description" json:"description"`
	Category    string     `db:"category" json:"category"`
	Venue       string     `db:"venue" json:"venue"`
	City        string     `db:"city" json:"city"`
	StartsAt    time.Time  `db:"starts_at" json:"starts_at"`
	EndsAt      *time.Time `db:"ends_at" json:"ends_at"`
	Cover       string     `db:"cover" json:"cover"`
	Status      string     `db:"status" json:"status"`
	CreatedAt   time.Time  `db:"created_at" json:"created_at"`
}

const eventColumns = `id, organizer_id, slug, title, summary, description, category, venue, city,
	starts_at, ends_at, cover, status, created_at`

type TicketType struct {
	ID          string     `db:"id" json:"id"`
	EventID     string     `db:"event_id" json:"event_id"`
	Name        string     `db:"name" json:"name"`
	Description string     `db:"description" json:"description"`
	Price       int        `db:"price" json:"price"`
	Capacity    int        `db:"capacity" json:"capacity"`
	Sold        int        `db:"sold" json:"sold"`
	Held        int        `db:"held" json:"held"`
	MaxPerOrder int        `db:"max_per_order" json:"max_per_order"`
	SalesEnd    *time.Time `db:"sales_end" json:"sales_end"`
	Position    int        `db:"position" json:"position"`
	// A plan of the hall: rows of seats. Zero means tickets are sold by count.
	SeatRows    int `db:"seat_rows" json:"seat_rows"`
	SeatsPerRow int `db:"seats_per_row" json:"seats_per_row"`
}

const typeColumns = `id, event_id, name, description, price, capacity, sold, held, max_per_order, sales_end, position,
	seat_rows, seats_per_row`

// Available is how many tickets can be bought right now.
func (t TicketType) Available() int { return t.Capacity - t.Sold - t.Held }

func EventByID(ctx context.Context, tx db.Tx, id string) (Event, error) {
	return db.One[Event](ctx, tx, `select `+eventColumns+` from events where id = $1`, id)
}

func Types(ctx context.Context, tx db.Tx, eventID string) ([]TicketType, error) {
	return db.All[TicketType](ctx, tx, `select `+typeColumns+` from ticket_types where event_id = $1 order by position, price`, eventID)
}

func TypeByID(ctx context.Context, tx db.Tx, id string) (TicketType, error) {
	return db.One[TicketType](ctx, tx, `select `+typeColumns+` from ticket_types where id = $1`, id)
}

// ── Seats ─────────────────────────────────────────────────────────────────
//
// A seat goes through: free → held (an unpaid order keeps it for some
// minutes) → sold, or back to free. Each step is one UPDATE whose WHERE is
// the rule itself, so two buyers racing for the last ticket cannot both
// win: the database lets exactly one of the two statements change the row.

// ErrSoldOut is returned by Hold when there are not enough free seats.
var ErrSoldOut = web.Conflict("sold_out", "На жаль, стільки квитків уже немає")

// Hold takes n free seats for an unpaid order.
func Hold(ctx context.Context, tx db.Tx, typeID string, n int) error {
	tag, err := tx.Exec(ctx, `update ticket_types set held = held + $2
		where id = $1 and capacity - sold - held >= $2 and (sales_end is null or sales_end > now())`, typeID, n)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrSoldOut
	}
	return err
}

// Release returns held seats: the order expired or was cancelled.
func Release(ctx context.Context, tx db.Tx, typeID string, n int) error {
	_, err := tx.Exec(ctx, `update ticket_types set held = held - $2 where id = $1`, typeID, n)
	return err
}

// Sell turns held seats into sold ones: the order is paid.
func Sell(ctx context.Context, tx db.Tx, typeID string, n int) error {
	_, err := tx.Exec(ctx, `update ticket_types set held = held - $2, sold = sold + $2 where id = $1`, typeID, n)
	return err
}

// Unsell returns sold seats to sale: the order was refunded.
func Unsell(ctx context.Context, tx db.Tx, typeID string, n int) error {
	_, err := tx.Exec(ctx, `update ticket_types set sold = sold - $2 where id = $1`, typeID, n)
	return err
}

// ── Promo codes ───────────────────────────────────────────────────────────

type Promo struct {
	ID        string     `db:"id" json:"id"`
	Code      string     `db:"code" json:"code"`
	Percent   int        `db:"percent" json:"percent"`
	MaxUses   *int       `db:"max_uses" json:"max_uses"`
	Used      int        `db:"used" json:"used"`
	ExpiresAt *time.Time `db:"expires_at" json:"expires_at"`
	CreatedAt time.Time  `db:"created_at" json:"created_at"`
}

const promoColumns = `id, code, percent, max_uses, used, expires_at, created_at`

var ErrPromo = &web.Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми",
	Fields: map[string]string{"promo": "Промокод не діє"}}

// FindPromo returns a code that can still be used, in the current tenant.
func FindPromo(ctx context.Context, tx db.Tx, code string) (Promo, error) {
	p, err := db.One[Promo](ctx, tx, `select `+promoColumns+` from promo_codes
		where code = $1 and (expires_at is null or expires_at > now()) and (max_uses is null or used < max_uses)`,
		strings.ToUpper(strings.TrimSpace(code)))
	if db.NotFound(err) {
		return p, ErrPromo
	}
	return p, err
}

// UsePromo spends one use. The WHERE repeats the limit, so the last use
// cannot be spent twice.
func UsePromo(ctx context.Context, tx db.Tx, id string) error {
	tag, err := tx.Exec(ctx, `update promo_codes set used = used + 1
		where id = $1 and (max_uses is null or used < max_uses)`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrPromo
	}
	return err
}

// ReturnPromo gives a use back: the order was never paid.
func ReturnPromo(ctx context.Context, tx db.Tx, id string) error {
	_, err := tx.Exec(ctx, `update promo_codes set used = greatest(used - 1, 0) where id = $1`, id)
	return err
}

// ── Slugs ─────────────────────────────────────────────────────────────────

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "h", 'ґ': "g", 'д': "d", 'е': "e", 'є': "ye", 'ж': "zh", 'з': "z",
	'и': "y", 'і': "i", 'ї': "yi", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p",
	'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "shch",
	'ь': "", 'ю': "yu", 'я': "ya", '’': "", '\'': "",
}

// Slugify turns «Джаз на даху» into "dzhaz-na-dakhu" for the address bar.
func Slugify(title string) string {
	var b strings.Builder
	dash := true // no dash at the start
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if latin, ok := translit[r]; ok {
				b.WriteString(latin)
				if latin != "" {
					dash = false
				}
			} else if !dash {
				b.WriteByte('-')
				dash = true
			}
		}
		if b.Len() >= 50 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if len(slug) < 2 {
		slug = "podiya"
	}
	return slug
}
