// Package db is the only door to PostgreSQL.
//
// Every query runs inside one of two kinds of transaction:
//
//	Tenant(ctx, organizerID, fn)  sees the rows of one organizer and nothing else
//	System(ctx, fn)               sees everything: webhooks, workers, the platform's admin
//
// The database itself enforces the first one with row level security, so a
// forgotten "WHERE organizer_id = ..." returns nothing instead of leaking
// somebody else's orders. A query outside both sees no tenant rows at all.
package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct{ pool *pgxpool.Pool }

// Tx is what stores receive. It is an interface so that a store never
// commits or rolls back by itself: the caller owns the transaction.
type Tx = pgx.Tx

func Open(ctx context.Context, url string) (*DB, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database is not reachable: %w", err)
	}
	return &DB{pool: pool}, nil
}

func (d *DB) Close()                         { d.pool.Close() }
func (d *DB) Ping(ctx context.Context) error { return d.pool.Ping(ctx) }

// Tenant runs fn in a transaction that sees one organizer's rows only.
func (d *DB) Tenant(ctx context.Context, organizerID string, fn func(Tx) error) error {
	if organizerID == "" {
		return errors.New("db: empty organizer")
	}
	return d.run(ctx, "tenant", organizerID, fn)
}

// System runs fn in a transaction that sees the rows of every organizer.
// Callers: the platform's admin, webhooks, background jobs, the public
// catalogue. Code that serves one organizer's cabinet must use Tenant.
func (d *DB) System(ctx context.Context, fn func(Tx) error) error {
	return d.run(ctx, "system", "", fn)
}

func (d *DB) run(ctx context.Context, scope, organizerID string, fn func(Tx) error) error {
	// A transaction that lost a race for a row (serialization or deadlock)
	// did nothing wrong and is simply tried again.
	for attempt := 0; ; attempt++ {
		err := d.once(ctx, scope, organizerID, fn)
		if err == nil || attempt == 3 || !retryable(err) {
			return err
		}
	}
}

func (d *DB) once(ctx context.Context, scope, organizerID string, fn func(Tx) error) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // does nothing after a commit
	if _, err := tx.Exec(ctx,
		"select set_config('app.scope', $1, true), set_config('app.org', $2, true)",
		scope, organizerID); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func retryable(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01")
}

// IsUnique tells that an insert broke a unique constraint, and which one.
func IsUnique(err error) (constraint string, ok bool) {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return pg.ConstraintName, true
	}
	return "", false
}

// NotFound tells that a query for one row found none.
func NotFound(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// All reads every row of a query into structs by column name.
func All[T any](ctx context.Context, tx Tx, sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[T])
	if list == nil {
		list = []T{} // an empty list is "[]" in JSON, never "null"
	}
	return list, err
}

// One reads exactly one row into a struct; pgx.ErrNoRows if there is none.
func One[T any](ctx context.Context, tx Tx, sql string, args ...any) (T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		var zero T
		return zero, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[T])
}
