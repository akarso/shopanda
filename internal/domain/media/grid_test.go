package media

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
		{"filename", SortFilename, false, true},
		{"-filename", SortFilename, true, true},
		{"size", SortSize, false, true},
		{"-size", SortSize, true, true},
		{"mime_type", "", false, false},
		{"-", "", false, false},
		{"--size", "", false, false},
	} {
		sort, desc, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestValidTypeGroup(t *testing.T) {
	for _, g := range []TypeGroup{TypeImage, TypePDF, TypeZIP} {
		if !ValidTypeGroup(g) {
			t.Errorf("%q should be valid", g)
		}
	}
	for _, g := range []TypeGroup{"", "video", "IMAGE"} {
		if ValidTypeGroup(g) {
			t.Errorf("%q should not be valid", g)
		}
	}
}

func TestBatchErrorText(t *testing.T) {
	one := &BatchRefusedError{Rows: []BatchRowError{{AssetID: "a"}}}
	if got, want := one.Error(), "1 file could not be deleted; nothing was deleted"; got != want {
		t.Errorf("one: %q, want %q", got, want)
	}
	two := &BatchRefusedError{Rows: []BatchRowError{{AssetID: "a"}, {AssetID: "b"}}}
	if got, want := two.Error(), "2 files could not be deleted; nothing was deleted"; got != want {
		t.Errorf("two: %q, want %q", got, want)
	}
	inc := &BatchIncompleteError{Deleted: []string{"a", "b"}, Rows: []BatchRowError{{AssetID: "c"}}}
	if got, want := inc.Error(), "2 of 3 files deleted; the others could not be deleted"; got != want {
		t.Errorf("incomplete: %q, want %q", got, want)
	}
}
