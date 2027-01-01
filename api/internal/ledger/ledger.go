// Package ledger is the book of money, kept by double entry.
//
// Four accounts are enough:
//
//	provider    money that sits at the payment provider and belongs to us all
//	organizer   what the platform owes to one organizer (one account each)
//	revenue     the platform's fees
//	payouts     money an organizer asked for that is on its way to the bank
//
// A sale of 1000 ₴ with a 5% fee is one entry of three lines:
//
//	provider   +1000      organizer  −950      revenue  −50
//
// Lines of an entry always sum to zero (the database checks it on commit),
// entries are never changed or deleted, and a mistake is fixed by a new
// entry. So at any moment the whole book sums to zero, and "how much do we
// owe this organizer" is a sum over its account, not a number somebody
// could forget to update.
package ledger

import (
	"context"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
)

const (
	Provider  = "provider"
	Organizer = "organizer"
	Revenue   = "revenue"
	Payouts   = "payouts"
)

// Line moves money on one account: positive is a debit, negative a credit.
type Line struct {
	Account     string // one of the kinds above
	OrganizerID string // only for the organizer account
	Amount      int64
}

func accountID(ctx context.Context, tx db.Tx, kind, organizerID string) (id string, err error) {
	find := `select id from ledger_accounts where kind = $1 and organizer_id is not distinct from nullif($2, '')::uuid`
	err = tx.QueryRow(ctx, find, kind, organizerID).Scan(&id)
	if !db.NotFound(err) {
		return id, err
	}
	if _, err = tx.Exec(ctx, `insert into ledger_accounts (id, kind, organizer_id) values ($1, $2, nullif($3, '')::uuid)
		on conflict do nothing`, web.NewID(), kind, organizerID); err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, find, kind, organizerID).Scan(&id)
	return id, err
}

// Post writes an entry. kind and refID name the business event ("sale" of
// order X); posting the same event again does nothing, so a repeated
// webhook can never book a sale twice.
func Post(ctx context.Context, tx db.Tx, kind, refID, memo string, lines ...Line) error {
	entryID := web.NewID()
	tag, err := tx.Exec(ctx, `insert into ledger_entries (id, kind, ref_id, memo) values ($1, $2, $3, $4)
		on conflict (kind, ref_id) do nothing`, entryID, kind, refID, memo)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	for _, line := range lines {
		if line.Amount == 0 {
			continue // a free order has no fee line
		}
		account, err := accountID(ctx, tx, line.Account, line.OrganizerID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `insert into ledger_lines (entry_id, account_id, amount) values ($1, $2, $3)`,
			entryID, account, line.Amount); err != nil {
			return err
		}
	}
	return nil
}

// Sale books a paid order: the provider holds the money, most of it is
// owed to the organizer, the fee is ours.
func Sale(ctx context.Context, tx db.Tx, orderID, organizerID, memo string, total, fee int) error {
	return Post(ctx, tx, "sale", orderID, memo,
		Line{Provider, "", int64(total)},
		Line{Organizer, organizerID, -int64(total - fee)},
		Line{Revenue, "", -int64(fee)})
}

// Refund is a sale backwards. The fee is returned too: the buyer gets
// everything, and the platform does not earn on a sale that did not happen.
func Refund(ctx context.Context, tx db.Tx, orderID, organizerID, memo string, total, fee int) error {
	return Post(ctx, tx, "refund", orderID, memo,
		Line{Provider, "", -int64(total)},
		Line{Organizer, organizerID, int64(total - fee)},
		Line{Revenue, "", int64(fee)})
}

// Lock makes every change of one organizer's money wait for the previous
// one. Without it two payouts asked at the same moment would both see the
// same balance and together take more than there is.
func Lock(ctx context.Context, tx db.Tx, organizerID string) error {
	_, err := tx.Exec(ctx, `select 1 from organizers where id = $1 for update`, organizerID)
	return err
}

// Balance is what the platform owes an organizer right now, in kopecks.
func Balance(ctx context.Context, tx db.Tx, organizerID string) (balance int64, err error) {
	err = tx.QueryRow(ctx, `select coalesce(-sum(l.amount), 0) from ledger_lines l
		join ledger_accounts a on a.id = l.account_id
		where a.kind = 'organizer' and a.organizer_id = $1`, organizerID).Scan(&balance)
	return
}

