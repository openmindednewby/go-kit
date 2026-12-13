package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"

	"github.com/openmindednewby/go-kit/pg"
)

type stepKind string

const (
	stepCapture stepKind = "capture"
	stepRelease stepKind = "release"
	stepPost    stepKind = "post"
)

var ErrInvalidSettlement = errors.New("ledger: settlement needs a key and at least one complete step")

// Step is one capture, release or journal that Settle applies with the others or not at all.
type Step struct {
	kind    stepKind
	key     string
	holdID  string
	to      string
	amount  *big.Int
	journal Journal
}

type plannedStep struct {
	step    Step
	journal Journal
}

type stepRecord struct {
	Kind    stepKind    `json:"kind"`
	Key     string      `json:"key,omitempty"`
	HoldID  string      `json:"hold,omitempty"`
	To      string      `json:"to,omitempty"`
	Amount  string      `json:"amount,omitempty"`
	Entries [][4]string `json:"entries,omitempty"`
}

// CaptureStep moves amount of a hold to account to, posted as a journal under key.
func CaptureStep(key, holdID, to string, amount *big.Int) Step {
	return Step{kind: stepCapture, key: key, holdID: holdID, to: to, amount: amount}
}

// ReleaseStep frees what is left of a hold.
func ReleaseStep(holdID string) Step {
	return Step{kind: stepRelease, holdID: holdID}
}

// PostStep posts a balanced journal.
func PostStep(j Journal) Step {
	return Step{kind: stepPost, key: j.Key, journal: j}
}

// Settle applies every step in one transaction or none; the same key with the same steps changes nothing,
// with other steps it returns ErrKeyConflict.
func (s *Store) Settle(ctx context.Context, key string, steps []Step) error {
	digest, err := s.settlementDigest(key, steps)
	if err != nil {
		return err
	}
	return s.pool.InTx(ctx, func(tx pg.Tx) error {
		fresh, err := claimSettlement(ctx, tx, key, digest)
		if err != nil || !fresh {
			return err
		}
		planned, err := s.planSteps(ctx, tx, steps)
		if err != nil {
			return err
		}
		for _, p := range planned {
			if err := s.applyStep(ctx, tx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) settlementDigest(key string, steps []Step) (string, error) {
	if key == "" || len(steps) == 0 {
		return "", ErrInvalidSettlement
	}
	records := make([]stepRecord, 0, len(steps))
	for _, st := range steps {
		if err := s.validStep(st); err != nil {
			return "", err
		}
		records = append(records, st.record())
	}
	encoded, err := json.Marshal(records)
	if err != nil {
		return "", fmt.Errorf("ledger: encode settlement: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Store) validStep(st Step) error {
	switch st.kind {
	case stepCapture:
		if st.key == "" || st.holdID == "" || st.to == "" {
			return ErrInvalidSettlement
		}
		if st.amount == nil || st.amount.Sign() <= 0 {
			return ErrInvalidAmount
		}
		return nil
	case stepRelease:
		if st.holdID == "" {
			return ErrInvalidSettlement
		}
		return nil
	case stepPost:
		if len(st.journal.Entries) == 0 {
			return ErrInvalidJournal
		}
		return s.cfg.Allow(st.journal.book())
	default:
		return ErrInvalidSettlement
	}
}

func (st Step) record() stepRecord {
	r := stepRecord{Kind: st.kind, Key: st.key, HoldID: st.holdID, To: st.to}
	if st.amount != nil {
		r.Amount = st.amount.String()
	}
	for _, e := range st.journal.Entries {
		r.Entries = append(r.Entries, [4]string{e.Account, e.Asset, string(e.Book), e.Amount.String()})
	}
	return r
}

func claimSettlement(ctx context.Context, tx pg.Tx, key, digest string) (bool, error) {
	tag, err := tx.Exec(ctx, "INSERT INTO ledger.settlements (settle_key, digest) VALUES ($1, $2) ON CONFLICT (settle_key) DO NOTHING", key, digest)
	if err != nil {
		return false, fmt.Errorf("ledger: insert settlement: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	var stored string
	if err := tx.QueryRow(ctx, "SELECT digest FROM ledger.settlements WHERE settle_key = $1", key).Scan(&stored); err != nil {
		return false, fmt.Errorf("ledger: read settlement: %w", err)
	}
	if stored != digest {
		return false, ErrKeyConflict
	}
	return false, nil
}

func (s *Store) planSteps(ctx context.Context, tx pg.Tx, steps []Step) ([]plannedStep, error) {
	planned := make([]plannedStep, 0, len(steps))
	var locked []position
	for _, st := range steps {
		p := plannedStep{step: st, journal: st.journal}
		if st.kind == stepPost {
			locked = append(locked, debitedPositions(st.journal)...)
			planned = append(planned, p)
			continue
		}
		h, err := s.allowedHold(ctx, tx, st.holdID)
		if err != nil {
			return nil, err
		}
		locked = append(locked, h.at)
		if st.kind == stepCapture {
			if p.journal, err = captureJournal(st.key, h, st.to, st.amount); err != nil {
				return nil, err
			}
		}
		planned = append(planned, p)
	}
	return planned, lockPositions(ctx, tx, locked)
}

func (s *Store) applyStep(ctx context.Context, tx pg.Tx, p plannedStep) error {
	switch p.step.kind {
	case stepCapture:
		return captureIn(ctx, tx, p.journal, p.step.holdID, p.step.amount)
	case stepRelease:
		return releaseIn(ctx, tx, p.step.holdID)
	default:
		return s.postIn(ctx, tx, p.journal)
	}
}

func debitedPositions(j Journal) []position {
	debited := make([]position, 0, len(j.Entries))
	for _, e := range j.Entries {
		if e.Amount.Sign() < 0 {
			debited = append(debited, position{account: e.Account, asset: e.Asset})
		}
	}
	return debited
}
