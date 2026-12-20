package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
)

// PR-1906c: index.html loads the clear chooser before admin.js; the node
// tests run here, with the server catalog's builds for the JS to match.
func TestCacheClearChooser_Node(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	index := rec.Body.String()
	pos := func(name string) int { return strings.Index(index, `src="/admin/`+name+`"`) }
	if c, a := pos("cache_clear_chooser.js"), pos("admin.js"); c < 0 || a < c {
		t.Fatal("index.html must load cache_clear_chooser.js before admin.js")
	}
	js := httptest.NewRecorder()
	h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, "/admin/cache_clear_chooser.js", nil))
	if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), "ShopandaCacheClearChooser") {
		t.Fatalf("/admin/cache_clear_chooser.js: status %d", js.Code)
	}

	type build struct {
		Entry cacheapp.CatalogEntry `json:"entry"`
		ID    string                `json:"id"`
		Want  string                `json:"want"`
	}
	var builds []build
	cat := cacheapp.ClearCatalog()
	for _, e := range append(append([]cacheapp.CatalogEntry{}, cat.Tags...), cat.Prefixes...) {
		for _, id := range []string{"p1", " Ab-C ", "PL-pl", "", " "} {
			builds = append(builds, build{Entry: e, ID: id, Want: e.Build(id)})
		}
	}
	raw, err := json.Marshal(map[string]interface{}{"builds": builds})
	if err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(fixture, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for the cache clear chooser tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-reporter=tap", "cache_clear_chooser_test.js")
	cmd.Dir = "."
	cmd.Env = append(os.Environ(), "CACHE_CATALOG_FIXTURE="+fixture)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test cache_clear_chooser_test.js: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "# SKIP") || !strings.Contains(string(out), "# skipped 0") {
		t.Fatalf("the catalog test must run here:\n%s", out)
	}
}
