package app_test

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"kasa/api/internal/catalog"
	"kasa/api/internal/checkout"
	"kasa/api/internal/orders"
	"kasa/api/internal/payments"
	"kasa/api/internal/platform/db"
)

// A hall with numbered seats: the buyer picks the very seats.

// hall gives the shop's ticket type a plan and returns the seat ids as
// hall[row-1][number-1].
func (s shop) hall(t *testing.T, rows, perRow int) [][]string {
	t.Helper()
	must(t, a.DB.Tenant(ctx, s.org.ID, func(tx db.Tx) error {
		return catalog.SetPlan(ctx, tx, s.org.ID, s.event, s.ticket, rows, perRow)
	}))
	out := make([][]string, rows)
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		seats, err := catalog.Seats(ctx, tx, s.event)
		for _, seat := range seats {
			out[seat.Row-1] = append(out[seat.Row-1], seat.ID)
		}
		return err
	}))
	return out
}

func (s shop) placeSeats(seats ...string) (orders.Order, error) {
	return a.Checkout.Place(ctx, s.org, checkout.Request{
		EventID: s.event, Email: "buyer@example.com", Name: "Покупець",
		Items: []checkout.Want{{TypeID: s.ticket, Seats: seats}},
	})
}

func seatStatus(t *testing.T, id string) string {
	t.Helper()
	return scalar[string](t, `select status from seats where id = $1`, id)
}

func expireNow(t *testing.T, o orders.Order) {
	t.Helper()
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `update jobs set run_at = now() where payload->>'order' = $1`, o.ID)
		return err
	}))
	drain()
}

