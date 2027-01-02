package catalog

import (
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"kasa/api/internal/audit"
	"kasa/api/internal/identity"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
)

type Service struct {
	db      *db.DB
	auth    *identity.Service
	tenants *tenancy.Service
}

func New(d *db.DB, auth *identity.Service, tenants *tenancy.Service) *Service {
	return &Service{db: d, auth: auth, tenants: tenants}
}

func (s *Service) Routes(mux *http.ServeMux) {
	staff := s.tenants.Member(tenancy.Staff...)
	anyone := s.tenants.Member(tenancy.Anyone...)

	mux.Handle("GET /api/events", web.Handler(s.handlePublicAll))
	mux.Handle("GET /api/o/{slug}/events", web.Handler(s.handlePublicList))
	mux.Handle("GET /api/o/{slug}/events/{event}", web.Handler(s.handlePublicEvent))

	mux.Handle("GET /api/admin/{org}/events", anyone(web.Handler(s.handleList)))
	mux.Handle("POST /api/admin/{org}/events", staff(web.Handler(s.handleCreate)))
	mux.Handle("GET /api/admin/{org}/events/{id}", anyone(web.Handler(s.handleGet)))
	mux.Handle("PUT /api/admin/{org}/events/{id}", staff(web.Handler(s.handleUpdate)))
	mux.Handle("POST /api/admin/{org}/events/{id}/status", staff(web.Handler(s.handleStatus)))
	mux.Handle("DELETE /api/admin/{org}/events/{id}", staff(web.Handler(s.handleDelete)))
	mux.Handle("POST /api/admin/{org}/events/{id}/types", staff(web.Handler(s.handleTypeSave)))
	mux.Handle("PUT /api/admin/{org}/events/{id}/types/{type}", staff(web.Handler(s.handleTypeSave)))
	mux.Handle("DELETE /api/admin/{org}/events/{id}/types/{type}", staff(web.Handler(s.handleTypeDelete)))
	mux.Handle("PUT /api/admin/{org}/events/{id}/hall", staff(web.Handler(s.handleHall)))
	mux.Handle("GET /api/admin/{org}/promos", staff(web.Handler(s.handlePromos)))
	mux.Handle("POST /api/admin/{org}/promos", staff(web.Handler(s.handlePromoCreate)))
	mux.Handle("DELETE /api/admin/{org}/promos/{id}", staff(web.Handler(s.handlePromoDelete)))
}

// ── The shop window ───────────────────────────────────────────────────────

// Card is an event in a list.
type Card struct {
	Event
	OrganizerSlug string `db:"organizer_slug" json:"organizer_slug"`
	OrganizerName string `db:"organizer_name" json:"organizer_name"`
	Accent        string `db:"organizer_accent" json:"organizer_accent"`
	PriceFrom     *int   `db:"price_from" json:"price_from"`
	Left          int    `db:"left" json:"left"`
}

const cardQuery = `select e.id, e.organizer_id, e.slug, e.title, e.summary, '' as description, e.category, e.venue,
	e.city, e.starts_at, e.ends_at, e.cover, e.status, e.created_at,
	o.slug as organizer_slug, o.name as organizer_name, o.accent as organizer_accent,
	(select min(price) from ticket_types t where t.event_id = e.id) as price_from,
	(select coalesce(sum(capacity - sold - held), 0) from ticket_types t where t.event_id = e.id)::int as left
	from events e join organizers o on o.id = e.organizer_id
	where e.status = 'published' and o.status = 'active'`

