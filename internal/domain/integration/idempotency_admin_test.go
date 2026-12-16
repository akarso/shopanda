package integration

import "testing"

func TestParseIdempotencySort(t *testing.T) {
	for raw, want := range map[string]bool{"": false, "-created_at": false, "created_at": true} {
		got, err := ParseIdempotencySort(raw)
		if err != nil || got != want {
			t.Fatalf("ParseIdempotencySort(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	for _, raw := range []string{"created", "-", "key", " created_at", "--created_at"} {
		if _, err := ParseIdempotencySort(raw); err == nil || err.Error() != "sort must be created_at (prefix - for descending)" {
			t.Fatalf("ParseIdempotencySort(%q) err = %v", raw, err)
		}
	}
}
