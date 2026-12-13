package ledger

import "math/big"

type State struct {
	cfg Config
}

func NewState(cfg Config) *State {
	return &State{cfg: cfg}
}

func (s *State) Post(j Journal) error {
	return ErrNotImplemented
}

func (s *State) Hold(holdID, account, asset string, book Book, amount *big.Int) error {
	return ErrNotImplemented
}

func (s *State) Release(holdID string) error {
	return ErrNotImplemented
}

func (s *State) Capture(holdID, to string) error {
	return ErrNotImplemented
}

func (s *State) Reverse(key string) error {
	return ErrNotImplemented
}

func (s *State) Balance(account, asset string) Balance {
	return Balance{Total: new(big.Int), Held: new(big.Int)}
}

func (s *State) Journals() []Journal {
	return nil
}