// Every published event of the platform, soonest first.
func (s *Service) handlePublicAll(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	limit, offset := web.Page(r)
	var list []Card
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = db.All[Card](r.Context(), tx, cardQuery+`
			and coalesce(e.ends_at, e.starts_at + interval '3 hours') > now()
			and ($1 = '' or e.category = $1)
			and ($2 = '' or e.city = $2)
			and ($3 = '' or e.title ilike '%' || $3 || '%' or e.venue ilike '%' || $3 || '%' or o.name ilike '%' || $3 || '%')
			order by e.starts_at limit $4 offset $5`,
			q.Get("category"), q.Get("city"), likeEscape(q.Get("q")), limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

// likeEscape makes % and _ in a search mean themselves.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(s))
}

func (s *Service) handlePublicList(w http.ResponseWriter, r *http.Request) error {
	var list []Card
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = db.All[Card](r.Context(), tx, cardQuery+` and o.slug = $1
			order by (coalesce(e.ends_at, e.starts_at + interval '3 hours') > now()) desc, e.starts_at`, r.PathValue("slug"))
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

// PublicType hides how many seats an organizer has in total.
type PublicType struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Price       int        `json:"price"`
	Available   int        `json:"available"`
	MaxPerOrder int        `json:"max_per_order"`
	SalesEnd    *time.Time `json:"sales_end"`
	OnSale      bool       `json:"on_sale"`
	Seated      bool       `json:"seated"`
}

// PublicSeat is a seat as a buyer sees it: free or not, and nothing about who took it.
type PublicSeat struct {
	ID     string `json:"id"`
	TypeID string `json:"type_id"`
	Row    int    `json:"row"`
	Number int    `json:"number"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Free   bool   `json:"free"`
}

func (s *Service) handlePublicEvent(w http.ResponseWriter, r *http.Request) error {
	var card Card
	var types []TicketType
	var seats []Seat
	err := s.db.System(r.Context(), func(tx db.Tx) error {
		var err error
		card, err = db.One[Card](r.Context(), tx, strings.Replace(cardQuery, "'' as description", "e.description", 1)+
			` and o.slug = $1 and e.slug = $2`, r.PathValue("slug"), r.PathValue("event"))
		if err != nil {
			return err
		}
		if types, err = Types(r.Context(), tx, card.ID); err != nil {
			return err
		}
		seats, err = Seats(r.Context(), tx, card.ID)
		return err
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	hall := make([]PublicSeat, 0, len(seats))
	for _, seat := range seats {
		hall = append(hall, PublicSeat{ID: seat.ID, TypeID: seat.TypeID, Row: seat.Row, Number: seat.Number, X: seat.X, Y: seat.Y, Free: seat.Status == "free"})
	}
	now := time.Now()
	over := card.StartsAt.Before(now)
	public := make([]PublicType, 0, len(types))
	for _, t := range types {
		public = append(public, PublicType{
			ID: t.ID, Name: t.Name, Description: t.Description, Price: t.Price,
			Available: min(t.Available(), t.MaxPerOrder), MaxPerOrder: t.MaxPerOrder, SalesEnd: t.SalesEnd,
			OnSale: !over && t.Available() > 0 && (t.SalesEnd == nil || t.SalesEnd.After(now)),
			Seated: t.Seated,
		})
	}
	return web.OK(w, map[string]any{"event": card, "types": public, "seats": hall})
}

// ── The cabinet: events ───────────────────────────────────────────────────

type row struct {
	Event
	Sold     int   `db:"sold" json:"sold"`
	Capacity int   `db:"capacity" json:"capacity"`
	Revenue  int64 `db:"revenue" json:"revenue"`
}

func (s *Service) handleList(w http.ResponseWriter, r *http.Request) error {
	org := tenancy.AccessOf(r.Context()).Organizer
	var list []row
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) (e error) {
		list, e = db.All[row](r.Context(), tx, `select e.id, e.organizer_id, e.slug, e.title, e.summary, '' as description,
			e.category, e.venue, e.city, e.starts_at, e.ends_at, e.cover, e.status, e.created_at,
			(select coalesce(sum(sold), 0) from ticket_types t where t.event_id = e.id)::int as sold,
			(select coalesce(sum(capacity), 0) from ticket_types t where t.event_id = e.id)::int as capacity,
			(select coalesce(sum(total), 0) from orders o where o.event_id = e.id and o.status = 'paid')::bigint as revenue
			from events e order by e.starts_at desc`)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

type eventInput struct {
	Title       string     `json:"title"`
	Summary     string     `json:"summary"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Venue       string     `json:"venue"`
	City        string     `json:"city"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      *time.Time `json:"ends_at"`
	Cover       string     `json:"cover"`
}

var coverPattern = regexp.MustCompile(`^[a-z0-9-]{0,40}$`)

func (in *eventInput) check() error {
	in.Title, in.Venue, in.City = strings.TrimSpace(in.Title), strings.TrimSpace(in.Venue), strings.TrimSpace(in.City)
	v := web.Invalid{}
	if n := utf8.RuneCountInString(in.Title); n < 3 || n > 120 {
		v.Add("title", "Назва: від 3 до 120 символів")
	}
	if utf8.RuneCountInString(in.Summary) > 200 {
		v.Add("summary", "Не більше 200 символів")
	}
	if utf8.RuneCountInString(in.Description) > 10_000 {
		v.Add("description", "Не більше 10 000 символів")
	}
	if !slices.Contains(Categories, in.Category) {
		v.Add("category", "Виберіть категорію")
	}
	if in.Venue == "" || utf8.RuneCountInString(in.Venue) > 120 {
		v.Add("venue", "Вкажіть місце проведення")
	}
	if in.City == "" || utf8.RuneCountInString(in.City) > 60 {
		v.Add("city", "Вкажіть місто")
	}
	if in.StartsAt.IsZero() {
		v.Add("starts_at", "Вкажіть дату й час початку")
	}
	if in.EndsAt != nil && !in.EndsAt.After(in.StartsAt) {
		v.Add("ends_at", "Кінець має бути після початку")
	}
	if !coverPattern.MatchString(in.Cover) {
		v.Add("cover", "Невідома обкладинка")
	}
	return v.Err()
}

func (s *Service) handleCreate(w http.ResponseWriter, r *http.Request) error {
	var in eventInput
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	if in.StartsAt.Before(time.Now()) {
		return web.Invalid{"starts_at": "Початок має бути в майбутньому"}.Err()
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var event Event
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		// The address comes from the title; a taken one gets a short tail.
		slug := Slugify(in.Title)
		var taken bool
		if err := tx.QueryRow(r.Context(), `select exists(select 1 from events where slug = $1)`, slug).Scan(&taken); err != nil {
			return err
		}
		if taken {
			slug += "-" + strings.ToLower(sign.Code(4))
		}
		var err error
		event, err = db.One[Event](r.Context(), tx, `insert into events
			(id, organizer_id, slug, title, summary, description, category, venue, city, starts_at, ends_at, cover)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) returning `+eventColumns,
			web.NewID(), org.ID, slug, in.Title, in.Summary, in.Description, in.Category, in.Venue, in.City,
			in.StartsAt, in.EndsAt, in.Cover)
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "event.created", event.Title, nil)
	})
	if err != nil {
		return err
	}
	return web.OK(w, event)
}

func (s *Service) handleGet(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var event Event
	var types []TicketType
	seats := []Seat{}
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var err error
		if event, err = EventByID(r.Context(), tx, id); err != nil {
			return err
		}
		if types, err = Types(r.Context(), tx, id); err != nil {
			return err
		}
		if list, err := Seats(r.Context(), tx, id); err != nil {
			return err
		} else if list != nil {
			seats = list
		}
		return nil
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"event": event, "types": types, "seats": seats})
}

func (s *Service) handleUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	var in eventInput
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var event Event
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var err error
		event, err = db.One[Event](r.Context(), tx, `update events set title = $2, summary = $3, description = $4,
			category = $5, venue = $6, city = $7, starts_at = $8, ends_at = $9, cover = $10
			where id = $1 returning `+eventColumns,
			id, in.Title, in.Summary, in.Description, in.Category, in.Venue, in.City, in.StartsAt, in.EndsAt, in.Cover)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "event.updated", event.Title, nil)
	})
	if err != nil {
		return err
	}
	return web.OK(w, event)
}

// Publishing needs an approved organizer and something to sell.
func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Status string `json:"status"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if !slices.Contains([]string{"draft", "published", "cancelled"}, in.Status) {
		return web.BadRequest("Невідомий статус")
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var event Event
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		current, err := db.One[Event](r.Context(), tx, `select `+eventColumns+` from events where id = $1 for update`, id)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if current.Status == "cancelled" {
			return web.Conflict("cancelled", "Скасовану подію не можна відновити")
		}
		if in.Status == "published" {
			if org.Status != "active" {
				return web.Conflict("not_approved", "Публікувати можна після перевірки вашої сторінки платформою")
			}
			var types int
			if err := tx.QueryRow(r.Context(), `select count(*) from ticket_types where event_id = $1`, id).Scan(&types); err != nil {
				return err
			}
			if types == 0 {
				return web.Conflict("no_tickets", "Додайте хоча б один вид квитків")
			}
		}
		if in.Status == "draft" {
			var sold int
			if err := tx.QueryRow(r.Context(), `select coalesce(sum(sold + held), 0) from ticket_types where event_id = $1`, id).Scan(&sold); err != nil {
				return err
			}
			if sold > 0 {
				return web.Conflict("has_sales", "Квитки вже купують: подію можна лише скасувати")
			}
		}
		event, err = db.One[Event](r.Context(), tx, `update events set status = $2 where id = $1 returning `+eventColumns, id, in.Status)
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "event."+in.Status, event.Title, nil)
	})
	if err != nil {
		return err
	}
	return web.OK(w, event)
}

