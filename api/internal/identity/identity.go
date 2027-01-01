// Package identity knows who is asking: accounts, passwords, sessions.
// It does not know what an organizer is; see tenancy for roles.
package identity

import (
	"context"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"kasa/api/internal/audit"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
)

const sessionLife = 30 * 24 * time.Hour

type User struct {
	ID           string    `db:"id" json:"id"`
	Email        string    `db:"email" json:"email"`
	Name         string    `db:"name" json:"name"`
	PlatformRole *string   `db:"platform_role" json:"platform_role"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
}

const userColumns = `id, email, name, platform_role, created_at`

type Service struct {
	db         *db.DB
	origin     string // the only site whose pages may act with our cookie
	secure     bool
	proxies    int
	byIP       *web.Limiter
	byEmail    *web.Limiter
	cookieName string
}

func New(d *db.DB, rootURL string, secure bool, trustedProxies int) *Service {
	name := "kasa_session"
	if secure {
		name = "__Host-kasa_session" // the browser refuses it without Secure and Path=/
	}
	return &Service{
		db: d, origin: rootURL, secure: secure, proxies: trustedProxies, cookieName: name,
		byIP:    web.NewLimiter(50, 30*time.Second),
		byEmail: web.NewLimiter(5, time.Minute),
	}
}

// ── Accounts ──────────────────────────────────────────────────────────────

// NormalizeEmail returns the address in lower case, or "" if it is not one.
func NormalizeEmail(raw string) string {
	raw = strings.TrimSpace(raw)
	addr, err := mail.ParseAddress(raw)
	if err != nil || addr.Address != raw || len(raw) > 254 || !strings.Contains(raw[strings.LastIndex(raw, "@")+1:], ".") {
		return ""
	}
	return strings.ToLower(raw)
}

// CheckNew validates the fields of a new account into v.
func CheckNew(v web.Invalid, email, name, password string) {
	if NormalizeEmail(email) == "" {
		v.Add("email", "Вкажіть справжню електронну адресу")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(name)); n < 2 || n > 80 {
		v.Add("name", "Ім’я: від 2 до 80 символів")
	}
	checkPasswordRules(v, "password", password)
}

func checkPasswordRules(v web.Invalid, field, password string) {
	if n := utf8.RuneCountInString(password); n < 10 {
		v.Add(field, "Пароль: щонайменше 10 символів")
	} else if len(password) > 200 {
		v.Add(field, "Пароль задовгий")
	}
}

// Create adds an account. The caller has validated the fields.
func Create(ctx context.Context, tx db.Tx, email, name, password string, platformRole *string) (User, error) {
	u, err := db.One[User](ctx, tx, `insert into users (id, email, name, password_hash, platform_role)
		values ($1, $2, $3, $4, $5) returning `+userColumns,
		web.NewID(), NormalizeEmail(email), strings.TrimSpace(name), hashPassword(password), platformRole)
	if _, dup := db.IsUnique(err); dup {
		return u, &web.Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми",
			Fields: map[string]string{"email": "Ця адреса вже зареєстрована"}}
	}
	return u, err
}

func ByEmail(ctx context.Context, tx db.Tx, email string) (User, error) {
	return db.One[User](ctx, tx, `select `+userColumns+` from users where lower(email) = lower($1)`, email)
}

// ── Sessions ──────────────────────────────────────────────────────────────

// Login checks the password and opens a session. Wrong e-mail and wrong
// password give the same answer in the same time.
func (s *Service) Login(ctx context.Context, email, password, ip, userAgent string) (token string, user User, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if ok, wait := s.byIP.Allow(ip); !ok {
		return "", user, web.ErrTooMany(wait)
	}
	if ok, wait := s.byEmail.Allow(email); !ok {
		return "", user, web.ErrTooMany(wait)
	}
	wrong := web.E(401, "bad_login", "Неправильна адреса або пароль")
	err = s.db.System(ctx, func(tx db.Tx) error {
		var hash string
		var disabled *time.Time
		err := tx.QueryRow(ctx, `select password_hash, disabled_at from users where lower(email) = $1`, email).Scan(&hash, &disabled)
		if db.NotFound(err) {
			checkPassword(dummyHash, password)
			return wrong
		}
		if err != nil {
			return err
		}
		if !checkPassword(hash, password) || disabled != nil {
			audit.Write(ctx, tx, audit.Actor{Email: email, IP: ip}, "", "login.failed", "", nil)
			return nil // commit the record, answer below
		}
		if user, err = ByEmail(ctx, tx, email); err != nil {
			return err
		}
		token, err = openSession(ctx, tx, user.ID, ip, userAgent)
		if err != nil {
			return err
		}
		return audit.Write(ctx, tx, audit.Actor{UserID: user.ID, Email: user.Email, IP: ip}, "", "login", "", nil)
	})
	if err == nil && token == "" {
		err = wrong
	}
	return token, user, err
}

func openSession(ctx context.Context, tx db.Tx, userID, ip, userAgent string) (string, error) {
	token, hash := sign.Token()
	if len(userAgent) > 300 {
		userAgent = userAgent[:300]
	}
	_, err := tx.Exec(ctx, `insert into sessions (id, token_hash, user_id, ip, user_agent, expires_at)
		values ($1, $2, $3, $4, $5, $6)`, web.NewID(), hash, userID, ip, userAgent, time.Now().Add(sessionLife))
	return token, err
}

// OpenSession logs a just-created user in; registration uses it.
func (s *Service) OpenSession(ctx context.Context, tx db.Tx, w http.ResponseWriter, r *http.Request, userID string) error {
	token, err := openSession(ctx, tx, userID, s.IP(r), r.UserAgent())
	if err == nil {
		s.setCookie(w, token, sessionLife)
	}
	return err
}

func (s *Service) setCookie(w http.ResponseWriter, token string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName, Value: token, Path: "/", MaxAge: int(life.Seconds()),
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
}

// IP is the visitor's address as far as our own proxies can vouch for it.
func (s *Service) IP(r *http.Request) string { return web.ClientIP(r, s.proxies) }

// ── Middleware ────────────────────────────────────────────────────────────

type ctxKey struct{}

// Current returns the signed-in user of a request, if there is one.
func Current(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// ActorOf describes the signed-in user for the audit log.
func (s *Service) ActorOf(r *http.Request) audit.Actor {
	u, _ := Current(r.Context())
	return audit.Actor{UserID: u.ID, Email: u.Email, IP: s.IP(r)}
}

// Sessions reads the cookie on every request. A request without a valid
// session simply goes on as a guest; Required stops those.
//
// It also defends against cross-site request forgery: a request that
// changes something and carries our cookie must come from our own pages.
// Browsers always send Origin with such requests, and a foreign page
// cannot fake it.
func (s *Service) Sessions(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(s.cookieName)
		if err != nil || cookie.Value == "" {
			next.ServeHTTP(w, r)
			return
		}
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if origin := r.Header.Get("Origin"); !safe && origin != "" && origin != s.origin {
			web.WriteError(w, r, web.E(403, "bad_origin", "Запит з чужого сайту відхилено"))
			return
		}
		var user User
		err = s.db.System(r.Context(), func(tx db.Tx) error {
			var e error
			user, e = db.One[User](r.Context(), tx, `select u.id, u.email, u.name, u.platform_role, u.created_at
				from sessions s join users u on u.id = s.user_id
				where s.token_hash = $1 and s.expires_at > now() and u.disabled_at is null`, sign.Hash(cookie.Value))
			return e
		})
		if db.NotFound(err) {
			s.setCookie(w, "", -time.Second)
			next.ServeHTTP(w, r)
			return
		}
		if err != nil {
			web.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	})
}

// Required lets only signed-in users through.
func Required(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := Current(r.Context()); !ok {
			web.WriteError(w, r, web.ErrAuth)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Platform lets through only the platform's own staff with one of the roles.
func Platform(roles ...string) web.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := Current(r.Context())
			if !ok {
				web.WriteError(w, r, web.ErrAuth)
				return
			}
			for _, role := range roles {
				if u.PlatformRole != nil && *u.PlatformRole == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			web.WriteError(w, r, web.ErrForbidden)
		})
	}
}

// ── HTTP ──────────────────────────────────────────────────────────────────

func (s *Service) Routes(mux *http.ServeMux) {
	mux.Handle("POST /api/auth/login", web.Handler(s.handleLogin))
	mux.Handle("POST /api/auth/logout", web.Handler(s.handleLogout))
	mux.Handle("POST /api/auth/password", Required(web.Handler(s.handlePassword)))
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	token, user, err := s.Login(r.Context(), in.Email, in.Password, s.IP(r), r.UserAgent())
	if err != nil {
		return err
	}
	s.setCookie(w, token, sessionLife)
	return web.OK(w, user)
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if cookie, err := r.Cookie(s.cookieName); err == nil {
		err := s.db.System(r.Context(), func(tx db.Tx) error {
			_, err := tx.Exec(r.Context(), `delete from sessions where token_hash = $1`, sign.Hash(cookie.Value))
			return err
		})
		if err != nil {
			return err
		}
	}
	s.setCookie(w, "", -time.Second)
	return web.NoContent(w)
}

// A new password closes every other session of the account.
func (s *Service) handlePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	v := web.Invalid{}
	checkPasswordRules(v, "new", in.New)
	if err := v.Err(); err != nil {
		return err
	}
	user, _ := Current(r.Context())
	cookie, _ := r.Cookie(s.cookieName)
	err := s.db.System(r.Context(), func(tx db.Tx) error {
		var hash string
		if err := tx.QueryRow(r.Context(), `select password_hash from users where id = $1 for update`, user.ID).Scan(&hash); err != nil {
			return err
		}
		if !checkPassword(hash, in.Current) {
			return &web.Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми",
				Fields: map[string]string{"current": "Поточний пароль неправильний"}}
		}
		if _, err := tx.Exec(r.Context(), `update users set password_hash = $2 where id = $1`, user.ID, hashPassword(in.New)); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `delete from sessions where user_id = $1 and token_hash <> $2`,
			user.ID, sign.Hash(cookie.Value)); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.ActorOf(r), "", "password.changed", "", nil)
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}
