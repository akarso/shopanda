package admin_test

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var textSortArrowRe = regexp.MustCompile(`["'][^"'\n]*[↑↓][^"'\n]*["']`)

// PR-2159b: every grid header shows its sort direction with the sprite arrow
// (ShopandaAdminIcons.sortMark), not a text arrow; th aria-sort names it.
func TestGridSortMarks_UseSpriteArrows(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("dist", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	users := 0
	for _, f := range files {
		src := readAdminDist(t, filepath.Base(f))
		if m := textSortArrowRe.FindString(src); m != "" {
			t.Errorf("%s: text arrow %s; use ShopandaAdminIcons.sortMark", f, m)
		}
		if strings.Contains(src, "ShopandaAdminIcons.sortMark(") {
			users++
			if !strings.Contains(src, "aria-sort=") {
				t.Errorf("%s: a sort mark needs aria-sort on its header", f)
			}
		}
	}
	if users < 17 {
		t.Errorf("found %d grids with sortMark, want at least 17", users)
	}
	rule := cssRuleBody(t, readAdminDist(t, "admin.css"), ".admin-sort-mark")
	for _, want := range []string{"width: 1.15em;", "height: 1.15em;"} {
		if !strings.Contains(rule, want) {
			t.Errorf(".admin-sort-mark missing %q", want)
		}
	}
}
