package review_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/review"
)

// PR-1918c.
func TestParseGridSort(t *testing.T) {
	for _, c := range []struct {
		in   string
		sort review.GridSort
		desc bool
	}{
		{"", review.SortCreatedAt, true},
		{"created_at", review.SortCreatedAt, false},
		{"-created_at", review.SortCreatedAt, true},
		{"rating", review.SortRating, false},
		{"-rating", review.SortRating, true},
	} {
		s, d, err := review.ParseGridSort(c.in)
		if err != nil || s != c.sort || d != c.desc {
			t.Errorf("%q: %q %v %v", c.in, s, d, err)
		}
	}
	for _, in := range []string{"-", "title", "--rating", "Rating"} {
		if _, _, err := review.ParseGridSort(in); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
}

func TestModerationRefusedError(t *testing.T) {
	one := &review.ModerationRefusedError{Rows: make([]review.ModerationRowError, 1)}
	two := &review.ModerationRefusedError{Rows: make([]review.ModerationRowError, 2)}
	if one.Error() != "1 review could not be moderated; nothing was changed" ||
		two.Error() != "2 reviews could not be moderated; nothing was changed" {
		t.Fatalf("%q / %q", one.Error(), two.Error())
	}
}
