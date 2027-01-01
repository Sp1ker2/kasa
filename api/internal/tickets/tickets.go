// Package tickets issues tickets for paid orders and lets them in at the door.
package tickets

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	qrcode "github.com/skip2/go-qrcode"

	"kasa/api/internal/audit"
	"kasa/api/internal/identity"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
)

type Ticket struct {
	ID       string     `db:"id" json:"id"`
	OrderID  string     `db:"order_id" json:"order_id"`
	EventID  string     `db:"event_id" json:"event_id"`
	Code     string     `db:"code" json:"code"`
	TypeName string     `db:"type_name" json:"type_name"`
	Seat     string     `db:"seat" json:"seat"` // "Ряд 3, місце 7", or empty
	Status   string     `db:"status" json:"status"`
	UsedAt   *time.Time `db:"used_at" json:"used_at"`
	URL      string     `db:"-" json:"url,omitempty"`
}

const columns = `id, order_id, event_id, code, type_name, seat, status, used_at`

type Service struct {
	db      *db.DB
	auth    *identity.Service
	tenants *tenancy.Service
	signer  sign.Signer
	rootURL string
}

func New(d *db.DB, auth *identity.Service, tenants *tenancy.Service, signer sign.Signer, rootURL string) *Service {
	return &Service{db: d, auth: auth, tenants: tenants, signer: signer, rootURL: rootURL}
}

// URL is the page of one ticket. The signature makes it impossible to open
// a ticket by guessing its code.
func (s *Service) URL(code string) string {
	return s.rootURL + "/t/" + code + "?key=" + s.signer.Sign("ticket", code)
}

// Line is one kind of ticket in an order.
type Line struct {
	TypeID   string
	Name     string
	Quantity int
	Seats    []string // one per ticket for a type with numbered seats, else empty
}

// Issue creates one ticket per seat of a paid order.
func (s *Service) Issue(ctx context.Context, tx db.Tx, organizerID, orderID, eventID string, lines []Line) ([]Ticket, error) {
	var out []Ticket
	for _, line := range lines {
		for i := range line.Quantity {
			seat := ""
			if i < len(line.Seats) {
				seat = line.Seats[i]
			}
			t, err := db.One[Ticket](ctx, tx, `insert into tickets (id, organizer_id, order_id, event_id, ticket_type_id, code, type_name, seat)
				values ($1, $2, $3, $4, $5, $6, $7, $8) returning `+columns,
				web.NewID(), organizerID, orderID, eventID, line.TypeID, sign.Code(10), line.Name, seat)
			if err != nil {
				return nil, err
			}
			t.URL = s.URL(t.Code)
			out = append(out, t)
		}
	}
	return out, nil
}

// Void cancels every ticket of a refunded order.
func Void(ctx context.Context, tx db.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `update tickets set status = 'void' where order_id = $1`, orderID)
	return err
}

func (s *Service) ForOrder(ctx context.Context, tx db.Tx, orderID string) ([]Ticket, error) {
	list, err := db.All[Ticket](ctx, tx, `select `+columns+` from tickets where order_id = $1 order by type_name, seat, id`, orderID)
	for i := range list {
		list[i].URL = s.URL(list[i].Code)
	}
	return list, err
}

// ── HTTP ──────────────────────────────────────────────────────────────────

func (s *Service) Routes(mux *http.ServeMux) {
	door := s.tenants.Member(tenancy.Anyone...)
	mux.Handle("GET /api/tickets/{code}", web.Handler(s.handleShow))
	mux.Handle("GET /api/tickets/{code}/qr.png", web.Handler(s.handleQR))
	mux.Handle("POST /api/admin/{org}/checkin", door(web.Handler(s.handleCheckIn)))
	mux.Handle("POST /api/admin/{org}/checkin/undo", s.tenants.Member(tenancy.Staff...)(web.Handler(s.handleUndo)))
	mux.Handle("GET /api/admin/{org}/events/{id}/door", door(web.Handler(s.handleDoor)))
}

type view struct {
	Ticket
	Holder    string    `db:"holder" json:"holder"`
	Order     string    `db:"number" json:"order"`
	Event     string    `db:"title" json:"event"`
	Venue     string    `db:"venue" json:"venue"`
	City      string    `db:"city" json:"city"`
	StartsAt  time.Time `db:"starts_at" json:"starts_at"`
	Organizer string    `db:"organizer" json:"organizer"`
}

const viewQuery = `select t.id, t.order_id, t.event_id, t.code, t.type_name, t.seat, t.status, t.used_at,
	o.buyer_name as holder, o.number, e.title, e.venue, e.city, e.starts_at, g.name as organizer
	from tickets t join orders o on o.id = t.order_id join events e on e.id = t.event_id
	join organizers g on g.id = t.organizer_id`

func (s *Service) checkKey(r *http.Request) (code string, err error) {
	code = strings.ToUpper(r.PathValue("code"))
	if !s.signer.Valid("ticket", code, r.URL.Query().Get("key")) {
		return "", web.ErrNotFound
	}
	return code, nil
}

