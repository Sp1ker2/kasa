package catalog

import (
	"context"
	"fmt"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
)

// A hall with numbered seats.
//
// A ticket type may have a plan: rows of seats. Then every seat is a row
// in the database and a buyer picks the very seats. Taking a seat is one
// UPDATE with "where status = 'free'" in it: of two buyers who press the
// same seat at the same moment the database lets one through.

type Seat struct {
	ID     string `db:"id" json:"id"`
	TypeID string `db:"ticket_type_id" json:"type_id"`
	Row    int    `db:"row" json:"row"`
	Number int    `db:"number" json:"number"`
	Status string `db:"status" json:"status"`
}

// Seated tells whether tickets of this type are sold by seat.
func (t TicketType) Seated() bool { return t.SeatRows > 0 }

// ErrSeatTaken is returned when somebody else was faster.
var ErrSeatTaken = web.Conflict("seat_taken", "Це місце щойно зайняли. Виберіть інше")

// Seats is the whole hall of an event, in the order it is drawn.
func Seats(ctx context.Context, tx db.Tx, eventID string) ([]Seat, error) {
	return db.All[Seat](ctx, tx, `select id, ticket_type_id, row, number, status from seats
		where event_id = $1 order by ticket_type_id, row, number`, eventID)
}

// SetPlan builds the seats of a type anew. The caller has checked that
// none of them is sold or held.
func SetPlan(ctx context.Context, tx db.Tx, organizerID, eventID, typeID string, rows, perRow int) error {
	if _, err := tx.Exec(ctx, `delete from seats where ticket_type_id = $1`, typeID); err != nil {
		return err
	}
	if rows == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `insert into seats (id, organizer_id, event_id, ticket_type_id, row, number)
		select gen_random_uuid(), $1, $2, $3, r, n from generate_series(1, $4::int) r, generate_series(1, $5::int) n`,
		organizerID, eventID, typeID, rows, perRow)
	return err
}

// HoldSeats gives free seats of one type to an unpaid order: all or none.
func HoldSeats(ctx context.Context, tx db.Tx, typeID, orderID string, ids []string) error {
	tag, err := tx.Exec(ctx, `update seats set status = 'held', order_id = $2
		where id = any($3::text[]::uuid[]) and ticket_type_id = $1 and status = 'free'`, typeID, orderID, ids)
	if err != nil {
		return err
	}
	if int(tag.RowsAffected()) != len(ids) {
		// The transaction is rolled back by the caller, so the seats that
		// were taken here go back as well.
		return ErrSeatTaken
	}
	return nil
}

// SellSeats marks the held seats of a paid order as sold.
func SellSeats(ctx context.Context, tx db.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `update seats set status = 'sold' where order_id = $1`, orderID)
	return err
}

// FreeSeats returns the seats of an order to sale: it expired, was
// cancelled or refunded.
func FreeSeats(ctx context.Context, tx db.Tx, orderID string) error {
	_, err := tx.Exec(ctx, `update seats set status = 'free', order_id = null where order_id = $1`, orderID)
	return err
}

// SeatLabels are the words for the tickets of an order, by ticket type:
// "Ряд 3, місце 7".
func SeatLabels(ctx context.Context, tx db.Tx, orderID string) (map[string][]string, error) {
	list, err := db.All[Seat](ctx, tx, `select id, ticket_type_id, row, number, status from seats
		where order_id = $1 order by row, number`, orderID)
	labels := map[string][]string{}
	for _, s := range list {
		labels[s.TypeID] = append(labels[s.TypeID], fmt.Sprintf("Ряд %d, місце %d", s.Row, s.Number))
	}
	return labels, err
}
