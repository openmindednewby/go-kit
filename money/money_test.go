package money_test

import (
	"errors"
	"math/big"
	"slices"
	"testing"

	"github.com/openmindednewby/go-kit/money"
)

func rat(t *testing.T, text string) *big.Rat {
	t.Helper()
	value, err := money.ParseDecimal(text)
	if err != nil {
		t.Fatalf("ParseDecimal(%q): %v", text, err)
	}
	return value
}

func TestParse_WithPlainDecimals_ReadsCentsAndWritesThemBack(t *testing.T) {
	for text, want := range map[string]struct {
		cents   money.Cents
		written string
	}{
		"0": {0, "0.00"}, "-0": {0, "0.00"}, "12": {1200, "12.00"}, "12.5": {1250, "12.50"}, "-0.05": {-5, "-0.05"}, "-12.34": {-1234, "-12.34"},
		"1.50000": {150, "1.50"}, "007.10": {710, "7.10"}, "92233720368547758.07": {9223372036854775807, "92233720368547758.07"},
		"-92233720368547758.08": {-9223372036854775808, "-92233720368547758.08"},
	} {
		got, err := money.Parse(text)

		if err != nil || got != want.cents || got.String() != want.written {
			t.Errorf("Parse(%q) = %d %q, %v; want %d %q", text, got, got, err, want.cents, want.written)
		}
	}
}

func TestParse_WithAnythingElse_Refuses(t *testing.T) {
	for text, want := range map[string]error{
		"": money.ErrNotADecimal, "-": money.ErrNotADecimal, ".5": money.ErrNotADecimal, "5.": money.ErrNotADecimal, "+5": money.ErrNotADecimal,
		" 5": money.ErrNotADecimal, "1,50": money.ErrNotADecimal, "1 000": money.ErrNotADecimal, "1e3": money.ErrNotADecimal, "1/3": money.ErrNotADecimal,
		"0x10": money.ErrNotADecimal, "1_000": money.ErrNotADecimal, "1.2.3": money.ErrNotADecimal, "NaN": money.ErrNotADecimal, "٣": money.ErrNotADecimal,
		"0.005": money.ErrNotWhole, "1.001": money.ErrNotWhole, "92233720368547758.08": money.ErrTooLarge, "-92233720368547758.09": money.ErrTooLarge,
	} {
		if got, err := money.Parse(text); !errors.Is(err, want) {
			t.Errorf("Parse(%q) = %d, %v; want %v", text, got, err, want)
		}
	}
}

func TestRound_WithHalfACent_RoundsAwayFromZeroOnBothSides(t *testing.T) {
	for text, want := range map[string]money.Cents{
		"1.005": 101, "1.0049999": 100, "1.515": 152, "0.005": 1, "0.0049": 0, "2.675": 268, "-1.005": -101, "-1.0049999": -100, "-0.005": -1, "-0.0049": 0,
	} {
		if got, err := money.Round(rat(t, text)); err != nil || got != want {
			t.Errorf("Round(%s) = %d, %v; want %d", text, got, err, want)
		}
	}
}

func TestRound_WithAnAmountThatDoesNotFit_ReturnsErrTooLarge(t *testing.T) {
	for _, text := range []string{"92233720368547758.075", "-92233720368547758.085"} {
		if got, err := money.Round(rat(t, text)); !errors.Is(err, money.ErrTooLarge) {
			t.Errorf("Round(%s) = %d, %v; want ErrTooLarge", text, got, err)
		}
	}
}

