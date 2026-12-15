package theme_test

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// visibleAttrs are attributes a shopper sees or hears.
var visibleAttrs = map[string]bool{"aria-label": true, "title": true, "placeholder": true, "alt": true}

// textAllowList is visible text that is the same in every language.
var textAllowList = map[string]bool{}

var (
	templateActionRE = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	englishWordRE    = regexp.MustCompile(`[A-Za-z]{2,}`)
)

// untranslatedText lists visible text in a template that is not inside
// t / tn: text nodes outside script/style, and visibleAttrs values. Template
// actions are removed first, so {{ t "…" }} and {{ .Name }} count as nothing.
func untranslatedText(source string) []string {
	source = templateActionRE.ReplaceAllString(source, " ")
	var out []string
	check := func(where, s string) {
		s = strings.Join(strings.Fields(s), " ")
		if s == "" || textAllowList[s] || !englishWordRE.MatchString(s) {
			return
		}
		out = append(out, where+s)
	}
	z := html.NewTokenizer(strings.NewReader(source))
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data == "script" || tok.Data == "style" {
				skip++
			}
			for _, a := range tok.Attr {
				if visibleAttrs[a.Key] {
					check(a.Key+"=", a.Val)
				}
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "script" || string(name) == "style" {
				if skip > 0 {
					skip--
				}
			}
		case html.TextToken:
			if skip == 0 {
				check("", string(z.Text()))
			}
		}
	}
}

func TestUntranslatedText_Scanner(t *testing.T) {
	src := `<button aria-label="Close" title="{{ t "Close" }}">{{ t "Add to cart" }}</button>
<p>{{ .Name }} · {{ .Price }}</p><p>Hello {{ .Name }}</p><input placeholder="Search">
<script{{ if .Nonce }} nonce="{{ .Nonce }}"{{ end }}>const label = "Not checked";</script><title>{{ define "title" }}Cart{{ end }}</title><span>&times; 42</span>`
	got := untranslatedText(src)
	want := []string{"aria-label=Close", "Hello", "placeholder=Search", "Cart"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// PR-2234: every visible string of the default theme goes through t / tn.
func TestDefaultTheme_NoUntranslatedText(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "themes", "default", "templates")
	files, err := filepath.Glob(filepath.Join(dir, "*.html"))
	if err != nil || len(files) == 0 {
		t.Fatalf("templates: %v %v", files, err)
	}
	sort.Strings(files)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range untranslatedText(string(data)) {
			t.Errorf("%s: untranslated %q (wrap it in t)", filepath.Base(f), s)
		}
	}
}
