package money_test

import (
	"math/big"
	"slices"
	"testing"

	"github.com/openmindednewby/go-kit/money"
	"pgregory.net/rapid"
)

var amounts = rapid.SliceOfN(rapid.Map(rapid.Int64Range(-1_000_000, 1_000_000), func(n int64) money.Cents { return money.Cents(n) }), 0, 30)

func sum(parts []money.Cents) money.Cents {
	var total money.Cents
	for _, one := range parts {
		total += one
	}
	return total
}

func TestPercent_WithAnyAmounts_AddsUpAndStaysWithinACent(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		list, percent := amounts.Draw(t, "amounts"), big.NewRat(rapid.Int64Range(0, 3000).Draw(t, "hundredths of a percent"), 100)

		got, err := money.Percent(percent, list)

		if err != nil || len(got.Parts) != len(list) || sum(got.Parts) != got.Total {
			t.Fatalf("%+v, %v; want parts that add up", got, err)
		}
		share := new(big.Rat).Quo(percent, big.NewRat(100, 1))
		once, err := money.Round(new(big.Rat).Mul(share, big.NewRat(int64(sum(list)), 100)))
		if err != nil || got.Total != once {
			t.Fatalf("total %d; want %d, rounded once (%v)", got.Total, once, err)
		}
		for i, one := range list {
			off := new(big.Rat).Sub(big.NewRat(int64(got.Parts[i]), 1), new(big.Rat).Mul(share, big.NewRat(int64(one), 1)))
			if off.Abs(off).Cmp(big.NewRat(1, 1)) >= 0 {
				t.Fatalf("part %d of %d is %d; want less than a cent off", i, one, got.Parts[i])
			}
		}
	})
}

func TestPercent_WithTheOppositeAmounts_GivesTheOppositeParts(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		list, percent := amounts.Draw(t, "amounts"), big.NewRat(rapid.Int64Range(0, 3000).Draw(t, "hundredths of a percent"), 100)
		opposite := make([]money.Cents, len(list))
		for i, one := range list {
			opposite[i] = -one
		}

		forth, err := money.Percent(percent, list)
		back, backErr := money.Percent(percent, opposite)

		for i := range back.Parts {
			back.Parts[i] = -back.Parts[i]
		}
		if err != nil || backErr != nil || back.Total != -forth.Total || !slices.Equal(back.Parts, forth.Parts) {
			t.Fatalf("%+v and back %+v (%v, %v); want exact opposites", forth, back, err, backErr)
		}
	})
}

func TestPart_WithAnyPieces_AddsUpToTheAmount(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		amount := money.Cents(rapid.Int64Range(-1_000_000, 1_000_000).Draw(t, "amount"))
		pieces := rapid.SliceOfN(rapid.Int64Range(0, 100_000), 1, 20).Draw(t, "pieces in thousandths")
		whole := new(big.Rat)
		for _, one := range pieces {
			whole.Add(whole, big.NewRat(one, 1000))
		}
		if whole.Sign() == 0 {
			t.Skip("no whole")
		}

		var total money.Cents
		done := new(big.Rat)
		for _, one := range pieces {
			part, err := money.Part(amount, done, big.NewRat(one, 1000), whole)
			if err != nil {
				t.Fatal(err)
			}
			total += part
			done.Add(done, big.NewRat(one, 1000))
		}

		if total != amount {
			t.Fatalf("pieces give %d; want %d", total, amount)
		}
	})
}
