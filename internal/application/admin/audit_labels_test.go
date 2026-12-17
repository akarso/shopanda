package admin

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every audit action constant (core, and the two declared in the admin HTTP
// package) has a name, names are unique, and the map holds nothing else.
func TestAuditActionLabels(t *testing.T) {
	re := regexp.MustCompile(`AuditAction = "([^"]+)"`)
	codes := map[string]bool{}
	for _, f := range []string{"audit.go", "../../interfaces/http/admin/product_relations_admin.go", "../../interfaces/http/admin/product_documents_admin.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			codes[m[1]] = true
		}
	}
	if len(codes) < 170 {
		t.Fatalf("found only %d action codes", len(codes))
	}
	seen := map[string]string{}
	for code := range codes {
		label := AuditActionLabel(code)
		if label == "" {
			t.Errorf("%s has no name", code)
		}
		if other, ok := seen[label]; ok {
			t.Errorf("%s and %s share the name %q", code, other, label)
		}
		seen[label] = code
	}
	if len(auditActionLabels) != len(codes) {
		t.Errorf("%d names for %d actions", len(auditActionLabels), len(codes))
	}
	if AuditActionLabel("plugin.thing") != "" || AuditActionLabel("") != "" {
		t.Error("an unknown action has no name")
	}
	if AuditActionLabel("price.update") != "Price changed" {
		t.Errorf("price.update = %q", AuditActionLabel("price.update"))
	}
}

func TestAuditActionsLabelled(t *testing.T) {
	if got := strings.Join(AuditActionsLabelled(" CACHE "), ","); got != "cache.clear,cache.count,cache.keys,cache.purge_url,cache.stats" {
		t.Fatalf("cache = %s", got)
	}
	if got := strings.Join(AuditActionsLabelled("settled by"), ","); got != "payment.mark_paid" {
		t.Fatalf("settled by = %s", got)
	}
	if AuditActionsLabelled("") != nil || AuditActionsLabelled("  ") != nil || AuditActionsLabelled("zzz") != nil {
		t.Fatal("blank or unknown text matches none")
	}
}
