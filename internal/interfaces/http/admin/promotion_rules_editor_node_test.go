package admin_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1981b: visual promotion rules editor.
func TestPromotionRulesEditor_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for promotion rules editor tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "promotion_rules_editor_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test promotion_rules_editor_test.js: %v\n%s", err, out)
	}
}

func TestAdminShell_LoadsPromotionRulesEditorBeforeAdminJS(t *testing.T) {
	html := serveAdminAsset(t, "/admin")
	editorPos := strings.Index(html, `src="/admin/promotion_rules_editor.js"`)
	adminPos := strings.Index(html, `src="/admin/admin.js"`)
	if editorPos < 0 || adminPos < 0 || editorPos > adminPos {
		t.Fatal("index.html must load promotion_rules_editor.js before admin.js")
	}
	js := serveAdminAsset(t, "/admin/promotion_rules_editor.js")
	if !strings.Contains(js, "root.ShopandaPromoRules = api;") {
		t.Fatal("promotion_rules_editor.js is not served")
	}
	admin := serveAdminAsset(t, "/admin/admin.js")
	for _, want := range []string{"ShopandaPromoRules.mount", "promotion-rules-panel", "buildPromotionRulesPayload", "/admin/promotions/rule-types", "/admin/regional", "firstDayOfWeek: ctx.firstDayOfWeek"} {
		if !strings.Contains(admin, want) {
			t.Fatalf("admin.js must wire the rules editor: missing %q", want)
		}
	}
}
