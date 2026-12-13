package ledger_test

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/openmindednewby/go-kit/ledger"
	"pgregory.net/rapid"
)

var propAccounts = []string{"user:1", "user:2", "user:3"}

type ledgerModel struct {
	s     *ledger.State
	holds []string
	keys  []string
	seq   int
}

func (m *ledgerModel) next(prefix string) string {
	m.seq++
	return fmt.Sprintf("%s%d", prefix, m.seq)
}

func (m *ledgerModel) post(rt *rapid.T) {
	from := rapid.SampledFrom(append([]string{world}, propAccounts...)).Draw(rt, "from")
	to := rapid.SampledFrom(propAccounts).Draw(rt, "to")
	amount := rapid.Int64Range(1, 1000).Draw(rt, "amount")
	j, err := ledger.NewJournal(m.next("p"), entry(from, "EUR", -amount), entry(to, "EUR", amount))
	if err != nil {
		rt.Fatalf("NewJournal: %v", err)
	}
	if err := m.s.Post(j); err == nil {
		m.keys = append(m.keys, j.Key)
		replayBefore := m.s.Balance(to, "EUR").Total.String()
		if err := m.s.Post(j); err != nil || m.s.Balance(to, "EUR").Total.String() != replayBefore {
			rt.Fatalf("replayed key %s changed state (err %v)", j.Key, err)
		}
	}
}

func (m *ledgerModel) hold(rt *rapid.T) {
	id := m.next("h")
	account := rapid.SampledFrom(propAccounts).Draw(rt, "account")
	if m.s.Hold(id, account, "EUR", ledger.BookDemo, big.NewInt(rapid.Int64Range(1, 500).Draw(rt, "amount"))) == nil {
		m.holds = append(m.holds, id)
	}
}

func (m *ledgerModel) settle(rt *rapid.T) {
	if len(m.holds) == 0 {
		rt.Skip("no open hold")
	}
	i := rapid.IntRange(0, len(m.holds)-1).Draw(rt, "hold")
	id := m.holds[i]
	m.holds = append(m.holds[:i], m.holds[i+1:]...)
	if rapid.Bool().Draw(rt, "capture") {
		_ = m.s.Capture(id, rapid.SampledFrom(propAccounts).Draw(rt, "to"))
		return
	}
	_ = m.s.Release(id)
}

func (m *ledgerModel) reverse(rt *rapid.T) {
	if len(m.keys) == 0 {
		rt.Skip("no journal")
	}
	key := rapid.SampledFrom(m.keys).Draw(rt, "key")
	before := m.totals()
	if err := m.s.Reverse(key); err != nil {
		return
	}
	if err := m.s.Reverse(key); err != nil {
		return
	}
	if after := m.totals(); fmt.Sprint(after) != fmt.Sprint(before) {
		rt.Fatalf("reverse twice of %s: totals %v, want %v", key, after, before)
	}
}

func (m *ledgerModel) totals() map[string]string {
	out := map[string]string{}
	for _, a := range propAccounts {
		out[a] = m.s.Balance(a, "EUR").Total.String()
	}
	return out
}

func (m *ledgerModel) check(rt *rapid.T) {
	sums := map[string]*big.Int{}
	for _, j := range m.s.Journals() {
		perAsset := map[string]*big.Int{}
		for _, e := range j.Entries {
			add(perAsset, e.Asset, e.Amount)
			add(sums, e.Account, e.Amount)
		}
		for asset, v := range perAsset {
			if v.Sign() != 0 {
				rt.Fatalf("journal %s asset %s sums to %v", j.Key, asset, v)
			}
		}
	}
	for _, a := range propAccounts {
		b := m.s.Balance(a, "EUR")
		if b.Total.Cmp(orZero(sums[a])) != 0 {
			rt.Fatalf("%s balance %v != sum of entries %v", a, b.Total, sums[a])
		}
		if new(big.Int).Sub(b.Total, b.Held).Sign() < 0 {
			rt.Fatalf("%s available %v - %v < 0", a, b.Total, b.Held)
		}
	}
}

func add(m map[string]*big.Int, k string, v *big.Int) {
	m[k] = new(big.Int).Add(orZero(m[k]), v)
}

func orZero(v *big.Int) *big.Int {
	if v == nil {
		return new(big.Int)
	}
	return v
}

func TestLedger_WithRandomSequences_KeepsInvariants(t *testing.T) {
	cfg := ledger.Config{Sources: []string{world}}

	rapid.Check(t, func(rt *rapid.T) {
		m := &ledgerModel{s: ledger.NewState(cfg)}
		seed, err := ledger.NewJournal("seed", entry(world, "EUR", -1000), entry("user:1", "EUR", 1000))
		if err != nil || m.s.Post(seed) != nil {
			rt.Fatalf("seed journal refused: %v", err)
		}
		m.keys = append(m.keys, seed.Key)
		rt.Repeat(map[string]func(*rapid.T){
			"post": m.post, "hold": m.hold, "settle": m.settle, "reverse": m.reverse, "": m.check,
		})
	})
}
