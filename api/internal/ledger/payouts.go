package ledger

import (
	"fmt"
	"net/http"
	"time"

	"kasa/api/internal/audit"
	"kasa/api/internal/identity"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/mail"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
)

// A payout moves what the platform owes an organizer to their bank
// account. The organizer asks; the money leaves their balance at once
// (so it cannot be asked for twice) and waits on the "payouts" account;
// the platform's administrator sends the bank transfer and marks it paid,
// or rejects it, which puts the money back.

const minPayout = 100_00 // 100 ₴

type Payout struct {
	ID          string     `db:"id" json:"id"`
	OrganizerID string     `db:"organizer_id" json:"organizer_id"`
	Amount      int        `db:"amount" json:"amount"`
	IBAN        string     `db:"iban" json:"iban"`
	Status      string     `db:"status" json:"status"`
	Note        string     `db:"note" json:"note"`
	CreatedAt   time.Time  `db:"created_at" json:"created_at"`
	DecidedAt   *time.Time `db:"decided_at" json:"decided_at"`
}

const payoutColumns = `id, organizer_id, amount, iban, status, note, created_at, decided_at`

type Service struct {
	db      *db.DB
	auth    *identity.Service
	tenants *tenancy.Service
	mail    *mail.Mailer
}

func New(d *db.DB, auth *identity.Service, tenants *tenancy.Service, mailer *mail.Mailer) *Service {
	return &Service{db: d, auth: auth, tenants: tenants, mail: mailer}
}

func (s *Service) Routes(mux *http.ServeMux) {
	owner := s.tenants.Member(tenancy.Owner)
	admin := identity.Platform("admin")
	staff := identity.Platform("admin", "support")

	mux.Handle("GET /api/admin/{org}/finance", owner(web.Handler(s.handleFinance)))
	mux.Handle("POST /api/admin/{org}/payouts", owner(web.Handler(s.handleRequest)))
	mux.Handle("GET /api/platform/payouts", staff(web.Handler(s.handlePlatformList)))
	mux.Handle("POST /api/platform/payouts/{id}/{decision}", admin(web.Handler(s.handleDecide)))
	mux.Handle("GET /api/platform/ledger", staff(web.Handler(s.handleReconcile)))
}

// statementLine is one movement on an organizer's account, as they see it:
// plus is money earned, minus is money taken or returned.
type statementLine struct {
	At     time.Time `db:"created_at" json:"at"`
	Kind   string    `db:"kind" json:"kind"`
	Memo   string    `db:"memo" json:"memo"`
	Amount int64     `db:"amount" json:"amount"`
}

func (s *Service) handleFinance(w http.ResponseWriter, r *http.Request) error {
	org := tenancy.AccessOf(r.Context()).Organizer
	limit, offset := web.Page(r)
	var balance int64
	var lines []statementLine
	var payouts []Payout
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		var err error
		if balance, err = Available(r.Context(), tx, org.ID); err != nil {
			return err
		}
		lines, err = db.All[statementLine](r.Context(), tx, `select e.created_at, e.kind, e.memo, -l.amount as amount
			from ledger_lines l join ledger_entries e on e.id = l.entry_id
			join ledger_accounts a on a.id = l.account_id
			where a.kind = 'organizer' and a.organizer_id = $1
			order by e.created_at desc, e.id desc limit $2 offset $3`, org.ID, limit, offset)
		if err != nil {
			return err
		}
		payouts, err = db.All[Payout](r.Context(), tx, `select `+payoutColumns+` from payouts order by created_at desc limit 50`)
		return err
	})
	if err != nil {
		return err
	}
	return web.OK(w, map[string]any{"balance": balance, "min_payout": minPayout, "iban": org.IBAN,
		"fee_bps": org.FeeBps, "statement": lines, "payouts": payouts})
}

