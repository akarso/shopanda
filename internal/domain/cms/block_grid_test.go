package cms

import "testing"

func TestParseBlockGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort BlockGridSort
		desc bool
		ok   bool
	}{
		{"", BlockSortUpdatedAt, true, true},
		{"updated_at", BlockSortUpdatedAt, false, true},
		{"-updated_at", BlockSortUpdatedAt, true, true},
		{"title", BlockSortTitle, false, true},
		{"-title", BlockSortTitle, true, true},
		{"block_type", "", false, false},
		{"-", "", false, false},
		{"--title", "", false, false},
	} {
		sort, desc, err := ParseBlockGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseBlockGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestBlockBatchRefusedErrorText(t *testing.T) {
	one := &BlockBatchRefusedError{Rows: []BlockBatchRowError{{BlockID: "a"}}}
	if got, want := one.Error(), "1 block could not be changed; nothing was changed"; got != want {
		t.Errorf("one: %q, want %q", got, want)
	}
	two := &BlockBatchRefusedError{Rows: []BlockBatchRowError{{BlockID: "a"}, {BlockID: "b"}}}
	if got, want := two.Error(), "2 blocks could not be changed; nothing was changed"; got != want {
		t.Errorf("two: %q, want %q", got, want)
	}
}
