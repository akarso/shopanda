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

func TestAdminHandler_ThemesAdminUIScript(t *testing.T) {
	h := newAdminHandler(t)

	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if indexRec.Code != http.StatusOK {
		t.Fatalf("index status = %d", indexRec.Code)
	}
	index := indexRec.Body.String()
	uiPos := strings.Index(index, `src="/admin/themes_admin_ui.js"`)
	adminPos := strings.Index(index, `src="/admin/admin.js"`)
	navPos := strings.Index(index, `href="/admin/appearance/themes"`)
	appearancePos := strings.Index(index, `nav-group-label">Appearance`)
	if uiPos < 0 || adminPos < 0 || uiPos > adminPos {
		t.Fatal("index.html must load themes_admin_ui.js before admin.js")
	}
	if navPos < 0 || appearancePos < 0 {
		t.Fatal("index.html must include Appearance → Themes nav")
	}

	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/admin/themes_admin_ui.js", nil))
	if jsRec.Code != http.StatusOK {
		t.Fatalf("themes_admin_ui.js status = %d", jsRec.Code)
	}
	body := jsRec.Body.String()
	for _, expected := range []string{
		"ShopandaThemesAdminUI",
		"escAttr",
		"newThemesLoadGate",
		"normalizeThemesPayload",
		"themeCardHTML",
		"themesGridHTML",
		"pageShellHTML",
		"canActivate",
		"applyPreviewImage",
		"setPreviewFallback",
		"updateActivateButtons",
	} {
		if !strings.Contains(body, expected) {
			t.Fatalf("expected %q in themes_admin_ui.js", expected)
		}
	}

	adminJS := httptest.NewRecorder()
	h.ServeHTTP(adminJS, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	if adminJS.Code != http.StatusOK {
		t.Fatalf("admin.js status = %d", adminJS.Code)
	}
	adminBody := adminJS.Body.String()
	if !strings.Contains(adminBody, "/admin/appearance/themes") {
		t.Fatal("admin.js must register Themes route")
	}
	if !strings.Contains(adminBody, "renderThemesPage") {
		t.Fatal("admin.js must define renderThemesPage")
	}
}

func TestThemesAdminUI_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for themes UI tests (Node 22+; see docs/guides/DEVELOPER.md): %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "themes_admin_ui_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test themes_admin_ui_test.js: %v\n%s", err, out)
	}
}
