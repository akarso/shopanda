package payment

import "testing"

func TestParseGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort GridSort
		desc bool
		ok   bool
	}{
		{"", SortCreatedAt, true, true},
		{"created_at", SortCreatedAt, false, true},
		{"-created_at", SortCreatedAt, true, true},
		{"amount", SortAmount, false, true},
		{"-amount", SortAmount, true, true},
		{"status", "", false, false},
		{"-", "", false, false},
		{"--amount", "", false, false},
	} {
		sort, desc, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}
