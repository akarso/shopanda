package storefront_test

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
// and on the page surfaces, in every colour-scheme block of the default theme stylesheet (the starter theme inherits it).
func TestStorefrontMessageColours_ContrastAA(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	blocks := themeColourBlocks(string(b))
	if len(blocks) != 3 {
		t.Fatalf("want 3 colour-scheme blocks declaring --success, got %d", len(blocks))
	}
	for i, vars := range blocks {
		for _, kind := range []string{"success", "warning", "danger"} {
			for _, bg := range []string{kind + "-soft", "surface", "surface-raised"} {
				fg, back := vars[kind], vars[bg]
				if fg == "" || back == "" {
					t.Fatalf("block %d: missing --%s or --%s", i, kind, bg)
				}
				if r := themeContrast(t, fg, back); r < 4.5 {
					t.Errorf("block %d: --%s %s on --%s %s is %.2f:1, want >= 4.5", i, kind, fg, bg, back, r)
				}
			}
		}
	}
}

var themeBlockRE = regexp.MustCompile(`\{([^{}]*)\}`)
var themeVarRE = regexp.MustCompile(`--([a-z-]+):\s*(#[0-9a-fA-F]{6})\s*;`)

// themeColourBlocks returns the hex custom properties of each rule block that
// declares --success.
func themeColourBlocks(css string) []map[string]string {
	var out []map[string]string
	for _, m := range themeBlockRE.FindAllStringSubmatch(css, -1) {
		if !strings.Contains(m[1], "--success:") {
			continue
		}
		vars := map[string]string{}
		for _, v := range themeVarRE.FindAllStringSubmatch(m[1], -1) {
			vars[v[1]] = strings.ToLower(v[2])
		}
		out = append(out, vars)
	}
	return out
}

func themeContrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := themeLuminance(t, a), themeLuminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func themeLuminance(t *testing.T, hex string) float64 {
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
