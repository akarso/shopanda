package returns

import "testing"

func TestParseGridSort(t *testing.T) {
	for _, tc := range []struct {
		in     string
		oldest bool
		ok     bool
	}{{"", false, true}, {"-created_at", false, true}, {"created_at", true, true}, {"status", false, false}, {"-", false, false}, {"--created_at", false, false}} {
		oldest, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || oldest != tc.oldest {
			t.Errorf("ParseGridSort(%q) = %v, %v", tc.in, oldest, err)
		}
	}
}
