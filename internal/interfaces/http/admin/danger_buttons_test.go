package admin_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// dangerButtonExceptions are Delete / Remove buttons that only change an
// unsaved form; the data is written (or not) by that form's Save. Each
// entry is a substring of the button's opening tag.
var dangerButtonExceptions = map[string]string{
	"menu-item-remove-btn":   "removes a row from the menu being edited; Save menu writes it",
	"block-placement-remove": "drops a block from the unsaved placement list",
	"promotion-remove-tier":  "removes a tier row from the unsaved promotion form",
	"data-relation-remove":   "related lists are written by Save related products",
	"data-gallery-remove":    "the gallery is written when the product is saved",
	`data-act="remove"`:      "promotion rule editor rows, written when the promotion is saved",
	"data-link-remove":       "unlinks text in the rich text editor; the page or block Save writes it",
}

var (
	buttonTagRe   = regexp.MustCompile(`<button([^>]*)>([^<]*)</button>`)
	ariaLabelRe   = regexp.MustCompile(`aria-label=\\?["']([^"'\\]*)`)
	dangerVerbRe  = regexp.MustCompile(`^(Delete|Remove|Revoke)\b`)
	concatNoiseRe = regexp.MustCompile(`^[\s'"+]+`)
)

// PR-1906: every admin button that deletes, removes or revokes saved data is
// white on red (admin-button-danger).
func TestAdminDeleteButtonsAreDanger(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("dist", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	used := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.js") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			for _, m := range buttonTagRe.FindAllStringSubmatch(line, -1) {
				attrs, text := m[1], concatNoiseRe.ReplaceAllString(m[2], "")
				label := ""
				if a := ariaLabelRe.FindStringSubmatch(attrs); a != nil {
					label = a[1]
				}
				if !dangerVerbRe.MatchString(text) && !dangerVerbRe.MatchString(label) {
					continue
				}
				seen++
				if strings.Contains(attrs, "admin-button-danger") {
					continue
				}
				excepted := false
				for key := range dangerButtonExceptions {
					if strings.Contains(attrs, key) {
						used[key] = true
						excepted = true
					}
				}
				if !excepted {
					t.Errorf("%s:%d: %q button without admin-button-danger: %s", f, i+1, strings.TrimSpace(text), m[0])
				}
			}
		}
	}
	seen += checkIconButtonsDanger(t, files)
	if seen < 20 {
		t.Fatalf("found only %d delete buttons; the scan is broken", seen)
	}
	for key, why := range dangerButtonExceptions {
		if !used[key] {
			t.Errorf("exception %q (%s) matches no button; drop it", key, why)
		}
	}
}

// The style itself: solid red with white text in both themes.
func TestAdminDangerButtonStyle(t *testing.T) {
	css, err := os.ReadFile(filepath.Join("dist", "admin.css"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	for _, want := range []string{
		"--danger-button: #9f2d2d;",
		"--danger-button: #c0392b;",
		"background: var(--danger-button);",
		"color: #ffffff;",
		".admin-button-danger:focus-visible",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("admin.css lacks %q", want)
		}
	}
}

// iconButtonCallRe matches an admin icon button built in JS (PR-2159):
// ShopandaAdminIcons.button / icons.button / iconButton("icon", "Label …", {…}).
var iconButtonCallRe = regexp.MustCompile(`(?:\.button|iconButton)\(\s*["']([\w-]+)["'],\s*["']((?:Delete|Remove|Revoke)\b[^"']*)["'][^{;]*(\{[^}]*\})?`)

// checkIconButtonsDanger: an icon button that deletes or removes is kind
// "danger", like the text buttons above. Returns how many it saw.
func checkIconButtonsDanger(t *testing.T, files []string) int {
	t.Helper()
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.js") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range iconButtonCallRe.FindAllStringSubmatch(string(src), -1) {
			seen++
			if !regexp.MustCompile(`kind:\s*["']danger["']`).MatchString(m[3]) {
				t.Errorf("%s: icon button %q is not kind danger: %s", f, m[2], m[0])
			}
		}
	}
	if seen < 3 {
		t.Fatalf("found only %d delete icon buttons; the icon button scan is broken", seen)
	}
	return seen
}
