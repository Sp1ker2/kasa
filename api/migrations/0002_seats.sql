-- A hall with numbered seats.
--
-- A ticket type may have a plan: so many rows of so many seats. Then each
-- seat is a row here, and a buyer picks the very seats on a map of the
-- hall. A type without a plan is sold by count, as before.
--
-- The counters on ticket_types stay the single answer to "how many are
-- left"; for a type with a plan they move together with its seats, in the
-- same transaction.

alter table ticket_types
    add column seat_rows     int not null default 0 check (seat_rows between 0 and 40),
    add column seats_per_row int not null default 0 check (seats_per_row between 0 and 60),
    add check ((seat_rows = 0) = (seats_per_row = 0)),
    add check (seat_rows = 0 or capacity = seat_rows * seats_per_row);

create table seats (
    id             uuid primary key,
    organizer_id   uuid not null references organizers on delete cascade,
    event_id       uuid not null references events on delete cascade,
    ticket_type_id uuid not null references ticket_types on delete cascade,
    row            int  not null check (row > 0),
    number         int  not null check (number > 0),
    status         text not null default 'free' check (status in ('free', 'held', 'sold')),
    order_id       uuid references orders,
    unique (ticket_type_id, row, number),
    -- a seat that is not free always says whose it is
    check ((status = 'free') = (order_id is null))
);
create index seats_event on seats (event_id);
create index seats_order on seats (order_id) where order_id is not null;

alter table seats enable row level security;
alter table seats force row level security;
create policy tenant on seats using (app_can_see(organizer_id)) with check (app_can_see(organizer_id));

-- An order remembers which seats it asked for: a payment that comes after
-- the order has expired can take the same seats again, if they are still free.
alter table order_items add column seat_ids uuid[] not null default '{}';

-- What is printed on the ticket: "Ряд 3, місце 7". Empty for a ticket without a seat.
alter table tickets add column seat text not null default '';