func (s *Service) handleDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var orders int
		if err := tx.QueryRow(r.Context(), `select count(*) from orders where event_id = $1`, id).Scan(&orders); err != nil {
			return err
		}
		if orders > 0 {
			return web.Conflict("has_orders", "У події є замовлення: її можна лише скасувати")
		}
		var title string
		err := tx.QueryRow(r.Context(), `delete from events where id = $1 returning title`, id).Scan(&title)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "event.deleted", title, nil)
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

// ── The cabinet: ticket types ─────────────────────────────────────────────

// One handler creates (POST) and changes (PUT) a ticket type.
func (s *Service) handleTypeSave(w http.ResponseWriter, r *http.Request) error {
	eventID, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Name        string     `json:"name"`
		Description string     `json:"description"`
		Price       int        `json:"price"`
		Capacity    int        `json:"capacity"`
		MaxPerOrder int        `json:"max_per_order"`
		SalesEnd    *time.Time `json:"sales_end"`
		Position    int        `json:"position"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.MaxPerOrder == 0 {
		in.MaxPerOrder = 10
	}
	v := web.Invalid{}
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 60 {
		v.Add("name", "Назва: до 60 символів")
	}
	if utf8.RuneCountInString(in.Description) > 300 {
		v.Add("description", "Не більше 300 символів")
	}
	// A free ticket is fine. A paid one cannot be cheaper than what the
	// payment itself costs.
	if in.Price < 0 || in.Price > 10_000_000 || (in.Price > 0 && in.Price < 1000) {
		v.Add("price", "Ціна: 0 або від 10 до 100 000 ₴")
	}
	// Zero is for a zone of the hall: its seats are drawn later, and
	// their number becomes the number of tickets.
	if in.Capacity < 0 || in.Capacity > 100_000 {
		v.Add("capacity", "Кількість: від 0 до 100 000")
	}
	if in.MaxPerOrder < 1 || in.MaxPerOrder > 50 {
		v.Add("max_per_order", "В одні руки: від 1 до 50")
	}
	if err := v.Err(); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var t TicketType
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		event, err := EventByID(r.Context(), tx, eventID)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if r.Method == http.MethodPost {
			t, err = db.One[TicketType](r.Context(), tx, `insert into ticket_types
				(id, organizer_id, event_id, name, description, price, capacity, max_per_order, sales_end, position)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) returning `+typeColumns,
				web.NewID(), org.ID, eventID, in.Name, in.Description, in.Price, in.Capacity, in.MaxPerOrder, in.SalesEnd, in.Position)
		} else {
			typeID, idErr := web.ID(r, "type")
			if idErr != nil {
				return idErr
			}
			// The price of a type that is already selling stays: orders hold
			// their own copy, but a changed price under a buyer's hands is a surprise.
			t, err = db.One[TicketType](r.Context(), tx, `update ticket_types set name = $3, description = $4,
				price = case when sold + held > 0 then price else $5 end,
				capacity = case when seated then capacity else $6 end,
				max_per_order = $7, sales_end = $8, position = $9
				where id = $1 and event_id = $2 and (seated or $6 >= sold + held) returning `+typeColumns,
				typeID, eventID, in.Name, in.Description, in.Price, in.Capacity, in.MaxPerOrder, in.SalesEnd, in.Position)
			if db.NotFound(err) {
				return web.Invalid{"capacity": "Не менше, ніж уже продано й заброньовано"}.Err()
			}
		}
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "tickets.saved", event.Title+": "+t.Name,
			map[string]int{"price": t.Price, "capacity": t.Capacity})
	})
	if err != nil {
		return err
	}
	return web.OK(w, t)
}

func (s *Service) handleTypeDelete(w http.ResponseWriter, r *http.Request) error {
	eventID, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	typeID, err := web.ID(r, "type")
	if err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var used bool
		if err := tx.QueryRow(r.Context(), `select exists(select 1 from order_items where ticket_type_id = $1)`, typeID).Scan(&used); err != nil {
			return err
		}
		if used {
			return web.Conflict("has_orders", "Ці квитки вже замовляли. Зменште кількість, щоб зупинити продаж")
		}
		tag, err := tx.Exec(r.Context(), `delete from ticket_types where id = $1 and event_id = $2`, typeID, eventID)
		if err == nil && tag.RowsAffected() == 0 {
			return web.ErrNotFound
		}
		return err
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

// handleHall saves the hall as the organizer has drawn it: every seat
// with its place on the sheet and its zone.
func (s *Service) handleHall(w http.ResponseWriter, r *http.Request) error {
	eventID, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Seats []Spot `json:"seats"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var types []TicketType
	seats := []Seat{}
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		event, err := EventByID(r.Context(), tx, eventID)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := Draw(r.Context(), tx, org.ID, eventID, in.Seats); err != nil {
			return err
		}
		if types, err = Types(r.Context(), tx, eventID); err != nil {
			return err
		}
		if list, err := Seats(r.Context(), tx, eventID); err != nil {
			return err
		} else if list != nil {
			seats = list
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "hall.saved", event.Title,
			map[string]any{"seats": len(seats)})
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"types": types, "seats": seats})
}

