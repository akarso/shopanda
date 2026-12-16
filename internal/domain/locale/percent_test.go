package locale

import "testing"

func TestFormatterPercent(t *testing.T) {
	cases := []struct {
		tag  string
		bps  int
		want string
	}{
		{"pl", 2300, "23"},
		{"pl", 550, "5,5"},
		{"en", 550, "5.5"},
		{"en", 0, "0"},
		{"pl", 825, "8,25"},
	}
	for _, c := range cases {
		if got := New(c.tag).Percent(c.bps); got != c.want {
			t.Errorf("New(%q).Percent(%d) = %q, want %q", c.tag, c.bps, got, c.want)
		}
	}
}
