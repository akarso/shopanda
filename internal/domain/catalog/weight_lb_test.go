package catalog

import (
	"errors"
	"testing"
)

// PR-2215: product CSV takes and writes pounds for a shop in lb.
func TestParseWeightLb(t *testing.T) {
	cases := []struct {
		in    string
		want  *int64
		error bool
	}{
		{in: "", want: nil},
		{in: "1", want: grams(454)},      // 453.59237 g
		{in: "1,5", want: grams(680)},    // 680.388555 g
		{in: "1.5", want: grams(680)},    // dot or comma
		{in: "0.001", want: grams(0)},    // 0.45 g rounds to 0
		{in: "0.002", want: grams(1)},    // 0.907 g
		{in: "2.205", want: grams(1000)}, // 1000.17 g
		{in: "2204622", want: grams(999_999_718)},
		{in: "2204623", error: true}, // over MaxWeightGrams
		{in: "99999999999", error: true},
		{in: "0.0005", error: true}, // at most 3 decimals
		{in: "-1", error: true},
		{in: "1 lb", error: true},
	}
	for _, c := range cases {
		got, err := ParseWeightLb(c.in)
		if c.error {
			if !errors.Is(err, ErrInvalidWeightLb) {
				t.Errorf("ParseWeightLb(%q) err = %v, want ErrInvalidWeightLb", c.in, err)
			}
			continue
		}
		if err != nil || (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("ParseWeightLb(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
}

func TestFormatWeightLb(t *testing.T) {
	for g, want := range map[int64]string{0: "0", 454: "1.001", 680: "1.499", 1000: "2.205", 1: "0.002", 45359: "99.999", 4536: "10"} {
		if got := FormatWeightLb(g); got != want {
			t.Errorf("FormatWeightLb(%d) = %q, want %q", g, got, want)
		}
	}
}

// Export then import in lb gives back the same grams, so re-importing an
// exported file never trips the create-only weight check.
func TestWeightLb_RoundTripsEveryGram(t *testing.T) {
	check := func(g int64) {
		back, err := ParseWeightLb(FormatWeightLb(g))
		if err != nil || back == nil || *back != g {
			t.Fatalf("%d g → %q → %v, %v", g, FormatWeightLb(g), back, err)
		}
	}
	for g := int64(0); g <= 200_000; g++ {
		check(g)
	}
	for _, g := range []int64{999_999_000, MaxWeightGrams - 1, MaxWeightGrams} {
		check(g)
	}
}
