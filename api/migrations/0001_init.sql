-- Money is a whole number of kopecks everywhere. Time is timestamptz.
-- Ids are UUIDv7 made by the server: they sort by creation time.

-- ── People ────────────────────────────────────────────────────────────────

create table users (
    id            uuid primary key,
    email         text not null,
    name          text not null,
    password_hash text not null,
    platform_role text check (platform_role in ('admin', 'support')),
    disabled_at   timestamptz,
    created_at    timestamptz not null default now()
);
create unique index users_email on users (lower(email));

-- The cookie holds a random token; the table holds only its SHA-256, so a
-- stolen copy of the database does not let anybody in.
create table sessions (
    id         uuid primary key,
    token_hash bytea not null unique,
    user_id    uuid not null references users on delete cascade,
    ip         text not null default '',
    user_agent text not null default '',
    created_at timestamptz not null default now(),
    expires_at timestamptz not null
);
create index sessions_user on sessions (user_id);

-- ── Organizers: the tenants ───────────────────────────────────────────────

create table organizers (
    id            uuid primary key,
    slug          text not null unique check (slug ~ '^[a-z0-9]([a-z0-9-]{1,30}[a-z0-9])$'),
    name          text not null,
    description   text not null default '',
    contact_email text not null,
    accent        text not null default '#d9480f',
    status        text not null default 'pending' check (status in ('pending', 'active', 'blocked')),
    fee_bps       int  not null check (fee_bps between 0 and 3000),
    iban          text not null default '',
    created_at    timestamptz not null default now()
);

create table memberships (
    organizer_id uuid not null references organizers on delete cascade,
    user_id      uuid not null references users on delete cascade,
    role         text not null check (role in ('owner', 'manager', 'checker')),
    created_at   timestamptz not null default now(),
    primary key (organizer_id, user_id)
);
create index memberships_user on memberships (user_id);

create table invites (
    id           uuid primary key,
    organizer_id uuid not null references organizers on delete cascade,
    email        text not null,
    role         text not null check (role in ('manager', 'checker')),
    token_hash   bytea not null unique,
    invited_by   uuid not null references users,
    expires_at   timestamptz not null,
    accepted_at  timestamptz,
    created_at   timestamptz not null default now()
);

-- An organizer's own domain. It works only after the DNS record is seen.
create table domains (
    id           uuid primary key,
    organizer_id uuid not null references organizers on delete cascade,
    hostname     text not null unique check (hostname = lower(hostname)),
    token        text not null,
    status       text not null default 'pending' check (status in ('pending', 'verified')),
    last_error   text not null default '',
    checked_at   timestamptz,
    verified_at  timestamptz,
    created_at   timestamptz not null default now()
);

-- ── Catalogue ─────────────────────────────────────────────────────────────

create table events (
    id           uuid primary key,
    organizer_id uuid not null references organizers on delete cascade,
    slug         text not null check (slug ~ '^[a-z0-9][a-z0-9-]{1,60}$'),
    title        text not null,
    summary      text not null default '',
    description  text not null default '',
    category     text not null default 'other',
    venue        text not null default '',
    city         text not null default '',
    starts_at    timestamptz not null,
    ends_at      timestamptz,
    cover        text not null default '',
    status       text not null default 'draft' check (status in ('draft', 'published', 'cancelled')),
    created_at   timestamptz not null default now(),
    unique (organizer_id, slug)
);
create index events_public on events (starts_at) where status = 'published';

-- sold and held are counters, not sums over orders: one UPDATE with a
-- condition sells the last ticket to one buyer only, whatever the load.
create table ticket_types (
    id           uuid primary key,
    organizer_id uuid not null references organizers on delete cascade,
    event_id     uuid not null references events on delete cascade,
    name         text not null,
    description  text not null default '',
    price        int  not null check (price >= 0),
    capacity     int  not null check (capacity >= 0),
    sold         int  not null default 0 check (sold >= 0),
    held         int  not null default 0 check (held >= 0),
    max_per_order int not null default 10 check (max_per_order between 1 and 50),
    sales_end    timestamptz,
    position     int  not null default 0,
    check (sold + held <= capacity)
);
create index ticket_types_event on ticket_types (event_id);

