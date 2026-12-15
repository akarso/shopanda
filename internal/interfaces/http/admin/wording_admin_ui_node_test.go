package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-2239b: the Storefront wording screen is in the nav, its helpers load
// before admin.js, and admin.js routes the page.
func TestAdminHandler_WordingAdminUIScript(t *testing.T) {
	h := newAdminHandler(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("index status = %d", rec.Code)
	}
	index := rec.Body.String()
	uiPos := strings.Index(index, `src="/admin/wording_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load wording_admin_ui.js before admin.js")
	}
	if !strings.Contains(index, `href="/admin/content/wording"`) {
		t.Fatal("index.html must include the Storefront Wording nav link")
	}

	js := httptest.NewRecorder()
	h.ServeHTTP(js, httptest.NewRequest(http.MethodGet, "/admin/wording_admin_ui.js", nil))
	if js.Code != http.StatusOK || !strings.Contains(js.Body.String(), "ShopandaWordingAdminUI") {
		t.Fatalf("wording_admin_ui.js: status %d", js.Code)
	}

	adminJS := httptest.NewRecorder()
	h.ServeHTTP(adminJS, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	body := adminJS.Body.String()
	for _, want := range []string{`"/admin/content/wording"`, "renderWordingPage", `"/admin/wording/"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("admin.js lacks %s", want)
		}
	}
}

func TestWordingAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for wording UI tests (Node 22+; see docs/guides/DEVELOPER.md): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, node, "--test", "wording_admin_ui_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("node --test wording_admin_ui_test.js: %v\n%s", err, out)
	}
}
