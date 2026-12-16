package admin_test

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// PR-1907: every message kind (success / info green, warning orange, error
// red) keeps WCAG AA text contrast: its strong colour on its soft background,
// and on the page surfaces, in every colour-scheme block of the admin stylesheet.
func TestAdminMessageColours_ContrastAA(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("dist", "admin.css"))
	if err != nil {
		t.Fatal(err)
	}
	blocks := adminColourBlocks(string(b))
	if len(blocks) != 2 {
		t.Fatalf("want 2 colour-scheme blocks declaring --success, got %d", len(blocks))
	}
	for i, vars := range blocks {
		for _, kind := range []string{"success", "warning", "danger"} {
			for _, bg := range []string{kind + "-soft", "surface", "surface-raised"} {
				fg, back := vars[kind], vars[bg]
				if fg == "" || back == "" {
					t.Fatalf("block %d: missing --%s or --%s", i, kind, bg)
				}
				if r := adminContrast(t, fg, back); r < 4.5 {
					t.Errorf("block %d: --%s %s on --%s %s is %.2f:1, want >= 4.5", i, kind, fg, bg, back, r)
				}
			}
		}
	}
}

// PR-1907: alerts and toasts have a 2px border in their kind's colour on its
// soft background; no kind (info, success) is green. The left-edge style is gone.
func TestAdminMessages_BorderAndKinds(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("dist", "admin.css"))
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	rule := func(sel string) string {
		t.Helper()
		at := strings.Index(css, "\n"+sel+" {")
		if at < 0 {
			t.Fatalf("admin.css missing %s", sel)
		}
		end := strings.Index(css[at:], "}")
		return css[at : at+end]
	}
	for _, base := range []string{".admin-alert", ".admin-toast"} {
		body := rule(base)
		for _, want := range []string{"border: 2px solid var(--success);", "background: var(--success-soft);", "color: var(--success);"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %q", base, want)
			}
		}
		for _, kind := range []string{"warning", "danger"} {
			body := rule(base + "-" + kind)
			for _, want := range []string{"border-color: var(--" + kind + ");", "background: var(--" + kind + "-soft);", "color: var(--" + kind + ");"} {
				if !strings.Contains(body, want) {
					t.Errorf("%s-%s missing %q", base, kind, want)
				}
			}
		}
	}
	for _, sel := range []string{".admin-alert", ".admin-toast"} {
		for _, k := range []string{"", "-warning", "-danger"} {
			if strings.Contains(rule(sel+k), "border-left") {
				t.Errorf("%s%s still uses the left-edge style", sel, k)
			}
		}
	}
	if !strings.Contains(rule(".admin-toast-close"), "color: inherit;") {
		t.Error(".admin-toast-close must take the toast's colour")
	}
}

var adminBlockRE = regexp.MustCompile(`\{([^{}]*)\}`)
var adminVarRE = regexp.MustCompile(`--([a-z-]+):\s*(#[0-9a-fA-F]{6})\s*;`)

// adminColourBlocks returns the hex custom properties of each rule block that
// declares --success.
func adminColourBlocks(css string) []map[string]string {
	var out []map[string]string
	for _, m := range adminBlockRE.FindAllStringSubmatch(css, -1) {
		if !strings.Contains(m[1], "--success:") {
			continue
		}
		vars := map[string]string{}
		for _, v := range adminVarRE.FindAllStringSubmatch(m[1], -1) {
			vars[v[1]] = strings.ToLower(v[2])
		}
		out = append(out, vars)
	}
	return out
}

func adminContrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := adminLuminance(t, a), adminLuminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func adminLuminance(t *testing.T, hex string) float64 {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	if err != nil {
		t.Fatalf("colour %q: %v", hex, err)
	}
	ch := func(shift uint) float64 {
		c := float64((n>>shift)&0xff) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(16) + 0.7152*ch(8) + 0.0722*ch(0)
}