create table promo_codes (
    id           uuid primary key,
    organizer_id uuid not null references organizers on delete cascade,
    code         text not null check (code = upper(code)),
    percent      int  not null check (percent between 1 and 100),
    max_uses     int  check (max_uses > 0),
    used         int  not null default 0,
    expires_at   timestamptz,
    created_at   timestamptz not null default now(),
    unique (organizer_id, code),
    check (max_uses is null or used <= max_uses)
);

-- ── Orders ────────────────────────────────────────────────────────────────

create table orders (
    id           uuid primary key,
    organizer_id uuid not null references organizers,
    event_id     uuid not null references events,
    number       text not null unique,
    status       text not null default 'pending'
                 check (status in ('pending', 'paid', 'expired', 'cancelled', 'refunded')),
    buyer_email  text not null,
    buyer_name   text not null,
    subtotal     int  not null check (subtotal >= 0),
    discount     int  not null default 0 check (discount >= 0),
    total        int  not null check (total >= 0),
    fee          int  not null default 0 check (fee >= 0),
    promo_code_id uuid references promo_codes,
    expires_at   timestamptz not null,
    paid_at      timestamptz,
    created_at   timestamptz not null default now(),
    check (total = subtotal - discount)
);
create index orders_org on orders (organizer_id, created_at desc);
create index orders_to_expire on orders (expires_at) where status = 'pending';

create table order_items (
    id             uuid primary key,
    organizer_id   uuid not null references organizers,
    order_id       uuid not null references orders on delete cascade,
    ticket_type_id uuid not null references ticket_types,
    name           text not null,
    unit_price     int  not null,
    quantity       int  not null check (quantity > 0)
);
create index order_items_order on order_items (order_id);

-- ── Payments ──────────────────────────────────────────────────────────────

create table payments (
    id             uuid primary key,
    organizer_id   uuid not null references organizers,
    order_id       uuid not null references orders,
    provider       text not null,
    provider_ref   text not null default '',
    status         text not null default 'created'
                   check (status in ('created', 'succeeded', 'failed', 'refunded')),
    amount         int  not null check (amount > 0),
    checkout_url   text not null default '',
    failure_reason text not null default '',
    created_at     timestamptz not null default now(),
    updated_at     timestamptz not null default now()
);
create index payments_order on payments (order_id);
create unique index payments_ref on payments (provider, provider_ref) where provider_ref <> '';

create table refunds (
    id           uuid primary key,
    organizer_id uuid not null references organizers,
    payment_id   uuid not null references payments,
    amount       int  not null check (amount > 0),
    status       text not null default 'pending' check (status in ('pending', 'succeeded', 'failed')),
    reason       text not null default '',
    provider_ref text not null default '',
    created_by   uuid references users,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now()
);
create unique index refunds_one_live on refunds (payment_id) where status in ('pending', 'succeeded');

-- Everything a provider sends is written down first and processed after.
-- The unique pair makes a repeated delivery harmless.
create table webhook_events (
    id           uuid primary key,
    provider     text not null,
    event_id     text not null,
    kind         text not null default '',
    payload      jsonb not null,
    received_at  timestamptz not null default now(),
    processed_at timestamptz,
    error        text not null default '',
    unique (provider, event_id)
);

-- ── Tickets ───────────────────────────────────────────────────────────────

create table tickets (
    id             uuid primary key,
    organizer_id   uuid not null references organizers,
    order_id       uuid not null references orders,
    event_id       uuid not null references events,
    ticket_type_id uuid not null references ticket_types,
    code           text not null unique,
    type_name      text not null,
    status         text not null default 'valid' check (status in ('valid', 'used', 'void')),
    used_at        timestamptz,
    used_by        uuid references users,
    created_at     timestamptz not null default now()
);
create index tickets_order on tickets (order_id);
create index tickets_event on tickets (event_id);

-- ── Ledger: double entry ──────────────────────────────────────────────────
-- Every movement of money is an entry with lines that sum to zero.
-- A positive line is a debit, a negative one a credit.

