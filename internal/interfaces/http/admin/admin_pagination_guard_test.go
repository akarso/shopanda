package admin_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// PR-2152: admin grids offer 200 a page, so every admin list handler
// parses the limit with ParseAdminPagination (up to 200). Only the lists
// without a grid stay on ParsePagination (up to 100); a new one must be
// added here on purpose.
func TestAdminHandlers_UseAdminPagination(t *testing.T) {
	keep100 := map[string]bool{"admin_user.go": true, "store_credit_admin.go": true}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var admin, public []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		if strings.Contains(s, "ParseAdminPagination(") {
			admin = append(admin, f)
		}
		if strings.Contains(s, "httpshared.ParsePagination(") || strings.Contains(s, "httpshared.ParseLimit(") {
			public = append(public, f)
			if !keep100[f] {
				t.Errorf("%s pages with ParsePagination (max 100); admin grids use ParseAdminPagination", f)
			}
		}
	}
	sort.Strings(public)
	if len(public) != len(keep100) {
		t.Errorf("lists kept at 100: %v, want %d", public, len(keep100))
	}
	if len(admin) != 19 {
		t.Errorf("admin grid handlers on ParseAdminPagination: %d %v, want 19", len(admin), admin)
	}
}
