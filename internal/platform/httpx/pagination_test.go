package httpx

import (
	"net/http/httptest"
	"testing"
)

// PR-2152: admin grids page up to 200; public lists stay at 100.
func TestPagination_AdminAllows200PublicKeeps100(t *testing.T) {
	cases := []struct {
		query         string
		public, admin int
		offset        int
	}{
		{"", 20, 20, 0},
		{"?limit=50", 50, 50, 0},
		{"?limit=100", 100, 100, 0},
		{"?limit=150&offset=300", 100, 150, 300},
		{"?limit=200", 100, 200, 0},
		{"?limit=500", 100, 200, 0},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/x"+c.query, nil)
		off, lim, err := ParsePagination(r)
		if err != nil || lim != c.public || off != c.offset {
			t.Errorf("public %q: offset %d limit %d err %v, want %d %d", c.query, off, lim, err, c.offset, c.public)
		}
		if lim, err := ParseLimit(r); err != nil || lim != c.public {
			t.Errorf("ParseLimit %q: %d %v, want %d", c.query, lim, err, c.public)
		}
		off, lim, err = ParseAdminPagination(r)
		if err != nil || lim != c.admin || off != c.offset {
			t.Errorf("admin %q: offset %d limit %d err %v, want %d %d", c.query, off, lim, err, c.offset, c.admin)
		}
	}
	for _, bad := range []string{"?limit=0", "?limit=-1", "?limit=x", "?offset=-1", "?offset=x"} {
		r := httptest.NewRequest("GET", "/x"+bad, nil)
		if _, _, err := ParseAdminPagination(r); err == nil {
			t.Errorf("admin %q: want an error", bad)
		}
		if _, _, err := ParsePagination(r); err == nil {
			t.Errorf("public %q: want an error", bad)
		}
	}
}
