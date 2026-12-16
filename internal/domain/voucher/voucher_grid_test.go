package voucher

import "testing"

func TestParseGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort GridSort
		desc bool
		ok   bool
	}{
		{"", SortIssuedAt, true, true},
		{"issued_at", SortIssuedAt, false, true},
		{"-issued_at", SortIssuedAt, true, true},
		{"balance", SortBalance, false, true},
		{"-balance", SortBalance, true, true},
		{"created_at", "", false, false},
		{"-", "", false, false},
		{"--balance", "", false, false},
	} {
		sort, desc, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestIsGridStatus(t *testing.T) {
	for _, s := range []string{StatusIssued, StatusPartiallyRedeemed, StatusRedeemed, StatusVoid} {
		if !IsGridStatus(s) {
			t.Errorf("%q: want valid", s)
		}
	}
	for _, s := range []string{"", "used", "Void"} {
		if IsGridStatus(s) {
			t.Errorf("%q: want invalid", s)
		}
	}
}
