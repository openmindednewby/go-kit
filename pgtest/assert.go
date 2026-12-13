package pgtest

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
)

const seqScanNode = `"Node Type": "Seq Scan"`

type statement struct {
	sql  string
	args []any
}

type recorder struct {
	mu   sync.Mutex
	on   bool
	seen []statement
}

func (r *recorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.on && !isTxControl(data.SQL) {
		r.seen = append(r.seen, statement{sql: data.SQL, args: data.Args})
	}
	return ctx
}

func (r *recorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (r *recorder) capture(fn func()) []statement {
	r.mu.Lock()
	r.on, r.seen = true, nil
	r.mu.Unlock()
	fn()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on = false
	return r.seen
}

func isTxControl(sql string) bool {
	words := strings.Fields(sql)
	if len(words) == 0 {
		return false
	}
	switch strings.ToLower(words[0]) {
	case "begin", "commit", "rollback", "savepoint", "release":
		return true
	}
	return false
}

func (d *DB) AssertQueryCount(t testing.TB, want int, fn func()) {
	t.Helper()
	seen := d.trace.capture(fn)
	if len(seen) != want {
		t.Errorf("pgtest: %d queries on the app pool, want %d: %v", len(seen), want, sqlOf(seen))
	}
}

func (d *DB) AssertPlan(t testing.TB, fn func()) {
	t.Helper()
	reads := 0
	for _, s := range d.trace.capture(fn) {
		if !isRead(s.sql) {
			continue
		}
		reads++
		var plan string
		if err := d.admin.QueryRow(context.Background(), "EXPLAIN (FORMAT JSON) "+s.sql, s.args...).Scan(&plan); err != nil {
			t.Errorf("pgtest: explain %q: %v", s.sql, err)
			continue
		}
		if strings.Contains(plan, seqScanNode) {
			t.Errorf("pgtest: plan for %q has a Seq Scan:\n%s", s.sql, plan)
		}
	}
	if reads == 0 {
		t.Error("pgtest: AssertPlan saw no read query on the app pool")
	}
}

func isRead(sql string) bool {
	words := strings.Fields(sql)
	return len(words) > 0 && (strings.EqualFold(words[0], "select") || strings.EqualFold(words[0], "with"))
}

func sqlOf(seen []statement) []string {
	out := make([]string, 0, len(seen))
	for _, s := range seen {
		out = append(out, s.sql)
	}
	return out
}
