package tenancy

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"kasa/api/internal/audit"
	"kasa/api/internal/identity"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
)

func (s *Service) Routes(mux *http.ServeMux) {
	owner := s.Member(Owner)
	admin := identity.Platform("admin")
	staff := identity.Platform("admin", "support")

	mux.Handle("GET /api/site", web.Handler(s.handleSite))
	mux.Handle("GET /api/tls/ask", web.Handler(s.handleTLSAsk))
	mux.Handle("POST /api/auth/register", web.Handler(s.handleRegister))
	mux.Handle("GET /api/auth/me", identity.Required(web.Handler(s.handleMe)))
	mux.Handle("GET /api/invites/{token}", web.Handler(s.handleInviteShow))
	mux.Handle("POST /api/invites/{token}", web.Handler(s.handleInviteAccept))

	mux.Handle("GET /api/admin/{org}", s.Member(Anyone...)(web.Handler(s.handleCabinet)))
	mux.Handle("PATCH /api/admin/{org}", owner(web.Handler(s.handleSettings)))
	mux.Handle("GET /api/admin/{org}/team", owner(web.Handler(s.handleTeam)))
	mux.Handle("POST /api/admin/{org}/team", owner(web.Handler(s.handleInvite)))
	mux.Handle("DELETE /api/admin/{org}/team/{user}", owner(web.Handler(s.handleTeamRemove)))
	mux.Handle("DELETE /api/admin/{org}/invites/{id}", owner(web.Handler(s.handleInviteCancel)))
	mux.Handle("GET /api/admin/{org}/domains", owner(web.Handler(s.handleDomains)))
	mux.Handle("POST /api/admin/{org}/domains", owner(web.Handler(s.handleDomainAdd)))
	mux.Handle("POST /api/admin/{org}/domains/{id}/verify", owner(web.Handler(s.handleDomainVerify)))
	mux.Handle("DELETE /api/admin/{org}/domains/{id}", owner(web.Handler(s.handleDomainDelete)))
	mux.Handle("GET /api/admin/{org}/audit", owner(web.Handler(s.handleAudit)))

	mux.Handle("GET /api/platform/organizers", staff(web.Handler(s.handlePlatformList)))
	mux.Handle("PATCH /api/platform/organizers/{id}", admin(web.Handler(s.handlePlatformUpdate)))
	mux.Handle("GET /api/platform/audit", staff(web.Handler(s.handlePlatformAudit)))
}

// ── The cabinet ───────────────────────────────────────────────────────────

func (s *Service) handleCabinet(w http.ResponseWriter, r *http.Request) error {
	a := AccessOf(r.Context())
	return web.OK(w, map[string]any{"organizer": a.Organizer, "role": a.Role, "url": s.cfg.OrganizerURL(a.Organizer.Slug)})
}

