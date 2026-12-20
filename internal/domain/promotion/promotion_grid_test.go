package promotion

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
		{"name", SortName, false, true},
		{"-name", SortName, true, true},
		{"start_at", SortStartAt, false, true},
		{"-end_at", SortEndAt, true, true},
		{"priority", "", false, false},
		{"-", "", false, false},
		{"--name", "", false, false},
	} {
		sort, desc, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestWindowIsValid(t *testing.T) {
	for _, w := range []Window{WindowCurrent, WindowScheduled, WindowExpired} {
		if !w.IsValid() {
			t.Errorf("%q: want valid", w)
		}
	}
	for _, w := range []Window{"", "past", "Current"} {
		if w.IsValid() {
			t.Errorf("%q: want invalid", w)
		}
	}
}

func TestBatchRefusedErrorText(t *testing.T) {
	one := &BatchRefusedError{Rows: []BatchRowError{{PromotionID: "a"}}}
	if got, want := one.Error(), "1 promotion could not be changed; nothing was changed"; got != want {
		t.Errorf("one: %q, want %q", got, want)
	}
	two := &BatchRefusedError{Rows: []BatchRowError{{PromotionID: "a"}, {PromotionID: "b"}}}
	if got, want := two.Error(), "2 promotions could not be changed; nothing was changed"; got != want {
		t.Errorf("two: %q, want %q", got, want)
	}
}
