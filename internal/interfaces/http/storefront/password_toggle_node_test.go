package storefront_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// PR-1968: storefront account password fields get a show/hide button.
func TestStorefrontPasswordToggle_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "password_toggle_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test password_toggle_test.js: %v\n%s", err, out)
	}
}

func TestStorefrontPasswordToggle_AccountTemplatesLoadScript(t *testing.T) {
	for _, name := range []string{
		"account_login.html",
		"account_register.html",
		"account_orders_claim.html",
		"account_security.html",
		"account_security_verify.html",
	} {
		body, err := os.ReadFile("../../../../themes/default/templates/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), `static_url "js/password-toggle.js"`) {
			t.Errorf("%s must load js/password-toggle.js", name)
		}
	}
}
