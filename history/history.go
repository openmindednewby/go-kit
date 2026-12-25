// Package history keeps an append-only record of who changed what and when.
package history

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"time"

	"github.com/openmindednewby/go-kit/pg"
	"github.com/openmindednewby/go-kit/tenant"
)

const (
	defaultLimit = 100
	jsonNull     = "null"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Subject names the record a change belongs to.
type Subject struct {
	Type string
	ID   string
}

// Change is one line to append; Old and New are stored as JSON, nil means no value.
type Change struct {
	Subject Subject
	Action  string
	Actor   string
	Old     any
	New     any
}

// Entry is one stored line; Old and New are nil when the change had no such value.
type Entry struct {
	ID      int64
	Subject Subject
	Action  string
	Actor   string
	At      time.Time
	Old     json.RawMessage
	New     json.RawMessage
}

// Query reads one subject; a Limit below 1 means 100, and Before is the ID of the last entry of the page above.
type Query struct {
	Subject Subject
	Limit   int
	Before  int64
}

// Migrations returns the goose SQL migration for platform.history_entries, whose trigger refuses update, delete and truncate.
// The table owner can disable that trigger, so the app must not connect as the role that runs the migrations.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return nil
	}
	return sub
}

// Append stores the change in the caller's transaction tx at database time; an error must roll that transaction back.
func Append(ctx context.Context, tx pg.Tx, scope tenant.Scope, c Change) error {
	if scope.ID() == "" {
		return tenant.ErrMissing
	}
	before, err := jsonOrNull(c.Old)
	if err != nil {
		return fmt.Errorf("history: old value of %s: %w", c.Action, err)
	}
	after, err := jsonOrNull(c.New)
	if err != nil {
		return fmt.Errorf("history: new value of %s: %w", c.Action, err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO platform.history_entries (tenant_id, subject_type, subject_id, action, actor, old_values, new_values) "+
		"VALUES ($1, $2, $3, $4, $5, $6, $7)", scope.ID(), c.Subject.Type, c.Subject.ID, c.Action, c.Actor, before, after); err != nil {
		return fmt.Errorf("history: append %s: %w", c.Action, err)
	}
	return nil
}

// BySubject returns the subject's entries, newest first.
func BySubject(ctx context.Context, db pg.Tx, scope tenant.Scope, q Query) ([]Entry, error) {
	if scope.ID() == "" {
		return nil, tenant.ErrMissing
	}
	limit := q.Limit
	if limit < 1 {
		limit = defaultLimit
	}
	rows, err := db.Query(ctx, "SELECT id, action, actor, occurred_at, old_values, new_values FROM platform.history_entries "+
		"WHERE tenant_id = $1 AND subject_type = $2 AND subject_id = $3 AND ($4::bigint = 0 OR id < $4) ORDER BY id DESC LIMIT $5",
		scope.ID(), q.Subject.Type, q.Subject.ID, q.Before, limit)
	if err != nil {
		return nil, fmt.Errorf("history: read %s: %w", q.Subject.Type, err)
	}
	defer rows.Close()
	var entries []Entry
	for rows.Next() {
		e := Entry{Subject: q.Subject}
		var before, after []byte
		if err := rows.Scan(&e.ID, &e.Action, &e.Actor, &e.At, &before, &after); err != nil {
			return nil, fmt.Errorf("history: read %s: %w", q.Subject.Type, err)
		}
		e.Old, e.New = before, after
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("history: read %s: %w", q.Subject.Type, err)
	}
	return entries, nil
}

func jsonOrNull(value any) (*string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	text := string(raw)
	if text == jsonNull {
		return nil, nil
	}
	return &text, nil
}
