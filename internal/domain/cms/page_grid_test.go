package cms

import "testing"

func TestParseGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort GridSort
		desc bool
		ok   bool
	}{
		{"", SortUpdatedAt, true, true},
		{"updated_at", SortUpdatedAt, false, true},
		{"-updated_at", SortUpdatedAt, true, true},
		{"title", SortTitle, false, true},
		{"-title", SortTitle, true, true},
		{"slug", "", false, false},
		{"-", "", false, false},
		{"--title", "", false, false},
	} {
		sort, desc, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestBatchRefusedErrorText(t *testing.T) {
	one := &BatchRefusedError{Rows: []BatchRowError{{PageID: "a"}}}
	if got, want := one.Error(), "1 page could not be changed; nothing was changed"; got != want {
		t.Errorf("one: %q, want %q", got, want)
	}
	two := &BatchRefusedError{Rows: []BatchRowError{{PageID: "a"}, {PageID: "b"}}}
	if got, want := two.Error(), "2 pages could not be changed; nothing was changed"; got != want {
		t.Errorf("two: %q, want %q", got, want)
	}
}