// ── The cabinet: promo codes ──────────────────────────────────────────────

var promoPattern = regexp.MustCompile(`^[A-Z0-9]{3,20}$`)

func (s *Service) handlePromos(w http.ResponseWriter, r *http.Request) error {
	org := tenancy.AccessOf(r.Context()).Organizer
	var list []Promo
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) (e error) {
		list, e = db.All[Promo](r.Context(), tx, `select `+promoColumns+` from promo_codes order by created_at desc`)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

func (s *Service) handlePromoCreate(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code      string     `json:"code"`
		Percent   int        `json:"percent"`
		MaxUses   *int       `json:"max_uses"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	v := web.Invalid{}
	if !promoPattern.MatchString(in.Code) {
		v.Add("code", "Код: 3–20 латинських літер і цифр")
	}
	if in.Percent < 1 || in.Percent > 100 {
		v.Add("percent", "Знижка: від 1 до 100%")
	}
	if in.MaxUses != nil && (*in.MaxUses < 1 || *in.MaxUses > 1_000_000) {
		v.Add("max_uses", "Кількість використань: від 1")
	}
	if err := v.Err(); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var p Promo
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var err error
		p, err = db.One[Promo](r.Context(), tx, `insert into promo_codes (id, organizer_id, code, percent, max_uses, expires_at)
			values ($1, $2, $3, $4, $5, $6) returning `+promoColumns, web.NewID(), org.ID, in.Code, in.Percent, in.MaxUses, in.ExpiresAt)
		if _, dup := db.IsUnique(err); dup {
			return web.Invalid{"code": "Такий код уже є"}.Err()
		}
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "promo.created", p.Code, map[string]string{"percent": fmt.Sprint(p.Percent)})
	})
	if err != nil {
		return err
	}
	return web.OK(w, p)
}

func (s *Service) handlePromoDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		// A code that orders point to is closed instead of deleted.
		tag, err := tx.Exec(r.Context(), `update promo_codes set expires_at = now() where id = $1
			and exists(select 1 from orders where promo_code_id = $1)`, id)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		_, err = tx.Exec(r.Context(), `delete from promo_codes where id = $1`, id)
		return err
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}