func TestOneSeatGoesToOneBuyer(t *testing.T) {
	s := newShop(t, 0, 100_00)
	hall := s.hall(t, 2, 5)
	seat := hall[0][2]
	var won, lost atomic.Int64
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			_, err := s.placeSeats(seat)
			switch {
			case err == nil:
				won.Add(1)
			case errors.Is(err, catalog.ErrSeatTaken):
				lost.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || lost.Load() != 29 {
		t.Fatalf("one seat, 30 buyers: %d got it, %d were refused", won.Load(), lost.Load())
	}
	// Those who lost took nothing with them: the counter matches the hall.
	if sold, held := s.seats(t); sold != 0 || held != 1 {
		t.Errorf("sold %d held %d, want 0 and 1", sold, held)
	}
	if n := scalar[int](t, `select count(*) from seats where ticket_type_id = $1 and status <> 'free'`, s.ticket); n != 1 {
		t.Errorf("%d seats are taken, want 1", n)
	}
}

func TestOrderWithATakenSeatTakesNothing(t *testing.T) {
	s := newShop(t, 0, 100_00)
	hall := s.hall(t, 1, 4)
	_, err := s.placeSeats(hall[0][1])
	must(t, err)
	// Three seats, one of them gone: the other two must stay free.
	if _, err := s.placeSeats(hall[0][0], hall[0][1], hall[0][2]); !errors.Is(err, catalog.ErrSeatTaken) {
		t.Fatalf("want seat_taken, got %v", err)
	}
	for _, i := range []int{0, 2} {
		if status := seatStatus(t, hall[0][i]); status != "free" {
			t.Errorf("seat %d is %s after a failed order", i+1, status)
		}
	}
	if _, held := s.seats(t); held != 1 {
		t.Errorf("held %d, want 1", held)
	}
}

func TestPaidSeatIsPrintedOnTheTicket(t *testing.T) {
	s := newShop(t, 0, 100_00)
	hall := s.hall(t, 3, 6)
	o, err := s.placeSeats(hall[2][4], hall[2][3])
	must(t, err)
	if o.Total != 200_00 {
		t.Fatalf("two seats cost %d", o.Total)
	}
	must(t, webhook("paid-"+o.ID, payments.Succeeded, s.invoice(t, o), o.Total))
	if status := seatStatus(t, hall[2][4]); status != "sold" {
		t.Errorf("a paid seat is %s", status)
	}
	var labels []string
	must(t, a.DB.System(ctx, func(tx db.Tx) error {
		rows, err := tx.Query(ctx, `select seat from tickets where order_id = $1 order by seat`, o.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var label string
			rows.Scan(&label)
			labels = append(labels, label)
		}
		return rows.Err()
	}))
	if fmt.Sprint(labels) != "[Ряд 3, місце 4 Ряд 3, місце 5]" {
		t.Errorf("tickets say %v", labels)
	}
}

func TestUnpaidAndRefundedSeatsComeBack(t *testing.T) {
	s := newShop(t, 0, 100_00)
	hall := s.hall(t, 1, 3)

	unpaid, err := s.placeSeats(hall[0][0])
	must(t, err)
	expireNow(t, unpaid)
	if status := seatStatus(t, hall[0][0]); status != "free" {
		t.Errorf("the seat of an expired order is %s", status)
	}

	paid, err := s.placeSeats(hall[0][1])
	must(t, err)
	must(t, webhook("paid-"+paid.ID, payments.Succeeded, s.invoice(t, paid), paid.Total))
	if status, _ := s.owner.do("POST", "/api/admin/"+s.org.ID+"/orders/"+paid.ID+"/refund", map[string]string{"reason": "тест"}, nil, "Origin", "http://kasa.test"); status/100 != 2 {
		t.Fatalf("refund: %d", status)
	}
	drain()
	if status := seatStatus(t, hall[0][1]); status != "free" {
		t.Errorf("the seat of a refunded order is %s", status)
	}
	if sold, held := s.seats(t); sold != 0 || held != 0 {
		t.Errorf("sold %d held %d, want 0 and 0", sold, held)
	}
	// And somebody else can sit there now.
	if _, err := s.placeSeats(hall[0][0], hall[0][1]); err != nil {
		t.Errorf("the returned seats cannot be bought: %v", err)
	}
}

func TestLatePaymentGetsItsOwnSeatOrTheMoneyBack(t *testing.T) {
	s := newShop(t, 0, 100_00)
	hall := s.hall(t, 1, 3)

	// The seat is still free: the late buyer sits where they chose.
	lucky, err := s.placeSeats(hall[0][0])
	must(t, err)
	payment := s.invoice(t, lucky)
	expireNow(t, lucky)
	must(t, webhook("late-"+lucky.ID, payments.Succeeded, payment, lucky.Total))
	if status := seatStatus(t, hall[0][0]); status != "sold" {
		t.Errorf("the late buyer's seat is %s, want sold", status)
	}

	// The seat went to somebody else: another free seat is no substitute.
	late, err := s.placeSeats(hall[0][1])
	must(t, err)
	payment = s.invoice(t, late)
	expireNow(t, late)
	other, err := s.placeSeats(hall[0][1])
	must(t, err)
	must(t, webhook("late-"+late.ID, payments.Succeeded, payment, late.Total))
	drain()
	if status := scalar[string](t, `select status from payments where id = $1`, payment); status != "refunded" {
		t.Errorf("the late payment is %s, want refunded", status)
	}
	if owner := scalar[string](t, `select order_id::text from seats where id = $1`, hall[0][1]); owner != other.ID {
		t.Error("the seat was taken from the buyer who holds it")
	}
	if status := seatStatus(t, hall[0][2]); status != "free" {
		t.Errorf("the third seat is %s: it was given instead of the chosen one", status)
	}
}

func TestSeatsOfAnotherHallAreRefused(t *testing.T) {
	mine, theirs := newShop(t, 0, 100_00), newShop(t, 0, 100_00)
	mine.hall(t, 1, 2)
	foreign := theirs.hall(t, 1, 2)
	if _, err := mine.placeSeats(foreign[0][0]); !errors.Is(err, catalog.ErrSeatTaken) {
		t.Fatalf("a seat of another organizer: %v", err)
	}
	if status := seatStatus(t, foreign[0][0]); status != "free" {
		t.Errorf("the foreign seat is %s", status)
	}
	// A type with a hall is not sold by count, and a type without one has no seats.
	if _, err := mine.place(1); err == nil {
		t.Error("a seated ticket was sold without a seat")
	}
	plain := newShop(t, 5, 100_00)
	if _, err := plain.placeSeats(foreign[0][1]); err == nil {
		t.Error("a seat was accepted for tickets that have no hall")
	}
}

// draw saves a hall through the cabinet, as the editor does. A letter in
// the drawing is a seat, a dot is an empty place.
func (s shop) draw(lines ...string) (int, string) {
	spots := []catalog.Spot{}
	for y, line := range lines {
		for x, letter := range line {
			if letter != '.' {
				spots = append(spots, catalog.Spot{TypeID: s.ticket, X: x, Y: y})
			}
		}
	}
	return s.owner.do("PUT", "/api/admin/"+s.org.ID+"/events/"+s.event+"/hall", map[string]any{"seats": spots}, nil, "Origin", "http://kasa.test")
}

func TestOrganizerDrawsTheHall(t *testing.T) {
	s := newShop(t, 0, 100_00)
	// An aisle in the middle and a shorter last row.
	if status, body := s.draw("xxx.xxx", "xxx.xxx", ".xx.xx."); status != 200 {
		t.Fatalf("save a drawing: %d %s", status, body)
	}
	if capacity := scalar[int](t, `select capacity from ticket_types where id = $1 and seated`, s.ticket); capacity != 16 {
		t.Errorf("capacity %d, want 16: one ticket for one seat", capacity)
	}
	// The aisle does not break the count: the seat right of it is the fourth.
	if n := scalar[int](t, `select number from seats where ticket_type_id = $1 and x = 4 and y = 0`, s.ticket); n != 4 {
		t.Errorf("the seat after the aisle has number %d, want 4", n)
	}
	if n := scalar[int](t, `select number from seats where ticket_type_id = $1 and x = 1 and y = 2`, s.ticket); n != 1 {
		t.Errorf("the first seat of the short row has number %d, want 1", n)
	}

	// Somebody buys row 2, seat 2.
	seat := scalar[string](t, `select id::text from seats where ticket_type_id = $1 and row = 2 and number = 2`, s.ticket)
	o, err := s.placeSeats(seat)
	must(t, err)
	must(t, webhook("paid-"+o.ID, payments.Succeeded, s.invoice(t, o), o.Total))

	// The hall can grow and lose free seats around a seat that is sold...
	if status, body := s.draw("xxx.xxx", "xxx.xx.", ".xx.xx.", "xxxxxxx"); status != 200 {
		t.Fatalf("redraw around a sold seat: %d %s", status, body)
	}
	if status := seatStatus(t, seat); status != "sold" {
		t.Errorf("the sold seat is %s after a redraw", status)
	}
	if capacity := scalar[int](t, `select capacity from ticket_types where id = $1`, s.ticket); capacity != 22 {
		t.Errorf("capacity %d, want 22", capacity)
	}
	// ...but the sold seat itself cannot be erased,
	if status, _ := s.draw("xxx.xxx", "x.x.xx.", ".xx.xx.", "xxxxxxx"); status != 409 {
		t.Errorf("a sold seat was erased: %d", status)
	}
	// nor get another number: a seat drawn to the left of it would shift it,
	if status, _ := s.draw("xxx.xxx", ".xx.xx.", ".xx.xx.", "xxxxxxx"); status != 409 {
		t.Errorf("a sold seat was renumbered: %d", status)
	}
	// nor another row: without the row in front of it, it would become the first.
	if status, _ := s.draw(".......", "xxx.xx.", ".xx.xx.", "xxxxxxx"); status != 409 {
		t.Errorf("a sold seat was moved to another row: %d", status)
	}
	if n := scalar[int](t, `select count(*) from seats where ticket_type_id = $1`, s.ticket); n != 22 {
		t.Errorf("%d seats after refused drawings, want 22", n)
	}
}

func TestDrawingIsChecked(t *testing.T) {
	mine, theirs := newShop(t, 0, 100_00), newShop(t, 0, 100_00)
	path := "/api/admin/" + mine.org.ID + "/events/" + mine.event + "/hall"
	save := func(spots ...catalog.Spot) int {
		status, _ := mine.owner.do("PUT", path, map[string]any{"seats": spots}, nil, "Origin", "http://kasa.test")
		return status
	}
	if status := save(catalog.Spot{TypeID: theirs.ticket, X: 1, Y: 1}); status != 400 {
		t.Errorf("a seat of another organizer's tickets: %d", status)
	}
	if status := save(catalog.Spot{TypeID: mine.ticket, X: 1, Y: 1}, catalog.Spot{TypeID: mine.ticket, X: 1, Y: 1}); status != 400 {
		t.Errorf("two seats in one place: %d", status)
	}
	if status := save(catalog.Spot{TypeID: mine.ticket, X: catalog.HallWidth, Y: 0}); status != 400 {
		t.Errorf("a seat off the sheet: %d", status)
	}
	// Tickets that are already sold by count cannot turn into seats:
	// nobody could say which seat the first buyers have.
	plain := newShop(t, 5, 100_00)
	plain.buy(t, 1)
	if status, _ := plain.draw("xxx"); status != 409 {
		t.Errorf("tickets sold by count became a hall: %d", status)
	}
	// Another organizer cannot draw in my hall.
	if status, _ := theirs.owner.do("PUT", path, map[string]any{"seats": []catalog.Spot{}}, nil, "Origin", "http://kasa.test"); status != 403 && status != 404 {
		t.Errorf("a stranger saved my hall: %d", status)
	}
}