func (s *Service) handleRequest(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Amount int `json:"amount"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	org := tenancy.AccessOf(r.Context()).Organizer
	user, _ := identity.Current(r.Context())
	if org.IBAN == "" {
		return web.Conflict("no_iban", "Спершу вкажіть IBAN у налаштуваннях")
	}
	if in.Amount < minPayout {
		return web.Invalid{"amount": "Найменша виплата: 100 ₴"}.Err()
	}
	var payout Payout
	err := s.db.Tenant(r.Context(), org.ID, func(tx db.Tx) error {
		if err := Lock(r.Context(), tx, org.ID); err != nil {
			return err
		}
		available, err := Available(r.Context(), tx, org.ID)
		if err != nil {
			return err
		}
		if int64(in.Amount) > available {
			return web.Invalid{"amount": "На балансі менше"}.Err()
		}
		payout, err = db.One[Payout](r.Context(), tx, `insert into payouts (id, organizer_id, amount, iban, requested_by)
			values ($1, $2, $3, $4, $5) returning `+payoutColumns, web.NewID(), org.ID, in.Amount, org.IBAN, user.ID)
		if err != nil {
			return err
		}
		if err := Post(r.Context(), tx, "payout.requested", payout.ID, "Запит на виплату",
			Line{Organizer, org.ID, int64(in.Amount)}, Line{Payouts, "", -int64(in.Amount)}); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), org.ID, "payout.requested", payout.ID, map[string]int{"amount": in.Amount})
	})
	if err != nil {
		return err
	}
	return web.OK(w, payout)
}

type payoutRow struct {
	Payout
	Organizer string `db:"organizer" json:"organizer"`
}

func (s *Service) handlePlatformList(w http.ResponseWriter, r *http.Request) error {
	limit, offset := web.Page(r)
	var list []payoutRow
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		list, e = db.All[payoutRow](r.Context(), tx, `select p.id, p.organizer_id, p.amount, p.iban, p.status, p.note,
			p.created_at, p.decided_at, o.name as organizer
			from payouts p join organizers o on o.id = p.organizer_id
			order by (p.status = 'requested') desc, p.created_at desc limit $1 offset $2`, limit, offset)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, list)
}

// Decide finishes a payout: "pay" after the bank transfer is sent,
// "reject" to put the money back on the organizer's balance.
func (s *Service) handleDecide(w http.ResponseWriter, r *http.Request) error {
	id, err := web.ID(r, "id")
	if err != nil {
		return err
	}
	decision := r.PathValue("decision")
	if decision != "pay" && decision != "reject" {
		return web.ErrNotFound
	}
	var in struct {
		Note string `json:"note"`
	}
	if err := web.Read(r, &in); err != nil {
		return err
	}
	if len(in.Note) > 500 {
		return web.Invalid{"note": "Не більше 500 символів"}.Err()
	}
	user, _ := identity.Current(r.Context())
	var payout Payout
	err = s.db.System(r.Context(), func(tx db.Tx) error {
		status := map[string]string{"pay": "paid", "reject": "rejected"}[decision]
		// The WHERE lets a payout be decided once, even on a double click.
		var err error
		payout, err = db.One[Payout](r.Context(), tx, `update payouts set status = $2, note = $3, decided_by = $4, decided_at = now()
			where id = $1 and status = 'requested' returning `+payoutColumns, id, status, in.Note, user.ID)
		if db.NotFound(err) {
			return web.Conflict("decided", "Цю виплату вже опрацьовано")
		}
		if err != nil {
			return err
		}
		amount := int64(payout.Amount)
		org, err := tenancy.ByID(r.Context(), tx, payout.OrganizerID)
		if err != nil {
			return err
		}
		var subject, body string
		if decision == "pay" {
			err = Post(r.Context(), tx, "payout.paid", payout.ID, "Виплату надіслано",
				Line{Payouts, "", amount}, Line{Provider, "", -amount})
			subject = "Виплату надіслано"
			body = fmt.Sprintf("Ми переказали %s на рахунок %s. Гроші надходять протягом одного–двох банківських днів.\n", Money(payout.Amount), payout.IBAN)
		} else {
			err = Post(r.Context(), tx, "payout.rejected", payout.ID, "Виплату відхилено, гроші повернуто на баланс",
				Line{Payouts, "", amount}, Line{Organizer, payout.OrganizerID, -amount})
			subject = "Виплату відхилено"
			body = fmt.Sprintf("Запит на виплату %s відхилено, гроші повернулися на баланс.\n%s\n", Money(payout.Amount), in.Note)
		}
		if err != nil {
			return err
		}
		if err := s.mail.Send(r.Context(), tx, org.ContactEmail, subject, body); err != nil {
			return err
		}
		return audit.Write(r.Context(), tx, s.auth.ActorOf(r), payout.OrganizerID, "payout."+status, payout.ID,
			map[string]any{"amount": payout.Amount, "note": in.Note})
	})
	if err != nil {
		return err
	}
	return web.OK(w, payout)
}

func (s *Service) handleReconcile(w http.ResponseWriter, r *http.Request) error {
	var totals Totals
	err := s.db.System(r.Context(), func(tx db.Tx) (e error) {
		totals, e = Reconcile(r.Context(), tx)
		return e
	})
	if err != nil {
		return err
	}
	return web.OK(w, totals)
}

// Money writes kopecks the way people read them: 125050 → "1 250,50 ₴".
func Money(kopecks int) string {
	whole := fmt.Sprint(kopecks / 100)
	var grouped []byte
	for i, c := range []byte(whole) {
		if i > 0 && (len(whole)-i)%3 == 0 {
			grouped = append(grouped, 0xC2, 0xA0) // a non-breaking space
		}
		grouped = append(grouped, c)
	}
	if kopecks%100 == 0 {
		return string(grouped) + " ₴"
	}
	return fmt.Sprintf("%s,%02d ₴", grouped, kopecks%100)
}
