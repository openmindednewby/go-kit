// Package money calculates with whole cents, rounds half up once and shares the cents out so that parts add up.
package money

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

var (
	// ErrNotADecimal means that a text is not a plain decimal such as "12", "12.5" or "-0.05".
	ErrNotADecimal = errors.New("money: not a plain decimal")
	// ErrNotWhole means that an amount holds a part of a cent.
	ErrNotWhole = errors.New("money: a part of a cent")
	// ErrTooLarge means that an amount does not fit.
	ErrTooLarge = errors.New("money: too large")
	// ErrPart means that a part is negative or more than is left of the whole.
	ErrPart = errors.New("money: a part is negative or more than is left")
)

// Cents is an amount in hundredths of a currency unit.
type Cents int64

// Rated is a percentage of several amounts: Total was rounded once, and Parts, one for each amount, add up to it.
type Rated struct {
	Total Cents
	Parts []Cents
}

const (
	centsInUnit = 100
	longestText = 100
)

// ParseDecimal reads a plain decimal exactly; it refuses exponents, fractions, spaces and grouping.
func ParseDecimal(text string) (*big.Rat, error) {
	digits := strings.TrimPrefix(text, "-")
	whole, decimals, dotted := strings.Cut(digits, ".")
	if len(text) > longestText || !allDigits(whole) || (dotted && !allDigits(decimals)) {
		return nil, fmt.Errorf("%w: %.40q", ErrNotADecimal, text)
	}
	value, ok := new(big.Rat).SetString(text)
	if !ok {
		return nil, fmt.Errorf("%w: %.40q", ErrNotADecimal, text)
	}
	return value, nil
}

// Parse reads an amount in currency units; zeros after the second decimal are fine, a part of a cent is not.
func Parse(text string) (Cents, error) {
	value, err := ParseDecimal(text)
	if err != nil {
		return 0, err
	}
	exact := inCents(value)
	if !exact.IsInt() {
		return 0, fmt.Errorf("%w: %.40q", ErrNotWhole, text)
	}
	return fit(exact.Num())
}

// String writes the amount in currency units with two decimals.
func (c Cents) String() string { return new(big.Rat).SetFrac64(int64(c), centsInUnit).FloatString(2) }

// Round turns an exact amount in currency units into cents, half up; a negative amount rounds like its opposite.
func Round(amount *big.Rat) (Cents, error) { return fit(roundHalf(inCents(amount))) }

// Percent takes a percentage of the sum of the amounts, rounds it once and shares it out to them by largest remainder, the earlier first.
func Percent(percent *big.Rat, amounts []Cents) (Rated, error) {
	exact, sum := make([]*big.Rat, len(amounts)), new(big.Rat)
	share := new(big.Rat).Quo(percent, big.NewRat(centsInUnit, 1))
	for i, amount := range amounts {
		exact[i] = new(big.Rat).Mul(share, amount.rat())
		sum.Add(sum, exact[i])
	}
	total, err := fit(roundHalf(sum))
	if err != nil {
		return Rated{}, err
	}
	parts, err := shareOut(total, exact, isOpposite(sum, exact))
	if err != nil {
		return Rated{}, err
	}
	return Rated{Total: total, Parts: parts}, nil
}

// Part is what a part of the whole is worth after the parts done before it; all parts together give exactly the amount.
func Part(amount Cents, done, part, whole *big.Rat) (Cents, error) {
	after := new(big.Rat).Add(done, part)
	if whole.Sign() <= 0 || done.Sign() < 0 || part.Sign() < 0 || after.Cmp(whole) > 0 {
		return 0, fmt.Errorf("%w: %s after %s of %s", ErrPart, part.RatString(), done.RatString(), whole.RatString())
	}
	soFar := func(quantity *big.Rat) *big.Int {
		worth := new(big.Rat).Mul(amount.rat(), quantity)
		return roundHalf(worth.Quo(worth, whole))
	}
	return fit(new(big.Int).Sub(soFar(after), soFar(done)))
}

func (c Cents) rat() *big.Rat { return new(big.Rat).SetInt64(int64(c)) }

func shareOut(total Cents, exact []*big.Rat, opposite bool) ([]Cents, error) {
	cut, cutOff, order := make([]*big.Int, len(exact)), make([]*big.Rat, len(exact)), make([]int, len(exact))
	sign := big.NewInt(1)
	if opposite {
		sign.Neg(sign)
	}
	missing := new(big.Int).Mul(sign, big.NewInt(int64(total)))
	for i, one := range exact {
		value := new(big.Rat).Mul(new(big.Rat).SetInt(sign), one)
		cut[i], order[i] = floor(value), i
		cutOff[i] = value.Sub(value, new(big.Rat).SetInt(cut[i]))
		missing.Sub(missing, cut[i])
	}
	slices.SortStableFunc(order, func(a, b int) int { return cutOff[b].Cmp(cutOff[a]) })
	for _, i := range order[:missing.Int64()] {
		cut[i].Add(cut[i], big.NewInt(1))
	}
	parts := make([]Cents, len(exact))
	for i, one := range cut {
		part, err := fit(one.Mul(one, sign))
		if err != nil {
			return nil, err
		}
		parts[i] = part
	}
	return parts, nil
}

func isOpposite(sum *big.Rat, exact []*big.Rat) bool {
	if sum.Sign() != 0 {
		return sum.Sign() < 0
	}
	first := slices.IndexFunc(exact, func(one *big.Rat) bool { return one.Sign() != 0 })
	return first >= 0 && exact[first].Sign() < 0
}

func inCents(amount *big.Rat) *big.Rat {
	return new(big.Rat).Mul(amount, big.NewRat(centsInUnit, 1))
}

func roundHalf(value *big.Rat) *big.Int {
	rounded := floor(new(big.Rat).Add(new(big.Rat).Abs(value), big.NewRat(1, 2)))
	if value.Sign() < 0 {
		rounded.Neg(rounded)
	}
	return rounded
}

func floor(value *big.Rat) *big.Int { return new(big.Int).Div(value.Num(), value.Denom()) }

func fit(value *big.Int) (Cents, error) {
	if !value.IsInt64() {
		return 0, ErrTooLarge
	}
	return Cents(value.Int64()), nil
}

func allDigits(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(r rune) bool { return r < '0' || r > '9' })
}
