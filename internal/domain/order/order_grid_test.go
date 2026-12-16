package order_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
)

// PR-1918d.
func TestParseGridSort(t *testing.T) {
	for _, c := range []struct {
		in   string
		sort order.GridSort
		desc bool
	}{
		{"", order.SortCreatedAt, true},
		{"created_at", order.SortCreatedAt, false},
		{"-total", order.SortTotal, true},
		{"total", order.SortTotal, false},
		{"status", order.SortStatus, false},
		{"-status", order.SortStatus, true},
	} {
		s, d, err := order.ParseGridSort(c.in)
		if err != nil || s != c.sort || d != c.desc {
			t.Errorf("%q: %q %v %v", c.in, s, d, err)
		}
	}
	for _, in := range []string{"-", "email", "--total", "Total"} {
		if _, _, err := order.ParseGridSort(in); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
}