// Available is the balance minus refunds that are already promised to
// buyers but not yet confirmed by the provider. Payouts and new refunds are
// measured against it, so the same money is never promised twice.
func Available(ctx context.Context, tx db.Tx, organizerID string) (int64, error) {
	balance, err := Balance(ctx, tx, organizerID)
	if err != nil {
		return 0, err
	}
	var promised int64
	err = tx.QueryRow(ctx, `select coalesce(sum(o.total - o.fee), 0) from refunds r
		join payments p on p.id = r.payment_id join orders o on o.id = p.order_id
		where r.organizer_id = $1 and r.status = 'pending' and o.status = 'paid'`, organizerID).Scan(&promised)
	return balance - promised, err
}

// ── Reconciliation ────────────────────────────────────────────────────────

// Check compares two numbers that must be equal if no money is lost.
type Check struct {
	Name     string `json:"name"`
	Expected int64  `json:"expected"`
	Actual   int64  `json:"actual"`
	OK       bool   `json:"ok"`
}

type Totals struct {
	Provider  int64   `json:"provider"`  // held by the payment provider
	Organizer int64   `json:"organizer"` // owed to organizers
	Revenue   int64   `json:"revenue"`   // earned by the platform
	Payouts   int64   `json:"payouts"`   // on the way to organizers
	Checks    []Check `json:"checks"`
}

// Reconcile counts the money in two independent ways and compares: once
// from the ledger, once from the orders, payments and payouts themselves.
func Reconcile(ctx context.Context, tx db.Tx) (Totals, error) {
	var t Totals
	sum := func(sql string) (n int64, err error) {
		err = tx.QueryRow(ctx, sql).Scan(&n)
		return
	}
	byKind := func(kind string) (int64, error) {
		var n int64
		err := tx.QueryRow(ctx, `select coalesce(sum(l.amount), 0) from ledger_lines l
			join ledger_accounts a on a.id = l.account_id where a.kind = $1`, kind).Scan(&n)
		return n, err
	}
	var err error
	if t.Provider, err = byKind(Provider); err != nil {
		return t, err
	}
	owed, err := byKind(Organizer)
	if err != nil {
		return t, err
	}
	earned, err := byKind(Revenue)
	if err != nil {
		return t, err
	}
	onTheWay, err := byKind(Payouts)
	if err != nil {
		return t, err
	}
	t.Organizer, t.Revenue, t.Payouts = -owed, -earned, -onTheWay

	add := func(name string, expected, actual int64) {
		t.Checks = append(t.Checks, Check{Name: name, Expected: expected, Actual: actual, OK: expected == actual})
	}
	add("Уся книга сходиться в нуль", 0, t.Provider+owed+earned+onTheWay)

	paid, err := sum(`select coalesce(sum(amount), 0) from payments where status = 'succeeded'`)
	if err != nil {
		return t, err
	}
	paidOut, err := sum(`select coalesce(sum(amount), 0) from payouts where status = 'paid'`)
	if err != nil {
		return t, err
	}
	add("Гроші у провайдера = успішні платежі − виплати", paid-paidOut, t.Provider)

	orders, err := sum(`select coalesce(sum(total), 0) from orders where status = 'paid'`)
	if err != nil {
		return t, err
	}
	add("Успішні платежі = оплачені замовлення", orders, paid)

	fees, err := sum(`select coalesce(sum(fee), 0) from orders where status = 'paid'`)
	if err != nil {
		return t, err
	}
	add("Дохід платформи = комісії оплачених замовлень", fees, t.Revenue)

	requested, err := sum(`select coalesce(sum(amount), 0) from payouts where status = 'requested'`)
	if err != nil {
		return t, err
	}
	add("Виплати в дорозі = запити, що чекають", requested, t.Payouts)

	negative, err := sum(`select count(*) from (select a.organizer_id from ledger_lines l
		join ledger_accounts a on a.id = l.account_id where a.kind = 'organizer'
		group by a.organizer_id having sum(l.amount) > 0) x`)
	if err != nil {
		return t, err
	}
	add("Організаторів з боргом перед платформою", 0, negative)
	return t, nil
}
