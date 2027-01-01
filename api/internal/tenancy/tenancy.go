// Package tenancy knows the organizers (the tenants of the platform), who
// works for them and in which role, and which host names lead to them.
package tenancy

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"kasa/api/internal/audit"
	"kasa/api/internal/identity"
	"kasa/api/internal/platform/config"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/mail"
	"kasa/api/internal/platform/web"
)

// Roles inside an organizer, from the most to the least powerful.
const (
	Owner   = "owner"   // everything, including people, domains and payouts
	Manager = "manager" // events, orders, refunds, promo codes
	Checker = "checker" // only scans tickets at the door
)

// Staff lists the roles that may manage sales.
var Staff = []string{Owner, Manager}

// Anyone lists every role.
var Anyone = []string{Owner, Manager, Checker}

type Organizer struct {
	ID           string    `db:"id" json:"id"`
	Slug         string    `db:"slug" json:"slug"`
	Name         string    `db:"name" json:"name"`
	Description  string    `db:"description" json:"description"`
	ContactEmail string    `db:"contact_email" json:"contact_email"`
	Accent       string    `db:"accent" json:"accent"`
	Status       string    `db:"status" json:"status"`
	FeeBps       int       `db:"fee_bps" json:"fee_bps"`
	IBAN         string    `db:"iban" json:"iban"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
}

const organizerColumns = `id, slug, name, description, contact_email, accent, status, fee_bps, iban, created_at`

// Public is what a visitor of the shop window may know about an organizer.
type Public struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Accent      string `json:"accent"`
	URL         string `json:"url"`
}

type Service struct {
	db       *db.DB
	cfg      config.Config
	auth     *identity.Service
	mail     *mail.Mailer
	resolver Resolver
	signups  *web.Limiter
}

func New(d *db.DB, cfg config.Config, auth *identity.Service, mailer *mail.Mailer, resolver Resolver) *Service {
	return &Service{db: d, cfg: cfg, auth: auth, mail: mailer, resolver: resolver,
		signups: web.NewLimiter(5, 10*time.Minute)}
}

func (s *Service) public(o Organizer) Public {
	return Public{ID: o.ID, Slug: o.Slug, Name: o.Name, Description: o.Description, Accent: o.Accent,
		URL: s.cfg.OrganizerURL(o.Slug)}
}

func ByID(ctx context.Context, tx db.Tx, id string) (Organizer, error) {
	return db.One[Organizer](ctx, tx, `select `+organizerColumns+` from organizers where id = $1`, id)
}

func BySlug(ctx context.Context, tx db.Tx, slug string) (Organizer, error) {
	return db.One[Organizer](ctx, tx, `select `+organizerColumns+` from organizers where slug = $1`, slug)
}

// ── Validation ────────────────────────────────────────────────────────────

var (
	slugPattern   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{1,30}[a-z0-9])$`)
	accentPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	ibanPattern   = regexp.MustCompile(`^UA[0-9]{27}$`)
	// Names that must never become somebody's subdomain.
	reserved = []string{"www", "app", "api", "admin", "bank", "mail", "kasa", "static", "assets",
		"support", "help", "status", "login", "platform", "docs", "cdn", "ftp", "smtp", "test"}
)

func checkSlug(v web.Invalid, slug string) {
	if !slugPattern.MatchString(slug) {
		v.Add("slug", "Адреса: 3–32 символи, латинські літери, цифри й дефіс")
	} else if slices.Contains(reserved, slug) {
		v.Add("slug", "Ця адреса зайнята")
	}
}

func checkName(v web.Invalid, field, name string, maxLen int) {
	if n := utf8.RuneCountInString(strings.TrimSpace(name)); n < 2 || n > maxLen {
		v.Add(field, "Від 2 до "+strconv.Itoa(maxLen)+" символів")
	}
}

// ValidIBAN checks the shape and the mod-97 check digits of a Ukrainian IBAN.
func ValidIBAN(iban string) bool {
	if !ibanPattern.MatchString(iban) {
		return false
	}
	// Move "UAkk" to the end, turn letters into numbers (U=30, A=10), take mod 97.
	moved := iban[4:] + "3010" + iban[2:4]
	rem := 0
	for _, c := range moved {
		rem = (rem*10 + int(c-'0')) % 97
	}
	return rem == 1
}

// ── Access ────────────────────────────────────────────────────────────────

// Access is the right of the current request to act for one organizer.
type Access struct {
	Organizer Organizer
	Role      string
}

type accessKey struct{}

// AccessOf returns what Member put into the request.
func AccessOf(ctx context.Context) Access {
	a, _ := ctx.Value(accessKey{}).(Access)
	return a
}

// Member guards the routes of a cabinet, /api/admin/{org}/…: the user must
// belong to that organizer with one of the roles. An outsider gets 404, not
// 403, so the existence of an organizer's id is not revealed.
// The platform's administrator may enter any cabinet as an owner.
func (s *Service) Member(roles ...string) web.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := identity.Current(r.Context())
			if !ok {
				web.WriteError(w, r, web.ErrAuth)
				return
			}
			orgID, err := web.ID(r, "org")
			if err != nil {
				web.WriteError(w, r, err)
				return
			}
			var access Access
			err = s.db.System(r.Context(), func(tx db.Tx) error {
				var e error
				if access.Organizer, e = ByID(r.Context(), tx, orgID); e != nil {
					return e
				}
				e = tx.QueryRow(r.Context(), `select role from memberships where organizer_id = $1 and user_id = $2`,
					orgID, user.ID).Scan(&access.Role)
				if db.NotFound(e) && user.PlatformRole != nil && *user.PlatformRole == "admin" {
					access.Role, e = Owner, nil
				}
				return e
			})
			switch {
			case db.NotFound(err):
				web.WriteError(w, r, web.ErrNotFound)
			case err != nil:
				web.WriteError(w, r, err)
			case !slices.Contains(roles, access.Role):
				web.WriteError(w, r, web.ErrForbidden)
			default:
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), accessKey{}, access)))
			}
		})
	}
}

