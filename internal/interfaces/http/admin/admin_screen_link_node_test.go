package admin_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// PR-1906b: hints that name another admin screen link to it.
func TestAdminScreenLink_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for admin screen link tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "--test-concurrency=1", "admin_screen_link_test.js")
	cmd.Dir = "."
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node --test admin_screen_link_test.js: %v\n%s", err, out)
	}
}

// menuPathExceptions are arrows in admin text that name a sidebar group but
// are not a reference to a screen. Key: a substring of the line.
var menuPathExceptions = map[string]string{}

var (
	navHrefRe     = regexp.MustCompile(`<a href="(/admin[^"]*)" data-link><svg`)
	navGroupRe    = regexp.MustCompile(`class="nav-group-label">([^<]+)<`)
	screenLinkRe  = regexp.MustCompile(`(?:adminScreenLink|screenLink)\(\s*['"]([^'"]+)['"]`)
	jsCommentLine = regexp.MustCompile(`^\s*(//|\*|/\*)`)
)

func readAdminScripts(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("dist", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.js") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[f] = string(b)
	}
	return out
}

func TestAdminScreenLink_PathsAreSidebarEntries(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(index)
	if strings.Index(page, `src="/admin/admin_screen_link.js"`) < 0 ||
		strings.Index(page, `src="/admin/admin_screen_link.js"`) > strings.Index(page, `src="/admin/admin.js"`) {
		t.Fatal("index.html must load admin_screen_link.js before admin.js")
	}
	nav := map[string]bool{}
	for _, m := range navHrefRe.FindAllStringSubmatch(page, -1) {
		nav[m[1]] = true
	}
	calls := 0
	for f, src := range readAdminScripts(t) {
		for _, m := range screenLinkRe.FindAllStringSubmatch(src, -1) {
			calls++
			if !nav[m[1]] {
				t.Errorf("%s: link to %s, which is not a sidebar entry", f, m[1])
			}
		}
	}
	if calls < 10 {
		t.Fatalf("found %d screen links; the scan is broken", calls)
	}
}

// A hint must not type a menu path ("Catalog → Attributes") by hand: it uses
// adminScreenLink, so the words follow the sidebar and become a link.
func TestAdminScreenLink_NoTypedMenuPaths(t *testing.T) {
	index, err := os.ReadFile("dist/index.html")
	if err != nil {
		t.Fatal(err)
	}
	var groups []string
	for _, m := range navGroupRe.FindAllStringSubmatch(string(index), -1) {
		groups = append(groups, regexp.QuoteMeta(m[1]))
	}
	if len(groups) < 8 {
		t.Fatalf("found %d sidebar groups; the scan is broken", len(groups))
	}
	typed := regexp.MustCompile(`\b(` + strings.Join(groups, "|") + `) →`)
	used := map[string]bool{}
	for f, src := range readAdminScripts(t) {
		for i, line := range strings.Split(src, "\n") {
			if jsCommentLine.MatchString(line) || !typed.MatchString(line) {
				continue
			}
			// Fallback text of a module's screenLink call (no admin_screen_link.js).
			if strings.Contains(line, "screenLink(") && !typed.MatchString(stripScreenLinkFallback(line)) {
				continue
			}
			excepted := false
			for key := range menuPathExceptions {
				if strings.Contains(line, key) {
					used[key] = true
					excepted = true
				}
			}
			if !excepted {
				t.Errorf("%s:%d: menu path typed by hand; use adminScreenLink: %s", f, i+1, strings.TrimSpace(line))
			}
		}
	}
	for key, why := range menuPathExceptions {
		if !used[key] {
			t.Errorf("exception %q (%s) matches no line; drop it", key, why)
		}
	}
}

// stripScreenLinkFallback drops the fallback argument of screenLink("path",
// "Fallback → Text", …) calls so only text outside them is checked.
func stripScreenLinkFallback(line string) string {
	return regexp.MustCompile(`screenLink\(\s*"[^"]*"\s*,\s*"[^"]*"`).ReplaceAllString(line, "screenLink(")
}
