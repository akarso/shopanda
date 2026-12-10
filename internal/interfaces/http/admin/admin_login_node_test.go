package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAdminLogin_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin login tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "admin_login_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test admin_login_test.js: %v\n%s", err, out)
	}
}

// PR-1931: the admin login handles mfa_required with a code step.
func TestAdminLogin_PageWiresCodeStep(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	loginPos := strings.Index(string(index), `src="/admin/admin_login.js"`)
	adminPos := strings.Index(string(index), `src="/admin/admin.js"`)
	if loginPos < 0 || adminPos < 0 || loginPos > adminPos {
		t.Fatal("index.html must load admin_login.js before admin.js")
	}
	js, err := os.ReadFile("dist/admin.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ShopandaAdminLogin.signIn(", "ShopandaAdminLogin.verifyCode(", "login-mfa-form"} {
		if !strings.Contains(string(js), want) {
			t.Fatalf("admin.js login must use %q", want)
		}
	}
}
