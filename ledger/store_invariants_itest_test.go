package ledger_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"github.com/openmindednewby/go-kit/pgtest"
	"pgregory.net/rapid"
)

type storeModel struct {
	t     *testing.T
	db    *pgtest.DB
	s     *ledger.Store
	run   string
	holds   []string
	seq     int
	settled []settled
}

type settled struct {
	key   string
	steps []ledger.Step
}

func (m *storeModel) next(prefix string) string {
	m.seq++
	return fmt.Sprintf("%s:%s%d", m.run, prefix, m.seq)
}

func (m *storeModel) account(rt *rapid.T, label string) string {
	return m.run + ":" + rapid.SampledFrom(propAccounts).Draw(rt, label)
}

func (m *storeModel) hold(rt *rapid.T) {
	id := m.next("h")
	amount := big.NewInt(rapid.Int64Range(1, 500).Draw(rt, "amount"))
	if m.s.Hold(context.Background(), id, m.account(rt, "account"), "EUR", ledger.BookDemo, amount) == nil {
		m.holds = append(m.holds, id)
	}
}

func (m *storeModel) capture(rt *rapid.T) {
	if len(m.holds) == 0 {
		rt.Skip("no hold")
	}
	id := rapid.SampledFrom(m.holds).Draw(rt, "hold")
	amount := big.NewInt(rapid.Int64Range(1, 600).Draw(rt, "amount"))
	_ = m.s.Capture(context.Background(), m.next("c"), id, m.account(rt, "to"), amount)
}

func (m *storeModel) release(rt *rapid.T) {
	if len(m.holds) == 0 {
		rt.Skip("no hold")
	}
	_ = m.s.Release(context.Background(), rapid.SampledFrom(m.holds).Draw(rt, "hold"))
}

func (m *storeModel) settle(rt *rapid.T) {
	if len(m.holds) == 0 {
		rt.Skip("no hold")
	}
	amount := rapid.Int64Range(1, 300).Draw(rt, "fee")
	fee, err := ledger.NewJournal(m.next("f"), entry(m.account(rt, "payer"), "EUR", -amount), entry(m.account(rt, "payee"), "EUR", amount))
	if err != nil {
		rt.Fatalf("fee journal: %v", err)
	}
	steps := []ledger.Step{
		ledger.CaptureStep(m.next("c"), rapid.SampledFrom(m.holds).Draw(rt, "captured"), m.account(rt, "to"), big.NewInt(rapid.Int64Range(1, 600).Draw(rt, "amount"))),
		ledger.PostStep(fee),
		ledger.ReleaseStep(rapid.SampledFrom(m.holds).Draw(rt, "released")),
	}
	key := m.next("s")
	before := m.db.Count(m.t, "SELECT count(*) FROM ledger.journals")
	if err := m.s.Settle(context.Background(), key, steps); err != nil {
		if after := m.db.Count(m.t, "SELECT count(*) FROM ledger.journals"); after != before {
			rt.Fatalf("failed settle %v left %d journals behind; want all rolled back", err, after-before)
		}
		return
	}
	m.settled = append(m.settled, settled{key: key, steps: steps})
}

func (m *storeModel) replay(rt *rapid.T) {
	if len(m.settled) == 0 {
		rt.Skip("no settle")
	}
	done := rapid.SampledFrom(m.settled).Draw(rt, "settled")
	before := m.db.Count(m.t, "SELECT count(*) FROM ledger.journals")
	err := m.s.Settle(context.Background(), done.key, done.steps)
	if after := m.db.Count(m.t, "SELECT count(*) FROM ledger.journals"); err != nil || after != before {
		rt.Fatalf("replayed settle = %v with %d new journals; want nil and 0", err, after-before)
	}
}

func (m *storeModel) check(rt *rapid.T) {
	negative := m.db.Count(m.t, "SELECT count(*) FROM ledger.holds WHERE amount - captured < 0 OR captured < 0")
	unbalanced := m.db.Count(m.t, "SELECT count(*) FROM (SELECT journal_id FROM ledger.entries GROUP BY journal_id, asset HAVING sum(amount) <> 0) u")
	if negative != 0 || unbalanced != 0 {
		rt.Fatalf("holds with negative remainder or capture over held = %d, unbalanced journals = %d; want 0, 0", negative, unbalanced)
	}
	for _, a := range propAccounts {
		available, err := m.s.Available(context.Background(), m.run+":"+a, "EUR")
		if err != nil || available.Sign() < 0 {
			rt.Fatalf("%s available %v (%v); want >= 0", a, available, err)
		}
	}
}

func TestStore_WithRandomHoldSequences_KeepsHoldInvariants(t *testing.T) {
	db := pgtest.New(t, ledger.Migrations())
	s := ledger.NewStore(db.Pool(), ledger.Config{Sources: []string{world}})
	runs := 0

	rapid.Check(t, func(rt *rapid.T) {
		runs++
		m := &storeModel{t: t, db: db, s: s, run: fmt.Sprintf("r%d", runs)}
		seed, err := ledger.NewJournal(m.next("seed"), entry(world, "EUR", -1000), entry(m.run+":user:1", "EUR", 1000))
		if err != nil || s.Post(context.Background(), seed) != nil {
			rt.Fatalf("seed journal refused: %v", err)
		}
		rt.Repeat(map[string]func(*rapid.T){
			"hold": m.hold, "capture": m.capture, "release": m.release, "settle": m.settle, "replay": m.replay, "": m.check,
		})
	})
}
