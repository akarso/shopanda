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

func TestAdminHandler_SiteIdentityAdminUIScript(t *testing.T) {
	h := newAdminHandler(t)

	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if indexRec.Code != http.StatusOK {
		t.Fatalf("index status = %d", indexRec.Code)
	}
	index := indexRec.Body.String()
	uiPos := strings.Index(index, `src="/admin/site_identity_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	navPos := strings.Index(index, `href="/admin/appearance/site-identity"`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load site_identity_admin_ui.js before admin.js")
	}
	if navPos < 0 {
		t.Fatal("index.html must include Appearance → Site Identity nav")
	}

	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/site_identity_admin_ui.js", nil))
	if jsRec.Code != http.StatusOK {
		t.Fatalf("site_identity_admin_ui.js status = %d", jsRec.Code)
	}
	body := jsRec.Body.String()
	for _, expected := range []string{
		"ShopandaSiteIdentityAdminUI",
		"formHTML",
		"buildPutBody",
		"setMediaField",
		"newSiteIdentityLoadGate",
		"shouldApplyWriteResult",
		"headerContextChangeRequiresRemount",
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("expected %q in site_identity_admin_ui.js", expected)
		}
	}

	adminJS := httptest.NewRecorder()
	h.ServeHTTP(adminJS, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	if adminJS.Code != http.StatusOK {
		t.Fatalf("admin.js status = %d", adminJS.Code)
	}
	adminBody := adminJS.Body.String()
	if !strings.Contains(adminBody, "/admin/appearance/site-identity") {
		t.Fatal("admin.js must register Site Identity route")
	}
	if !strings.Contains(adminBody, "renderSiteIdentityPage") {
		t.Fatal("admin.js must define renderSiteIdentityPage")
	}
}

func TestSiteIdentityAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for site identity UI tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "site_identity_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test site_identity_admin_ui_test.js: %v\n%s", err, out)
	}
}
