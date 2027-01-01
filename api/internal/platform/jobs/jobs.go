// Package jobs is a work queue kept in PostgreSQL.
//
// A job is added in the same transaction as the change that needs it, so
// "the order is paid" and "send the tickets" either both happen or neither:
// there is no moment when the money is taken and the letter is forgotten.
// Workers take jobs with FOR UPDATE SKIP LOCKED, so several of them never
// run the same one. A failed job is tried again later, each time waiting longer.
package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/web"
)

const maxAttempts = 8

// Handler does one job. It receives a System transaction; its changes
// commit together with the mark "done".
type Handler func(ctx context.Context, tx db.Tx, payload json.RawMessage) error

type Queue struct {
	db       *db.DB
	handlers map[string]Handler
	poke     chan struct{}
}

func New(d *db.DB) *Queue {
	return &Queue{db: d, handlers: map[string]Handler{}, poke: make(chan struct{}, 1)}
}

func (q *Queue) Register(kind string, h Handler) { q.handlers[kind] = h }

// Add schedules a job inside the caller's transaction.
func (q *Queue) Add(ctx context.Context, tx db.Tx, kind string, payload any, runAt time.Time) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into jobs (id, kind, payload, run_at) values ($1, $2, $3, $4)`,
		web.NewID(), kind, body, runAt)
	return err
}

// Poke wakes the workers up without waiting for the next tick. Call it
// after the transaction that added a job has committed.
func (q *Queue) Poke() {
	select {
	case q.poke <- struct{}{}:
	default:
	}
}

// Run works until the context ends.
func (q *Queue) Run(ctx context.Context, workers int) {
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			tick := time.NewTicker(2 * time.Second)
			defer tick.Stop()
			for {
				for q.RunOne(ctx) {
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				case <-q.poke:
				}
			}
		})
	}
	wg.Wait()
}

// RunOne takes one ready job and runs it. False means there was nothing to do.
func (q *Queue) RunOne(ctx context.Context) (worked bool) {
	err := q.db.System(ctx, func(tx db.Tx) error {
		var id, kind string
		var payload json.RawMessage
		var attempts int
		err := tx.QueryRow(ctx, `
			select id, kind, payload, attempts from jobs
			where done_at is null and failed_at is null and run_at <= now()
			order by run_at limit 1 for update skip locked`).Scan(&id, &kind, &payload, &attempts)
		if db.NotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		worked = true
		handler, known := q.handlers[kind]
		if !known {
			_, err := tx.Exec(ctx, `update jobs set failed_at = now(), last_error = 'unknown kind' where id = $1`, id)
			return err
		}
		// A savepoint: if the handler fails, its half-done changes go away
		// but the note about the failure stays.
		jobErr := func() error {
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			if err := handler(ctx, sp, payload); err != nil {
				sp.Rollback(ctx)
				return err
			}
			return sp.Commit(ctx)
		}()
		if jobErr == nil {
			_, err := tx.Exec(ctx, `update jobs set done_at = now(), attempts = attempts + 1 where id = $1`, id)
			return err
		}
		attempts++
		slog.Warn("job failed", "kind", kind, "id", id, "attempt", attempts, "err", jobErr)
		if attempts >= maxAttempts {
			_, err := tx.Exec(ctx, `update jobs set failed_at = now(), attempts = $2, last_error = $3 where id = $1`,
				id, attempts, jobErr.Error())
			return err
		}
		_, err = tx.Exec(ctx, `update jobs set run_at = now() + $2::interval, attempts = $3, last_error = $4 where id = $1`,
			id, fmt.Sprintf("%d seconds", Backoff(attempts)), attempts, jobErr.Error())
		return err
	})
	if err != nil && ctx.Err() == nil {
		slog.Error("job queue", "err", err)
		return false
	}
	return worked
}

// Backoff is how many seconds to wait before the next try: 5, 20, 80 …
// up to an hour.
func Backoff(attempt int) int {
	seconds := 5
	for i := 1; i < attempt; i++ {
		seconds *= 4
		if seconds >= 3600 {
			return 3600
		}
	}
	return seconds
}

// Job is a row for the platform's admin.
type Job struct {
	ID        string          `db:"id" json:"id"`
	Kind      string          `db:"kind" json:"kind"`
	Payload   json.RawMessage `db:"payload" json:"payload"`
	RunAt     time.Time       `db:"run_at" json:"run_at"`
	Attempts  int             `db:"attempts" json:"attempts"`
	LastError string          `db:"last_error" json:"last_error"`
	DoneAt    *time.Time      `db:"done_at" json:"done_at"`
	FailedAt  *time.Time      `db:"failed_at" json:"failed_at"`
	CreatedAt time.Time       `db:"created_at" json:"created_at"`
}

func List(ctx context.Context, tx db.Tx, limit, offset int) ([]Job, error) {
	return db.All[Job](ctx, tx, `select id, kind, payload, run_at, attempts, last_error, done_at, failed_at, created_at
		from jobs order by created_at desc limit $1 offset $2`, limit, offset)
}

// Retry gives a failed job another round of attempts.
func Retry(ctx context.Context, tx db.Tx, id string) error {
	tag, err := tx.Exec(ctx, `update jobs set failed_at = null, attempts = 0, run_at = now()
		where id = $1 and failed_at is not null`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return web.ErrNotFound
	}
	return err
}
