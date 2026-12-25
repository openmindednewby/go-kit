// Package outbox saves work in the caller's transaction and hands each due message to one worker at a time.
package outbox

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/tenant"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

var (
	// ErrLost reports a message this worker no longer holds: taken again by another worker, finished or put back.
	ErrLost = errors.New("outbox: message is no longer held by this worker")

	errTakeOptions = errors.New("outbox: take needs a limit and a hold above zero")
)

// Draft is a message to add; Payload is stored as JSON and a zero Due means now.
type Draft struct {
	Topic   string
	Payload any
	Due     time.Time
}

// Message is a taken message; Attempt counts how often it was taken, this time included.
type Message struct {
	ID      int64
	Tenant  tenant.Scope
	Topic   string
	Payload json.RawMessage
	Attempt int
}

// TakeOptions names the topic, the most messages to take, and how long they stay hidden from other takers.
type TakeOptions struct {
	Topic string
	Limit int
	Hold  time.Duration
}

// Migrations returns the goose SQL migration for the platform.outbox_messages table.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Add stores the draft in the caller's transaction tx; nothing is stored unless the caller commits.
func Add(ctx context.Context, tx pg.Tx, scope tenant.Scope, d Draft) error {
	if scope.ID() == "" {
		return tenant.ErrMissing
	}
	payload, err := json.Marshal(d.Payload)
	if err != nil {
		return fmt.Errorf("outbox: payload for %s: %w", d.Topic, err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO platform.outbox_messages (tenant_id, topic, payload, due_at) VALUES ($1, $2, $3, COALESCE($4, now()))",
		scope.ID(), d.Topic, string(payload), dueOrNull(d.Due)); err != nil {
		return fmt.Errorf("outbox: add to %s: %w", d.Topic, err)
	}
	return nil
}

// Take claims due messages of every tenant, oldest due first, skipping rows another taker holds.
// A message neither finished nor put back within Hold is due again, so its work can run more than once.
// Commit Take before the work starts: a rollback returns the messages to every taker, and Hold counts from the start of the transaction.
func Take(ctx context.Context, db pg.Tx, o TakeOptions) ([]Message, error) {
	if o.Limit < 1 || o.Hold <= 0 {
		return nil, errTakeOptions
	}
	rows, err := db.Query(ctx, `WITH due AS MATERIALIZED (
			SELECT id, due_at FROM platform.outbox_messages WHERE topic = $1 AND due_at <= now()
			ORDER BY due_at, id LIMIT $2 FOR UPDATE SKIP LOCKED
		), taken AS (
			UPDATE platform.outbox_messages m SET due_at = now() + make_interval(secs => $3), attempts = m.attempts + 1, taken_at = now()
			FROM due WHERE m.id = due.id RETURNING m.id, m.tenant_id, m.topic, m.payload, m.attempts, due.due_at AS was_due
		) SELECT id, tenant_id, topic, payload, attempts FROM taken ORDER BY was_due, id`, o.Topic, o.Limit, o.Hold.Seconds())
	if err != nil {
		return nil, fmt.Errorf("outbox: take from %s: %w", o.Topic, err)
	}
	defer rows.Close()
	var taken []Message
	for rows.Next() {
		var m Message
		var tenantID string
		var payload []byte
		if err := rows.Scan(&m.ID, &tenantID, &m.Topic, &payload, &m.Attempt); err != nil {
			return nil, fmt.Errorf("outbox: read message from %s: %w", o.Topic, err)
		}
		m.Tenant, m.Payload = tenant.NewScope(tenantID), payload
		taken = append(taken, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("outbox: take from %s: %w", o.Topic, err)
	}
	return taken, nil
}

// Finish removes a taken message; pass the caller's transaction to commit it together with the work's result.
func Finish(ctx context.Context, db pg.Tx, m Message) error {
	tag, err := db.Exec(ctx, "DELETE FROM platform.outbox_messages WHERE id = $1 AND tenant_id = $2 AND attempts = $3 AND taken_at IS NOT NULL",
		m.ID, m.Tenant.ID(), m.Attempt)
	if err != nil {
		return fmt.Errorf("outbox: finish %d: %w", m.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLost
	}
	return nil
}

// PutBack releases a taken message and makes it due at due; a zero due means now.
func PutBack(ctx context.Context, db pg.Tx, m Message, due time.Time) error {
	tag, err := db.Exec(ctx, "UPDATE platform.outbox_messages SET due_at = COALESCE($4, now()), taken_at = NULL "+
		"WHERE id = $1 AND tenant_id = $2 AND attempts = $3 AND taken_at IS NOT NULL", m.ID, m.Tenant.ID(), m.Attempt, dueOrNull(due))
	if err != nil {
		return fmt.Errorf("outbox: put back %d: %w", m.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrLost
	}
	return nil
}

func dueOrNull(due time.Time) *time.Time {
	if due.IsZero() {
		return nil
	}
	return &due
}