func TestPercent_WithAmountsThatDoNotDivide_RoundsOnceAndSharesTheCents(t *testing.T) {
	for name, tc := range map[string]struct {
		percent string
		amounts []money.Cents
		total   money.Cents
		parts   []money.Cents
	}{
		"equal parts, the earlier first":   {"5", []money.Cents{1010, 1010, 1010}, 152, []money.Cents{51, 51, 50}},
		"the largest cut-off part first":   {"10", []money.Cents{11, 19, 14}, 4, []money.Cents{1, 2, 1}},
		"the same, given back":             {"5", []money.Cents{-1010, -1010, -1010}, -152, []money.Cents{-51, -51, -50}},
		"rounded down":                     {"5", []money.Cents{5, 4}, 0, []money.Cents{0, 0}},
		"a discount among the amounts":     {"19", []money.Cents{1000, -333, 50}, 136, []money.Cents{190, -63, 9}},
		"amounts that cancel out":          {"5", []money.Cents{1010, -1010}, 0, []money.Cents{51, -51}},
		"amounts that cancel out, reverse": {"5", []money.Cents{-1010, 1010}, 0, []money.Cents{-51, 51}},
		"percentage with decimals":         {"2.5", []money.Cents{101, 0, 101}, 5, []money.Cents{3, 0, 2}},
		"nothing to share":                 {"0", []money.Cents{1010, 1}, 0, []money.Cents{0, 0}},
		"no amounts":                       {"5", nil, 0, nil},
	} {
		got, err := money.Percent(rat(t, tc.percent), tc.amounts)

		if err != nil || got.Total != tc.total || !slices.Equal(got.Parts, tc.parts) {
			t.Errorf("%s: %+v, %v; want %d in %d", name, got, err, tc.total, tc.parts)
		}
	}
}

func TestPercent_WithAResultThatDoesNotFit_ReturnsErrTooLarge(t *testing.T) {
	got, err := money.Percent(rat(t, "200"), []money.Cents{9223372036854775807})

	if !errors.Is(err, money.ErrTooLarge) {
		t.Fatalf("Percent = %+v, %v; want ErrTooLarge", got, err)
	}
}

func TestPercent_WithAPartAtTheLimit_FitsOrReturnsErrTooLarge(t *testing.T) {
	over, overErr := money.Percent(rat(t, "110"), []money.Cents{8384883669867978007, -10})
	lowest, err := money.Percent(rat(t, "100"), []money.Cents{-9223372036854775808})

	if !errors.Is(overErr, money.ErrTooLarge) {
		t.Errorf("one cent above the limit: %+v, %v; want ErrTooLarge", over, overErr)
	}
	if err != nil || lowest.Total != -9223372036854775808 || !slices.Equal(lowest.Parts, []money.Cents{-9223372036854775808}) {
		t.Errorf("the lowest amount: %+v, %v; want it unchanged", lowest, err)
	}
}

func TestPart_WithPiecesGivenBackOneByOne_AddsUpToTheAmount(t *testing.T) {
	for name, tc := range map[string]struct {
		amount money.Cents
		whole  string
		pieces []string
		want   []money.Cents
	}{
		"net of three":       {1000, "3", []string{"1", "1", "1"}, []money.Cents{333, 334, 333}},
		"share of three":     {190, "3", []string{"1", "1", "1"}, []money.Cents{63, 64, 63}},
		"less than a cent":   {1, "3", []string{"1", "1", "1"}, []money.Cents{0, 1, 0}},
		"parts of a piece":   {1000, "2.5", []string{"0.5", "1.25", "0.75"}, []money.Cents{200, 500, 300}},
		"a negative amount":  {-1000, "3", []string{"1", "1", "1"}, []money.Cents{-333, -334, -333}},
		"everything at once": {1001, "3", []string{"3"}, []money.Cents{1001}},
		"nothing yet":        {1001, "3", []string{"0", "3"}, []money.Cents{0, 1001}},
	} {
		done, got := new(big.Rat), []money.Cents{}
		for _, piece := range tc.pieces {
			one, err := money.Part(tc.amount, done, rat(t, piece), rat(t, tc.whole))
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			got = append(got, one)
			done.Add(done, rat(t, piece))
		}

		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %d; want %d", name, got, tc.want)
		}
	}
}

func TestPart_WithMoreThanIsLeft_ReturnsErrPart(t *testing.T) {
	for name, tc := range map[string][3]string{
		"more than the whole": {"0", "3.01", "3"}, "more than is left": {"2", "1.5", "3"}, "negative part": {"2", "-1", "3"}, "negative before": {"-1", "1", "3"},
		"no whole": {"0", "0", "0"}, "negative whole": {"0", "0", "-3"},
	} {
		if got, err := money.Part(1000, rat(t, tc[0]), rat(t, tc[1]), rat(t, tc[2])); !errors.Is(err, money.ErrPart) {
			t.Errorf("%s: %d, %v; want ErrPart", name, got, err)
		}
	}
}
