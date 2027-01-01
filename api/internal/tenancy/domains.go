package tenancy

import (
	"context"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"kasa/api/internal/audit"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
)

// An organizer may sell on its own domain, for example kvytky.teatr.ua.
// To prove the domain is theirs they add two DNS records:
//
//	_kasa.kvytky.teatr.ua  TXT    kasa-verify=<token>    proof of ownership
//	kvytky.teatr.ua        CNAME  <our root domain>      sends visitors to us
//
// Only after we see the TXT record does the host name start to work, and
// only then does the proxy ask a certificate for it (see handleTLSAsk).
// Without the proof anybody could point our server at a name they do not
// own, or make us request certificates without end.

// Resolver looks a TXT record up. It is an interface so tests need no DNS.
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// DNS is the real resolver.
type DNS struct{}

func (DNS) LookupTXT(ctx context.Context, name string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return net.DefaultResolver.LookupTXT(ctx, name)
}

// DevDNS is for development: names under .localhost have no DNS at all, so
// they count as proven. Everything else is checked for real.
type DevDNS struct {
	Token func(ctx context.Context, hostname string) string
}

func (d DevDNS) LookupTXT(ctx context.Context, name string) ([]string, error) {
	host := strings.TrimPrefix(name, "_kasa.")
	if strings.HasSuffix(host, ".localhost") {
		return []string{"kasa-verify=" + d.Token(ctx, host)}, nil
	}
	return DNS{}.LookupTXT(ctx, name)
}

type Domain struct {
	ID         string     `db:"id" json:"id"`
	Hostname   string     `db:"hostname" json:"hostname"`
	Token      string     `db:"token" json:"-"`
	Status     string     `db:"status" json:"status"`
	LastError  string     `db:"last_error" json:"last_error"`
	CheckedAt  *time.Time `db:"checked_at" json:"checked_at"`
	VerifiedAt *time.Time `db:"verified_at" json:"verified_at"`
	CreatedAt  time.Time  `db:"created_at" json:"created_at"`
	// What to put into DNS; filled for the cabinet.
	Records []DNSRecord `db:"-" json:"records"`
}

type DNSRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

const domainColumns = `id, hostname, token, status, last_error, checked_at, verified_at, created_at`

var hostnamePattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (s *Service) withRecords(d Domain) Domain {
	d.Records = []DNSRecord{
		{Type: "TXT", Name: "_kasa." + d.Hostname, Value: "kasa-verify=" + d.Token},
		{Type: "CNAME", Name: d.Hostname, Value: hostOnly(s.cfg.RootDomain)},
	}
	return d
}

func (s *Service) handleDomains(w http.ResponseWriter, r *http.Request) error {
	org := AccessOf(r.Context()).Organizer
	var list []Domain
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) (e error) {
		list, e = db.All[Domain](r.Context(), tx, `select `+domainColumns+` from domains order by created_at`)
		return e
	})
	for i := range list {
		list[i] = s.withRecords(list[i])
	}
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

func (s *Service) handleDomainAdd(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Hostname string `json:"hostname"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	host := hostOnly(in.Hostname)
	root := hostOnly(s.cfg.RootDomain)
	v := web.Invalid{}
	switch {
	case len(host) > 253 || !hostnamePattern.MatchString(host):
		v.Add("hostname", "Вкажіть домен, наприклад kvytky.teatr.ua")
	case host == root || strings.HasSuffix(host, "."+root):
		v.Add("hostname", "Це адреса самої платформи")
	}
	if err := v.Err(); err != nil {
		return err
	}
	org := AccessOf(r.Context()).Organizer
	var d Domain
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var n int
		if err := tx.QueryRow(r.Context(), `select count(*) from domains`).Scan(&n); err != nil {
			return err
		}
		if n >= 5 {
			return web.Conflict("too_many_domains", "Не більше п’яти доменів")
		}
		var err error
		d, err = db.One[Domain](r.Context(), tx, `insert into domains (id, organizer_id, hostname, token)
			values ($1, $2, $3, $4) returning `+domainColumns, web.NewID(), org.ID, host, strings.ToLower(sign.Code(24)))
		if _, dup := db.IsUnique(err); dup {
			return &web.Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми",
				Fields: map[string]string{"hostname": "Цей домен уже додано"}}
		}
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "domain.added", host, nil)
	})
	if err != nil {
		return err
	}
	return web.OK(w, s.withRecords(d))
}

// Verify looks the TXT record up now. DNS is asked outside a transaction:
// a slow answer must not hold a database connection.
func (s *Service) handleDomainVerify(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := AccessOf(r.Context()).Organizer
	var d Domain
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) (e error) {
		d, e = db.One[Domain](r.Context(), tx, `select `+domainColumns+` from domains where id = $1`, id)
		return e
	})
	if db.NotFound(err) {
		return web.ErrNotFound
	}
	if err != nil {
		return err
	}
	problem := s.checkDNS(r.Context(), d)
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var e error
		if problem == "" {
			d, e = db.One[Domain](r.Context(), tx, `update domains set status = 'verified', last_error = '',
				checked_at = now(), verified_at = coalesce(verified_at, now()) where id = $1 returning `+domainColumns, id)
			if e == nil {
				e = audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "domain.verified", d.Hostname, nil)
			}
		} else {
			// A record that disappeared takes the domain offline again.
			d, e = db.One[Domain](r.Context(), tx, `update domains set status = 'pending', last_error = $2,
				checked_at = now() where id = $1 returning `+domainColumns, id, problem)
		}
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, s.withRecords(d))
}

func (s *Service) checkDNS(ctx context.Context, d Domain) (problem string) {
	records, err := s.resolver.LookupTXT(ctx, "_kasa."+d.Hostname)
	if err != nil {
		return "Запис TXT _kasa." + d.Hostname + " не знайдено. DNS оновлюється до кількох годин"
	}
	for _, record := range records {
		if strings.TrimSpace(record) == "kasa-verify="+d.Token {
			return ""
		}
	}
	return "Запис TXT знайдено, але значення інше"
}

func (s *Service) handleDomainDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := AccessOf(r.Context()).Organizer
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var host string
		err := tx.QueryRow(r.Context(), `delete from domains where id = $1 returning hostname`, id).Scan(&host)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "domain.removed", host, nil)
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

// devToken lets DevDNS "find" the right record for a .localhost name.
func (s *Service) devToken(ctx context.Context, hostname string) (token string) {
	s.db.System(ctx, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `select token from domains where hostname = $1`, hostname).Scan(&token)
	})
	return token
}

// NewDevResolver builds the development resolver for a service. It needs
// the database, so it is wired after the service exists.
func (s *Service) UseDevResolver() { s.resolver = DevDNS{Token: s.devToken} }

// handleTLSAsk answers the proxy's question "may I get a certificate for
// this name?". Caddy calls it before asking Let's Encrypt (on-demand TLS).
// Yes only for an existing organizer's subdomain or a verified domain.
func (s *Service) handleTLSAsk(w http.ResponseWriter, r *http.Request) error {
	if _, err := s.Resolve(r.Context(), r.URL.Query().Get("domain")); err != nil {
		return web.ErrNotFound
	}
	return web.NoContent(w)
}

func (s *Service) handleSite(w http.ResponseWriter, r *http.Request) error {
	site, err := s.Resolve(r.Context(), r.URL.Query().Get("host"))
	if err != nil {
		return err
	}
	return web.OK(w, site)
}
