// Package audit writes down who did what: every change made through a
// cabinet or the platform's admin. The table is append-only in the database.
package audit

import (
	"context"
	"encoding/json"
	"time"

	"kasa/api/internal/platform/db"
)

// Actor is the person behind a request.
type Actor struct {
	UserID string
	Email  string
	IP     string
}

// Write adds a record inside the caller's transaction, so a change and its
// record are saved together or not at all.
func Write(ctx context.Context, tx db.Tx, who Actor, organizerID, action, target string, details any) error {
	if details == nil {
		details = map[string]any{}
	}
	body, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into audit_log (actor_id, actor_email, organizer_id, action, target, details, ip)
		values (nullif($1, '')::uuid, $2, nullif($3, '')::uuid, $4, $5, $6, $7)`,
		who.UserID, who.Email, organizerID, action, target, body, who.IP)
	return err
}

type Record struct {
	ID          int64           `db:"id" json:"id"`
	At          time.Time       `db:"at" json:"at"`
	ActorEmail  string          `db:"actor_email" json:"actor_email"`
	OrganizerID *string         `db:"organizer_id" json:"organizer_id"`
	Action      string          `db:"action" json:"action"`
	Target      string          `db:"target" json:"target"`
	Details     json.RawMessage `db:"details" json:"details"`
	IP          string          `db:"ip" json:"ip"`
}

// List returns the newest records; organizerID narrows it to one organizer.
func List(ctx context.Context, tx db.Tx, organizerID string, limit, offset int) ([]Record, error) {
	return db.All[Record](ctx, tx, `select id, at, actor_email, organizer_id, action, target, details, ip
		from audit_log where ($1 = '' or organizer_id = nullif($1, '')::uuid)
		order by id desc limit $2 offset $3`, organizerID, limit, offset)
}