func (s *Service) handleShow(w http.ResponseWriter, r *http.Request) error {
	code, err := s.checkKey(r)
	if err != nil {
		return err
	}
	var v view
	err = s.db.System(r.Context(), func(tx db.Tx) (e error) {
		v, e = db.One[view](r.Context(), tx, viewQuery+` where t.code = $1`, code)
		return e
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	return web.OK(w, v)
}

// The QR code holds the address of the ticket's page: any phone camera
// opens the ticket, and the scanner at the door reads the code from it.
func (s *Service) handleQR(w http.ResponseWriter, r *http.Request) error {
	code, err := s.checkKey(r)
	if err != nil {
		return err
	}
	png, err := qrcode.Encode(s.URL(code), qrcode.Medium, 480)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(png)
	return nil
}

// ── The door ──────────────────────────────────────────────────────────────

// parseScan accepts what a scanner or a person gives: the whole address
// from the QR code, or just the code typed by hand.
func (s *Service) parseScan(raw string) (code string, ok bool) {
	raw = strings.TrimSpace(raw)
	if i := strings.Index(raw, "/t/"); i >= 0 {
		rest := raw[i+3:]
		code, key, _ := strings.Cut(rest, "?key=")
		code = strings.ToUpper(code)
		return code, s.signer.Valid("ticket", code, key)
	}
	code = strings.ToUpper(strings.ReplaceAll(raw, " ", ""))
	return code, len(code) == 10
}

// CheckIn answers in words for the person at the door: the result is
// always 200 with "result", because "already used" is an answer, not an error.
func (s *Service) handleCheckIn(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Scan    string `json:"scan"`
		EventID string `json:"event_id"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	user, _ := identity.Current(r.Context())
	if in.EventID != "" {
		if _, err := uuid.Parse(in.EventID); err != nil {
			return web.BadRequest("Некоректна подія")
		}
	}
	code, ok := s.parseScan(in.Scan)
	if !ok {
		return web.OK(w, map[string]any{"result": "unknown", "message": "Це не квиток Каси"})
	}
	var v view
	result, message := "ok", "Проходьте!"
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		// One UPDATE both checks and marks: of two scanners reading the
		// same ticket at the same second, exactly one gets "ok".
		tag, err := tx.Exec(r.Context(), `update tickets set status = 'used', used_at = now(), used_by = $3
			where code = $1 and status = 'valid' and ($2 = '' or event_id = nullif($2, '')::uuid)`, code, in.EventID, user.ID)
		if err != nil {
			return err
		}
		// Row level security hides other organizers' tickets, so a ticket
		// of somebody else's event is simply "unknown" here.
		v, err = db.One[view](r.Context(), tx, viewQuery+` where t.code = $1`, code)
		if db.NotFound(err) {
			result, message = "unknown", "Такого квитка немає"
			return nil
		}
		if err != nil {
			return err
		}
		switch {
		case tag.RowsAffected() == 1:
		case in.EventID != "" && v.EventID != in.EventID:
			result, message = "wrong_event", "Квиток на іншу подію: "+v.Event
		case v.Status == "void":
			result, message = "void", "Квиток скасовано, гроші повернуто"
		default:
			result, message = "used", "Квиток уже використано"
		}
		return nil
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"result": result, "message": message, "ticket": v})
}

// Undo is for a mistake at the door: the wrong ticket was scanned.
func (s *Service) handleUndo(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code string `json:"code"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		tag, err := tx.Exec(r.Context(), `update tickets set status = 'valid', used_at = null, used_by = null
			where code = $1 and status = 'used'`, strings.ToUpper(in.Code))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return web.ErrNotFound
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "checkin.undone", strings.ToUpper(in.Code), nil)
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

type doorRow struct {
	Code     string     `db:"code" json:"code"`
	TypeName string     `db:"type_name" json:"type_name"`
	Seat     string     `db:"seat" json:"seat"`
	Status   string     `db:"status" json:"status"`
	UsedAt   *time.Time `db:"used_at" json:"used_at"`
	Holder   string     `db:"holder" json:"holder"`
	Order    string     `db:"number" json:"order"`
}

// Door is the guest list of an event: who has come and who has not.
func (s *Service) handleDoor(w http.ResponseWriter, r *http.Request) error {
	eventID, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	var list []doorRow
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) (e error) {
		list, e = db.All[doorRow](r.Context(), tx, `select t.code, t.type_name, t.seat, t.status, t.used_at,
			o.buyer_name as holder, o.number
			from tickets t join orders o on o.id = t.order_id
			where t.event_id = $1 and t.status <> 'void' order by o.buyer_name, t.code`, eventID)
		return e
	})
	if err != nil {
		return err
	}
	used := 0
	for _, t := range list {
		if t.Status == "used" {
			used++
		}
	}
	return web.OK(w, map[string]any{"tickets": list, "total": len(list), "used": used})
}