func (s *Service) handleSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		ContactEmail string `json:"contact_email"`
		Accent       string `json:"accent"`
		IBAN         string `json:"iban"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	in.IBAN = strings.ToUpper(strings.ReplaceAll(in.IBAN, " ", ""))
	in.Accent = strings.ToLower(in.Accent)
	v := web.Invalid{}
	checkName(v, "name", in.Name, 80)
	if len(in.Description) > 2000 {
		v.Add("description", "Не більше 2000 символів")
	}
	if identity.NormalizeEmail(in.ContactEmail) == "" {
		v.Add("contact_email", "Вкажіть справжню електронну адресу")
	}
	if !accentPattern.MatchString(in.Accent) {
		v.Add("accent", "Колір у форматі #rrggbb")
	}
	if in.IBAN != "" && !ValidIBAN(in.IBAN) {
		v.Add("iban", "Перевірте IBAN: UA і 27 цифр")
	}
	if err := v.Err(); err != nil {
		return err
	}
	org := AccessOf(r.Context()).Organizer
	err := s.db.System(r.Context(), func(tx db.Tx) error {
		var err error
		org, err = db.One[Organizer](r.Context(), tx, `update organizers set name = $2, description = $3,
			contact_email = $4, accent = $5, iban = $6 where id = $1 returning `+organizerColumns,
			org.ID, strings.TrimSpace(in.Name), in.Description, identity.NormalizeEmail(in.ContactEmail), in.Accent, in.IBAN)
		if err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "organizer.updated", org.Slug, nil)
	})
	if err != nil {
		return err
	}
	return web.OK(w, org)
}

func (s *Service) handleAudit(w http.ResponseWriter, r *http.Request) error {
	limit, offset := web.Page(r)
	var list []audit.Record
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = audit.List(r.Context(), tx, AccessOf(r.Context()).Organizer.ID, limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

// ── People ────────────────────────────────────────────────────────────────

type member struct {
	UserID string    `db:"user_id" json:"user_id"`
	Email  string    `db:"email" json:"email"`
	Name   string    `db:"name" json:"name"`
	Role   string    `db:"role" json:"role"`
	Since  time.Time `db:"created_at" json:"since"`
}

type invite struct {
	ID        string    `db:"id" json:"id"`
	Email     string    `db:"email" json:"email"`
	Role      string    `db:"role" json:"role"`
	ExpiresAt time.Time `db:"expires_at" json:"expires_at"`
}

func (s *Service) handleTeam(w http.ResponseWriter, r *http.Request) error {
	org := AccessOf(r.Context()).Organizer
	var members []member
	var invites []invite
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var err error
		members, err = db.All[member](r.Context(), tx, `select m.user_id, u.email, u.name, m.role, m.created_at
			from memberships m join users u on u.id = m.user_id where m.organizer_id = $1 order by m.created_at`, org.ID)
		if err != nil {
			return err
		}
		invites, err = db.All[invite](r.Context(), tx, `select id, email, role, expires_at from invites
			where accepted_at is null and expires_at > now() order by created_at`)
		return err
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"members": members, "invites": invites})
}

// An invitation is a one-time link sent by e-mail. Only its hash is stored.
func (s *Service) handleInvite(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	email := identity.NormalizeEmail(in.Email)
	v := web.Invalid{}
	if email == "" {
		v.Add("email", "Вкажіть справжню електронну адресу")
	}
	if in.Role != Manager && in.Role != Checker {
		v.Add("role", "Роль: менеджер або контролер")
	}
	if err := v.Err(); err != nil {
		return err
	}
	a := AccessOf(r.Context())
	user, _ := identity.Current(r.Context())
	token, hash := sign.Token()
	err := s.db.Tenant(r.Context(), a.Organizer.ID, func(tx db.Tx) error {
		var already bool
		if err := tx.QueryRow(r.Context(), `select exists(select 1 from memberships m join users u on u.id = m.user_id
			where m.organizer_id = $1 and lower(u.email) = $2)`, a.Organizer.ID, email).Scan(&already); err != nil {
			return err
		}
		if already {
			return &web.Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми",
				Fields: map[string]string{"email": "Ця людина вже в команді"}}
		}
		if _, err := tx.Exec(r.Context(), `delete from invites where lower(email) = $1 and accepted_at is null`, email); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `insert into invites (id, organizer_id, email, role, token_hash, invited_by, expires_at)
			values ($1, $2, $3, $4, $5, $6, now() + interval '7 days')`,
			web.NewID(), a.Organizer.ID, email, in.Role, hash, user.ID); err != nil {
			return err
		}
		body := fmt.Sprintf("Вітаємо!\n\n%s запрошує вас до команди «%s» на Касі.\n\nПрийняти запрошення:\n%s/invite/%s\n\nПосилання діє 7 днів.\n",
			user.Name, a.Organizer.Name, s.cfg.RootURL(), token)
		if err := s.mail.Send(r.Context(), tx, email, "Запрошення до команди «"+a.Organizer.Name+"»", body); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), a.Organizer.ID, "team.invited", email, map[string]string{"role": in.Role})
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

func (s *Service) handleInviteCancel(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	org := AccessOf(r.Context()).Organizer
	err = s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		_, err := tx.Exec(r.Context(), `delete from invites where id = $1 and accepted_at is null`, id)
		return err
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

func (s *Service) handleTeamRemove(w http.ResponseWriter, r *http.Request) error {
	userID, err := web.ID(r, "user")
	if err != nil {
		return err
	}
	org := AccessOf(r.Context()).Organizer
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		// The last owner cannot leave: the cabinet would be locked for ever.
		var role string
		var email string
		err := tx.QueryRow(r.Context(), `select m.role, u.email from memberships m join users u on u.id = m.user_id
			where m.organizer_id = $1 and m.user_id = $2 for update of m`, org.ID, userID).Scan(&role, &email)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if role == Owner {
			return web.Conflict("last_owner", "Власника не можна вилучити")
		}
		if _, err := tx.Exec(r.Context(), `delete from memberships where organizer_id = $1 and user_id = $2`, org.ID, userID); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "team.removed", email, nil)
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

type inviteRow struct {
	ID          string `db:"id"`
	OrganizerID string `db:"organizer_id"`
	Organizer   string `db:"organizer"`
	Email       string `db:"email"`
	Role        string `db:"role"`
	HasAccount  bool   `db:"has_account"`
}

func findInvite(r *http.Request, tx db.Tx) (inviteRow, error) {
	row, err := db.One[inviteRow](r.Context(), tx, `select i.id, i.organizer_id, o.name as organizer, i.email, i.role,
		exists(select 1 from users u where lower(u.email) = lower(i.email)) as has_account
		from invites i join organizers o on o.id = i.organizer_id
		where i.token_hash = $1 and i.accepted_at is null and i.expires_at > now() for update of i`,
		sign.Hash(r.PathValue("token")))
	if db.NotFound(err) {
		return row, web.E(404, "invite_gone", "Запрошення недійсне або вже використане")
	}
	return row, err
}

func (s *Service) handleInviteShow(w http.ResponseWriter, r *http.Request) error {
	var row inviteRow
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		row, e = findInvite(r, tx)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"organizer": row.Organizer, "email": row.Email, "role": row.Role, "has_account": row.HasAccount})
}

// Accept joins the team. A person without an account creates one here; a
// person with an account must be signed in as the invited address, so a
// forwarded link cannot be used by somebody else's account.
func (s *Service) handleInviteAccept(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	current, signedIn := identity.Current(r.Context())
	err := s.db.System(r.Context(), func(tx db.Tx) error {
		row, err := findInvite(r, tx)
		if err != nil {
			return err
		}
		var userID, email string
		switch {
		case row.HasAccount && signedIn && strings.EqualFold(current.Email, row.Email):
			userID, email = current.ID, current.Email
		case row.HasAccount:
			return web.E(401, "login_first", "Увійдіть як "+row.Email+", щоб прийняти запрошення")
		default:
			v := web.Invalid{}
			identity.CheckNew(v, row.Email, in.Name, in.Password)
			if err := v.Err(); err != nil {
				return err
			}
			user, err := identity.Create(r.Context(), tx, row.Email, in.Name, in.Password, nil)
			if err != nil {
				return err
			}
			userID, email = user.ID, user.Email
			if err := s.auth.OpenSession(r.Context(), tx, w, r, user.ID); err != nil {
				return err
			}
		}
		if err := AddMember(r.Context(), tx, row.OrganizerID, userID, row.Role); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `update invites set accepted_at = now() where id = $1`, row.ID); err != nil {
			return err
		}
		actor := audit.Actor{UserID: userID, Email: email, IP: s.auth.IP(r)}
		return audit.Write(r.Context(), tx, actor, row.OrganizerID, "team.joined", email, map[string]string{"role": row.Role})
	})
	if err != nil {
		return err
	}
	return web.NoContent(w)
}

// ── The platform's admin ──────────────────────────────────────────────────

type organizerRow struct {
	Organizer
	Events  int   `db:"events" json:"events"`
	Revenue int64 `db:"revenue" json:"revenue"`
}

func (s *Service) handlePlatformList(w http.ResponseWriter, r *http.Request) error {
	var list []organizerRow
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = db.All[organizerRow](r.Context(), tx, `select o.id, o.slug, o.name, o.description, o.contact_email,
			o.accent, o.status, o.fee_bps, o.iban, o.created_at,
			(select count(*) from events e where e.organizer_id = o.id)::int as events,
			(select coalesce(sum(total), 0) from orders x where x.organizer_id = o.id and x.status = 'paid')::bigint as revenue
			from organizers o order by (o.status = 'pending') desc, o.created_at desc`)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

// The platform approves, blocks and sets the fee of an organizer.
func (s *Service) handlePlatformUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Status *string `json:"status"`
		FeeBps *int    `json:"fee_bps"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	v := web.Invalid{}
	if in.Status != nil && *in.Status != "active" && *in.Status != "blocked" {
		v.Add("status", "Статус: active або blocked")
	}
	if in.FeeBps != nil && (*in.FeeBps < 0 || *in.FeeBps > 3000) {
		v.Add("fee_bps", "Комісія: від 0 до 30%")
	}
	if err := v.Err(); err != nil {
		return err
	}
	var org Organizer
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		var err error
		org, err = db.One[Organizer](r.Context(), tx, `update organizers set status = coalesce($2, status),
			fee_bps = coalesce($3, fee_bps) where id = $1 returning `+organizerColumns, id, in.Status, in.FeeBps)
		if db.NotFound(err) {
			return web.ErrNotFound
		}
		if err != nil {
			return err
		}
		if in.Status != nil {
			subject := "Вашу сторінку на Касі відкрито"
			body := fmt.Sprintf("Вітаємо!\n\n«%s» перевірено. Тепер ви можете публікувати події й продавати квитки:\n%s\n", org.Name, s.cfg.OrganizerURL(org.Slug))
			if *in.Status == "blocked" {
				subject = "Продаж на Касі призупинено"
				body = fmt.Sprintf("«%s»: продаж квитків призупинено. Напишіть нам, щоб з’ясувати причину.\n", org.Name)
			}
			if err := s.mail.Send(r.Context(), tx, org.ContactEmail, subject, body); err != nil {
				return err
			}
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "platform.organizer", org.Slug, in)
	})
	if err != nil {
		return err
	}
	return web.OK(w, org)
}

func (s *Service) handlePlatformAudit(w http.ResponseWriter, r *http.Request) error {
	limit, offset := web.Page(r)
	var list []audit.Record
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = audit.List(r.Context(), tx, "", limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}
