-- A hall that the organizer draws.
--
-- Until now a hall was a rectangle: so many rows of so many seats. Now
-- each seat has its own place on a grid, so a hall may have aisles, a
-- balcony on the side, a row that is shorter than the others. The place
-- is only where the seat is drawn; what is printed on a ticket is still
-- its row and number.

alter table seats add column x int, add column y int;

-- The rectangles that exist are laid out one under another, centred.
with zone as (
    select t.id, t.seats_per_row,
           coalesce(sum(t.seat_rows + 1) over (partition by t.event_id order by t.position, t.id
               rows between unbounded preceding and 1 preceding), 0)::int as top,
           max(t.seats_per_row) over (partition by t.event_id) as widest
    from ticket_types t
    where t.seat_rows > 0
)
update seats s
set y = zone.top + s.row - 1,
    x = (zone.widest - zone.seats_per_row) / 2 + s.number - 1
from zone
where zone.id = s.ticket_type_id;

alter table seats
    alter column x set not null,
    alter column y set not null,
    add check (x >= 0 and y >= 0);

-- Saving a drawing moves and renumbers many seats in one go. The rules
-- below must hold when it is done, not after every single row.
alter table seats drop constraint seats_ticket_type_id_row_number_key;
alter table seats
    add constraint seats_label unique (ticket_type_id, row, number) deferrable initially deferred,
    add constraint seats_place unique (event_id, x, y) deferrable initially deferred;

-- Whether a ticket type is sold by seat is now a plain fact, not a size.
alter table ticket_types add column seated boolean not null default false;
update ticket_types set seated = seat_rows > 0;
alter table ticket_types drop column seat_rows, drop column seats_per_row;
