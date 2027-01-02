package catalog

import (
	"context"
	"fmt"
	"sort"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
)

// A hall with numbered seats.
//
// The organizer draws the hall on a grid: each seat has a place (x, y)
// and belongs to a ticket type, which is its zone and its price. Every
// seat is a row in the database and a buyer picks the very seats. Taking
// a seat is one UPDATE with "where status = 'free'" in it: of two buyers
// who press the same seat at the same moment the database lets one through.

type Seat struct {
	ID     string `db:"id" json:"id"`
	TypeID string `db:"ticket_type_id" json:"type_id"`
	Row    int    `db:"row" json:"row"`
	Number int    `db:"number" json:"number"`
	Status string `db:"status" json:"status"`
	X      int    `db:"x" json:"x"`
	Y      int    `db:"y" json:"y"`
}

const seatColumns = `id, ticket_type_id, row, number, status, x, y`

// ErrSeatTaken is returned when somebody else was faster.
var ErrSeatTaken = web.Conflict("seat_taken", "Це місце щойно зайняли. Виберіть інше")

// Seats is the whole hall of an event, from the stage back and left to right.
func Seats(ctx context.Context, tx db.Tx, eventID string) ([]Seat, error) {
	return db.All[Seat](ctx, tx, `select `+seatColumns+` from seats where event_id = $1 order by y, x`, eventID)
}

// ── Drawing ───────────────────────────────────────────────────────────────

