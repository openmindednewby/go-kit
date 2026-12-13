package ledger

import (
	"math/big"
	"reflect"
)

type position struct {
	account string
	asset   string
}

type hold struct {
	at     position
	book   Book
	amount *big.Int
}

type State struct {
	cfg      Config
	journals []Journal
	byKey    map[string]int
	reversed map[string]bool
	totals   map[position]*big.Int
	held     map[position]*big.Int
	holds    map[string]hold
	used     map[string]bool
	books    map[string]Book
}

func NewState(cfg Config) *State {
	return &State{
		cfg:      cfg,
		byKey:    map[string]int{},
		reversed: map[string]bool{},
		totals:   map[position]*big.Int{},
		held:     map[position]*big.Int{},
		holds:    map[string]hold{},
		used:     map[string]bool{},
		books:    map[string]Book{},
	}
}

// Post applies a journal once; a replayed key with the same entries changes nothing.
func (s *State) Post(j Journal) error {
	if len(j.Entries) == 0 {
		return ErrInvalidJournal
	}
	if i, ok := s.byKey[j.Key]; ok {
		if reflect.DeepEqual(s.journals[i], j) {
			return nil
		}
		return ErrKeyConflict
	}
	if err := s.cfg.Allow(j.book()); err != nil {
		return err
	}
	if err := s.checkPost(j); err != nil {
		return err
	}
	s.apply(j)
	return nil
}

// Hold reserves amount of the account's available balance under holdID; a hold id is never reused.
func (s *State) Hold(holdID, account, asset string, book Book, amount *big.Int) error {
	if err := s.cfg.Allow(book); err != nil {
		return err
	}
	if amount == nil || amount.Sign() <= 0 {
		return ErrInvalidAmount
	}
	if s.used[holdID] {
		return ErrDuplicateHold
	}
	if b, ok := s.books[account]; ok && b != book {
		return ErrMixedBooks
	}
	at := position{account: account, asset: asset}
	if s.available(at).Cmp(amount) < 0 {
		return ErrInsufficientFunds
	}
	s.used[holdID] = true
	s.holds[holdID] = hold{at: at, book: book, amount: new(big.Int).Set(amount)}
	s.held[at] = new(big.Int).Add(zeroIfNil(s.held[at]), amount)
	return nil
}

// Release frees a hold without moving money.
func (s *State) Release(holdID string) error {
	h, ok := s.holds[holdID]
	if !ok {
		return ErrUnknownHold
	}
	delete(s.holds, holdID)
	s.held[h.at] = new(big.Int).Sub(s.held[h.at], h.amount)
	return nil
}

// Capture moves a held amount to another account and frees the hold.
func (s *State) Capture(holdID, to string) error {
	h, ok := s.holds[holdID]
	if !ok {
		return ErrUnknownHold
	}
	j, err := NewJournal("capture:"+holdID,
		Entry{Account: h.at.account, Asset: h.at.asset, Book: h.book, Amount: new(big.Int).Neg(h.amount)},
		Entry{Account: to, Asset: h.at.asset, Book: h.book, Amount: new(big.Int).Set(h.amount)})
	if err != nil {
		return err
	}
	if _, posted := s.byKey[j.Key]; posted {
		return ErrKeyConflict
	}
	if err := s.Release(holdID); err != nil {
		return err
	}
	if err := s.Post(j); err != nil {
		s.holds[holdID] = h
		s.held[h.at] = new(big.Int).Add(s.held[h.at], h.amount)
		return err
	}
	return nil
}

// Reverse posts the negated journal of key once; a second reversal is refused.
func (s *State) Reverse(key string) error {
	i, ok := s.byKey[key]
	if !ok {
		return ErrUnknownJournal
	}
	if s.reversed[key] {
		return ErrAlreadyReversed
	}
	original := s.journals[i]
	entries := make([]Entry, 0, len(original.Entries))
	for _, e := range original.Entries {
		entries = append(entries, Entry{Account: e.Account, Asset: e.Asset, Book: e.Book, Amount: new(big.Int).Neg(e.Amount)})
	}
	j, err := NewJournal("reverse:"+key, entries...)
	if err != nil {
		return err
	}
	if err := s.Post(j); err != nil {
		return err
	}
	s.reversed[key] = true
	return nil
}

func (s *State) Balance(account, asset string) Balance {
	at := position{account: account, asset: asset}
	return Balance{Total: new(big.Int).Set(zeroIfNil(s.totals[at])), Held: new(big.Int).Set(zeroIfNil(s.held[at]))}
}

func (s *State) Journals() []Journal {
	return append([]Journal(nil), s.journals...)
}

func (s *State) checkPost(j Journal) error {
	deltas := map[position]*big.Int{}
	for _, e := range j.Entries {
		if b, ok := s.books[e.Account]; ok && b != e.Book {
			return ErrMixedBooks
		}
		at := position{account: e.Account, asset: e.Asset}
		deltas[at] = new(big.Int).Add(zeroIfNil(deltas[at]), e.Amount)
	}
	for at, delta := range deltas {
		if delta.Sign() < 0 && !s.cfg.isSource(at.account) && new(big.Int).Add(s.available(at), delta).Sign() < 0 {
			return ErrInsufficientFunds
		}
	}
	return nil
}

func (s *State) apply(j Journal) {
	for _, e := range j.Entries {
		at := position{account: e.Account, asset: e.Asset}
		s.totals[at] = new(big.Int).Add(zeroIfNil(s.totals[at]), e.Amount)
		s.books[e.Account] = e.Book
	}
	s.byKey[j.Key] = len(s.journals)
	s.journals = append(s.journals, j)
}

func (s *State) available(at position) *big.Int {
	return new(big.Int).Sub(zeroIfNil(s.totals[at]), zeroIfNil(s.held[at]))
}
