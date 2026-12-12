package clock

import "time"

type Clock interface {
	Now() time.Time
}

type System struct{}

func (System) Now() time.Time { return time.Now().UTC() }

type Fake struct {
	At time.Time
}

func (f *Fake) Now() time.Time { return f.At }

func (f *Fake) Set(at time.Time) { f.At = at }