// ── Hosts ─────────────────────────────────────────────────────────────────

// Site is what lives at a host name.
type Site struct {
	Kind      string  `json:"kind"` // "root" or "organizer"
	Organizer *Public `json:"organizer,omitempty"`
}

// Resolve tells what to show at a host: the platform itself, an
// organizer's shop window, or nothing. Only active organizers have a site.
func (s *Service) Resolve(ctx context.Context, host string) (Site, error) {
	host = hostOnly(host)
	root := hostOnly(s.cfg.RootDomain)
	if host == root || host == "www."+root {
		return Site{Kind: "root"}, nil
	}
	var org Organizer
	err := s.db.System(ctx, func(tx db.Tx) error {
		var e error
		if slug, ok := strings.CutSuffix(host, "."+root); ok {
			org, e = BySlug(ctx, tx, slug)
		} else {
			org, e = db.One[Organizer](ctx, tx, `select o.id, o.slug, o.name, o.description, o.contact_email,
				o.accent, o.status, o.fee_bps, o.iban, o.created_at
				from domains d join organizers o on o.id = d.organizer_id
				where d.hostname = $1 and d.status = 'verified'`, host)
		}
		return e
	})
	if db.NotFound(err) || (err == nil && org.Status != "active") {
		return Site{}, web.ErrNotFound
	}
	if err != nil {
		return Site{}, err
	}
	pub := s.public(org)
	return Site{Kind: "organizer", Organizer: &pub}, nil
}

// hostOnly lowers a host name and drops the port and a trailing dot.
func hostOnly(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndex(host, ":"); i > 0 && !strings.Contains(host[i:], "]") {
		host = host[:i]
	}
	return strings.TrimSuffix(host, ".")
}

// ── Registration and "who am I" ───────────────────────────────────────────

type Membership struct {
	Organizer
	Role string `db:"role" json:"role"`
	URL  string `db:"-" json:"url"`
}

func (s *Service) memberships(ctx context.Context, tx db.Tx, userID string) ([]Membership, error) {
	list, err := db.All[Membership](ctx, tx, `select o.id, o.slug, o.name, o.description, o.contact_email,
		o.accent, o.status, o.fee_bps, o.iban, o.created_at, m.role
		from memberships m join organizers o on o.id = m.organizer_id
		where m.user_id = $1 order by o.created_at`, userID)
	for i := range list {
		list[i].URL = s.cfg.OrganizerURL(list[i].Slug)
	}
	return list, err
}

func (s *Service) handleMe(w http.ResponseWriter, r *http.Request) error {
	user, _ := identity.Current(r.Context())
	var list []Membership
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = s.memberships(r.Context(), tx, user.ID)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"user": user, "organizers": list})
}

// Register creates an account and its organizer in one transaction. The
// organizer starts as "pending": it can prepare events, and sells only
// after the platform approves it.
func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name      string `json:"name"`
		Email     string `json:"email"`
		Password  string `json:"password"`
		Organizer string `json:"organizer"`
		Slug      string `json:"slug"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if ok, wait := s.signups.Allow(s.auth.IP(r)); !ok {
		return web.ErrTooMany(wait)
	}
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	v := web.Invalid{}
	identity.CheckNew(v, in.Email, in.Name, in.Password)
	checkName(v, "organizer", in.Organizer, 80)
	checkSlug(v, in.Slug)
	if err := v.Err(); err != nil {
		return err
	}
	var user identity.User
	var org Organizer
	err := s.db.System(r.Context(), func(tx db.Tx) error {
		var err error
		if user, err = identity.Create(r.Context(), tx, in.Email, in.Name, in.Password, nil); err != nil {
			return err
		}
		if org, err = Create(r.Context(), tx, in.Slug, in.Organizer, user.Email, s.cfg.DefaultFeeBps, "pending"); err != nil {
			return err
		}
		if err = AddMember(r.Context(), tx, org.ID, user.ID, Owner); err != nil {
			return err
		}
		actor := audit.Actor{UserID: user.ID, Email: user.Email, IP: s.auth.IP(r)}
		if err = audit.Write(r.Context(), tx, actor, org.ID, "organizer.registered", org.Slug, nil); err != nil {
			return err
		}
		return s.auth.OpenSession(r.Context(), tx, w, r, user.ID)
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"user": user, "organizer": org})
}

// Create adds an organizer. The caller has validated the fields.
func Create(ctx context.Context, tx db.Tx, slug, name, email string, feeBps int, status string) (Organizer, error) {
	o, err := db.One[Organizer](ctx, tx, `insert into organizers (id, slug, name, contact_email, fee_bps, status)
		values ($1, $2, $3, $4, $5, $6) returning `+organizerColumns,
		web.NewID(), slug, strings.TrimSpace(name), email, feeBps, status)
	if _, dup := db.IsUnique(err); dup {
		return o, &web.Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми",
			Fields: map[string]string{"slug": "Ця адреса зайнята"}}
	}
	return o, err
}

func AddMember(ctx context.Context, tx db.Tx, organizerID, userID, role string) error {
	_, err := tx.Exec(ctx, `insert into memberships (organizer_id, user_id, role) values ($1, $2, $3)
		on conflict (organizer_id, user_id) do update set role = excluded.role`, organizerID, userID, role)
	return err
}