// Spot is one seat of a drawing: where it is and which zone it is in.
type Spot struct {
	TypeID string `json:"type_id"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
}

// The size of the sheet a hall is drawn on, and how many seats fit a hall.
const (
	HallWidth  = 60
	HallHeight = 40
	HallSeats  = 2400
)

type place struct{ x, y int }

type label struct {
	typeID      string
	row, number int
}

// number gives every spot its row and number. Rows of a zone are counted
// from the stage, seats in a row from the left; an aisle does not break
// the count.
func number(spots []Spot) map[place]label {
	sorted := append([]Spot(nil), spots...)
	sort.Slice(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if a.TypeID != b.TypeID {
			return a.TypeID < b.TypeID
		}
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		return a.X < b.X
	})
	labels := make(map[place]label, len(sorted))
	row, seat := 0, 0
	for i, s := range sorted {
		switch {
		case i == 0 || sorted[i-1].TypeID != s.TypeID:
			row, seat = 1, 1
		case sorted[i-1].Y != s.Y:
			row, seat = row+1, 1
		default:
			seat++
		}
		labels[place{s.X, s.Y}] = label{s.TypeID, row, seat}
	}
	return labels
}

func hallError(message string) error { return web.Conflict("hall", message) }

// Draw makes the hall of an event look like the drawing. Seats that stay
// where they were keep their orders; a seat that somebody holds or has
// bought can be neither removed nor given another row, number or zone:
// its ticket is already printed.
func Draw(ctx context.Context, tx db.Tx, organizerID, eventID string, spots []Spot) error {
	if len(spots) > HallSeats {
		return hallError(fmt.Sprintf("У залі може бути до %d місць", HallSeats))
	}
	// The lock keeps sales of these tickets out until the hall is saved.
	types, err := db.All[TicketType](ctx, tx, `select `+typeColumns+` from ticket_types
		where event_id = $1 order by position, id for update`, eventID)
	if err != nil {
		return err
	}
	zones := map[string]TicketType{}
	for _, t := range types {
		zones[t.ID] = t
	}
	count := map[string]int{}
	seen := map[place]bool{}
	for _, s := range spots {
		if _, ok := zones[s.TypeID]; !ok {
			return web.BadRequest("На схемі є місце з невідомим видом квитків")
		}
		if s.X < 0 || s.X >= HallWidth || s.Y < 0 || s.Y >= HallHeight {
			return web.BadRequest("Місце за межами схеми")
		}
		if seen[place{s.X, s.Y}] {
			return web.BadRequest("Два місця в одній клітинці")
		}
		seen[place{s.X, s.Y}] = true
		count[s.TypeID]++
	}
	for id, t := range zones {
		if count[id] > 0 && !t.Seated && t.Sold+t.Held > 0 {
			return hallError(fmt.Sprintf("«%s» уже продають без місць: для зали додайте інший вид квитків", t.Name))
		}
	}

	wanted := number(spots)
	existing, err := Seats(ctx, tx, eventID)
	if err != nil {
		return err
	}
	var gone, movedIDs, movedTypes []string
	var movedRows, movedNumbers []int
	for _, seat := range existing {
		at := place{seat.X, seat.Y}
		want, stays := wanted[at]
		delete(wanted, at)
		same := stays && want == label{seat.TypeID, seat.Row, seat.Number}
		if same {
			continue
		}
		if seat.Status != "free" {
			what := "прибрати"
			if stays {
				what = "перенести в інший ряд чи зону"
			}
			return hallError(fmt.Sprintf("«%s», ряд %d, місце %d уже зайняте: його не можна %s",
				zones[seat.TypeID].Name, seat.Row, seat.Number, what))
		}
		if !stays {
			gone = append(gone, seat.ID)
			continue
		}
		movedIDs, movedTypes = append(movedIDs, seat.ID), append(movedTypes, want.typeID)
		movedRows, movedNumbers = append(movedRows, want.row), append(movedNumbers, want.number)
	}
	var newTypes []string
	var newRows, newNumbers, newX, newY []int
	for at, l := range wanted {
		newTypes = append(newTypes, l.typeID)
		newRows, newNumbers = append(newRows, l.row), append(newNumbers, l.number)
		newX, newY = append(newX, at.x), append(newY, at.y)
	}

	if len(gone) > 0 {
		if _, err := tx.Exec(ctx, `delete from seats where id = any($1::text[]::uuid[])`, gone); err != nil {
			return err
		}
	}
	if len(movedIDs) > 0 {
		if _, err := tx.Exec(ctx, `update seats s set ticket_type_id = v.type, row = v.row, number = v.number
			from unnest($1::text[]::uuid[], $2::text[]::uuid[], $3::int[], $4::int[]) as v(id, type, row, number)
			where s.id = v.id`, movedIDs, movedTypes, movedRows, movedNumbers); err != nil {
			return err
		}
	}
	if len(newTypes) > 0 {
		if _, err := tx.Exec(ctx, `insert into seats (id, organizer_id, event_id, ticket_type_id, row, number, x, y)
			select gen_random_uuid(), $1, $2, v.type, v.row, v.number, v.x, v.y
			from unnest($3::text[]::uuid[], $4::int[], $5::int[], $6::int[], $7::int[]) as v(type, row, number, x, y)`,
			organizerID, eventID, newTypes, newRows, newNumbers, newX, newY); err != nil {
			return err
		}
	}
	// For a zone of the hall the number of tickets is the number of its seats.
	for id, t := range zones {
		switch {
		case count[id] > 0:
			_, err = tx.Exec(ctx, `update ticket_types set seated = true, capacity = $2 where id = $1`, id, count[id])
		case t.Seated:
			// The last seat is erased: nothing to sell until the organizer says how many.
			_, err = tx.Exec(ctx, `update ticket_types set seated = false, capacity = 0 where id = $1`, id)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// SetPlan draws a plain block for one ticket type, rows by seats, under
// whatever the hall has already. Other zones stay as they are.
func SetPlan(ctx context.Context, tx db.Tx, organizerID, eventID, typeID string, rows, perRow int) error {
	existing, err := Seats(ctx, tx, eventID)
	if err != nil {
		return err
	}
	var spots []Spot
	top := 0
	for _, seat := range existing {
		if seat.TypeID == typeID {
			continue
		}
		spots = append(spots, Spot{seat.TypeID, seat.X, seat.Y})
		top = max(top, seat.Y+2)
	}
	for y := range rows {
		for x := range perRow {
			spots = append(spots, Spot{typeID, x, top + y})
		}
	}
	return Draw(ctx, tx, organizerID, eventID, spots)
}

// ── Selling ───────────────────────────────────────────────────────────────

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
	list, err := db.All[Seat](ctx, tx, `select `+seatColumns+` from seats
		where order_id = $1 order by row, number`, orderID)
	labels := map[string][]string{}
	for _, s := range list {
		labels[s.TypeID] = append(labels[s.TypeID], fmt.Sprintf("Ряд %d, місце %d", s.Row, s.Number))
	}
	return labels, err
}
