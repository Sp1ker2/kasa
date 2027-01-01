// Package mail writes every letter to the database first and sends it from
// a background job. A mail server that is down delays a letter and never
// fails a purchase. Without SMTP_ADDR letters are only stored: the
// platform's admin shows them, which is enough for development and tests.
package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/smtp"
	"strings"
	"time"

	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/jobs"
	"kasa/api/internal/platform/web"
)

const jobKind = "mail.send"

type Mailer struct {
	queue *jobs.Queue
	addr  string // host:port of the SMTP server, may be empty
	from  string
}

func New(queue *jobs.Queue, smtpAddr, from string) *Mailer {
	m := &Mailer{queue: queue, addr: smtpAddr, from: from}
	queue.Register(jobKind, m.deliver)
	return m
}

// Send stores a letter and schedules its delivery, inside the caller's transaction.
func (m *Mailer) Send(ctx context.Context, tx db.Tx, to, subject, body string) error {
	id := web.NewID()
	if _, err := tx.Exec(ctx, `insert into emails (id, recipient, subject, body) values ($1, $2, $3, $4)`,
		id, to, subject, body); err != nil {
		return err
	}
	return m.queue.Add(ctx, tx, jobKind, map[string]string{"id": id}, time.Now())
}

func (m *Mailer) deliver(ctx context.Context, tx db.Tx, payload json.RawMessage) error {
	var p struct{ ID string }
	if err := json.Unmarshal(payload, &p); err != nil {
		return err
	}
	var to, subject, body string
	err := tx.QueryRow(ctx, `select recipient, subject, body from emails where id = $1 and sent_at is null for update`, p.ID).
		Scan(&to, &subject, &body)
	if db.NotFound(err) {
		return nil // already sent
	}
	if err != nil {
		return err
	}
	if m.addr != "" {
		if err := smtp.SendMail(m.addr, nil, address(m.from), []string{to}, message(m.from, to, subject, body)); err != nil {
			return fmt.Errorf("smtp: %w", err)
		}
	}
	_, err = tx.Exec(ctx, `update emails set sent_at = now() where id = $1`, p.ID)
	return err
}

func message(from, to, subject, body string) []byte {
	clean := func(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\n", clean(from), clean(to), mime.QEncoding.Encode("utf-8", clean(subject)))
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n")
	b.WriteString(strings.ReplaceAll(body, "\n", "\r\n"))
	return []byte(b.String())
}

// address takes "Name <a@b>" and returns "a@b".
func address(from string) string {
	if i, j := strings.LastIndex(from, "<"), strings.LastIndex(from, ">"); i >= 0 && j > i {
		return from[i+1 : j]
	}
	return from
}

type Email struct {
	ID        string     `db:"id" json:"id"`
	Recipient string     `db:"recipient" json:"recipient"`
	Subject   string     `db:"subject" json:"subject"`
	Body      string     `db:"body" json:"body"`
	SentAt    *time.Time `db:"sent_at" json:"sent_at"`
	CreatedAt time.Time  `db:"created_at" json:"created_at"`
}

func List(ctx context.Context, tx db.Tx, limit, offset int) ([]Email, error) {
	return db.All[Email](ctx, tx, `select id, recipient, subject, body, sent_at, created_at
		from emails order by created_at desc limit $1 offset $2`, limit, offset)
}
