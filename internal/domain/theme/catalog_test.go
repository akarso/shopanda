package theme_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/theme"
)

func TestSafeThemeCode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want bool
	}{
		{"default", true},
		{"_starter", true},
		{"my-child", true},
		{"", false},
		{".", false},
		{"..", false},
		{"../default", false},
		{"a/b", false},
		{`a\b`, false},
		{"has space", false},
		{strings.Repeat("a", theme.MaxThemeCodeLen), true},
		{strings.Repeat("a", theme.MaxThemeCodeLen+1), false},
	}
	for _, tc := range cases {
		if got := theme.SafeThemeCode(tc.in); got != tc.want {
			t.Fatalf("SafeThemeCode(%q)=%v want %v", tc.in, got, tc.want)
		}
	}
}

func TestDirForCode(t *testing.T) {
	t.Parallel()
	got, err := theme.DirForCode("themes", "default")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("themes", "default")
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := theme.DirForCode("themes", "../etc"); err == nil {
		t.Fatal("expected unsafe error")
	}
}