create table ledger_accounts (
    id           uuid primary key,
    kind         text not null check (kind in ('provider', 'organizer', 'revenue', 'payouts')),
    organizer_id uuid references organizers
);
create unique index ledger_accounts_one on ledger_accounts (kind, coalesce(organizer_id, '00000000-0000-0000-0000-000000000000'));

create table ledger_entries (
    id         uuid primary key,
    kind       text not null,
    ref_id     uuid not null,
    memo       text not null default '',
    created_at timestamptz not null default now(),
    unique (kind, ref_id) -- the same sale can never be booked twice
);

create table ledger_lines (
    entry_id   uuid not null references ledger_entries,
    account_id uuid not null references ledger_accounts,
    amount     bigint not null check (amount <> 0),
    primary key (entry_id, account_id)
);
create index ledger_lines_account on ledger_lines (account_id);

create function ledger_balanced() returns trigger language plpgsql as $$
begin
    if (select coalesce(sum(amount), 0) from ledger_lines where entry_id = new.entry_id) <> 0 then
        raise exception 'ledger entry % does not sum to zero', new.entry_id;
    end if;
    return null;
end $$;
-- Deferred: checked once, when the transaction commits.
create constraint trigger ledger_balanced after insert on ledger_lines
    deferrable initially deferred for each row execute function ledger_balanced();

create table payouts (
    id           uuid primary key,
    organizer_id uuid not null references organizers,
    amount       int  not null check (amount > 0),
    iban         text not null,
    status       text not null default 'requested' check (status in ('requested', 'paid', 'rejected')),
    note         text not null default '',
    requested_by uuid not null references users,
    decided_by   uuid references users,
    created_at   timestamptz not null default now(),
    decided_at   timestamptz
);
create index payouts_org on payouts (organizer_id, created_at desc);

-- ── Background work and letters ───────────────────────────────────────────

create table jobs (
    id          uuid primary key,
    kind        text not null,
    payload     jsonb not null default '{}',
    run_at      timestamptz not null default now(),
    attempts    int not null default 0,
    last_error  text not null default '',
    done_at     timestamptz,
    failed_at   timestamptz,
    created_at  timestamptz not null default now()
);
create index jobs_ready on jobs (run_at) where done_at is null and failed_at is null;

create table emails (
    id         uuid primary key,
    recipient  text not null,
    subject    text not null,
    body       text not null,
    sent_at    timestamptz,
    error      text not null default '',
    created_at timestamptz not null default now()
);

-- ── Audit ─────────────────────────────────────────────────────────────────

create table audit_log (
    id           bigint generated always as identity primary key,
    at           timestamptz not null default now(),
    actor_id     uuid,
    actor_email  text not null default '',
    organizer_id uuid,
    action       text not null,
    target       text not null default '',
    details      jsonb not null default '{}',
    ip           text not null default ''
);
create index audit_org on audit_log (organizer_id, id desc);

-- History is written once. Nobody, the server included, can edit it.
create function forbid_change() returns trigger language plpgsql as $$
begin
    raise exception '% is append-only', tg_table_name;
end $$;
create trigger audit_append_only   before update or delete on audit_log      for each row execute function forbid_change();
create trigger entries_append_only before update or delete on ledger_entries for each row execute function forbid_change();
create trigger lines_append_only   before update or delete on ledger_lines   for each row execute function forbid_change();

-- ── Row level security ────────────────────────────────────────────────────
-- A transaction says who it works for (see internal/platform/db). Without
-- that, or with another organizer's id, these tables look empty.

create function app_can_see(organizer uuid) returns boolean language sql stable as $$
    select current_setting('app.scope', true) = 'system'
        or (current_setting('app.scope', true) = 'tenant'
            and organizer::text = current_setting('app.org', true))
$$;

do $$
declare t text;
begin
    foreach t in array array['events', 'ticket_types', 'promo_codes', 'orders', 'order_items',
                             'payments', 'refunds', 'tickets', 'domains', 'invites', 'payouts']
    loop
        execute format('alter table %I enable row level security', t);
        execute format('alter table %I force row level security', t); -- the owner obeys too
        execute format('create policy tenant on %I using (app_can_see(organizer_id)) with check (app_can_see(organizer_id))', t);
    end loop;
end $$;
