package templates_test

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/akarso/shopanda/templates"
)

var (
	actionRE      = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	englishWordRE = regexp.MustCompile(`[A-Za-z]{2,}`)
	visibleAttrs  = map[string]bool{"alt": true, "title": true, "aria-label": true}
)

// untranslated lists visible text outside t / tn in an email file: the
// subject line, text nodes outside <style>, and visible attributes. Template
// actions are removed first. (Same rule as the default theme's test, PR-2234.)
func untranslated(src string) []string {
	var out []string
	check := func(where, s string) {
		s = strings.Join(strings.Fields(actionRE.ReplaceAllString(s, " ")), " ")
		if s != "" && englishWordRE.MatchString(s) {
			out = append(out, where+s)
		}
	}
	if first, rest, ok := strings.Cut(src, "\n"); ok && strings.HasPrefix(strings.TrimSpace(first), "<!-- Subject:") {
		subject := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(first), "<!-- Subject:"), "-->")
		check("subject: ", subject)
		src = rest
	}
	z := html.NewTokenizer(strings.NewReader(actionRE.ReplaceAllString(src, " ")))
	skip := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			if tok.Data == "style" {
				skip++
			}
			for _, a := range tok.Attr {
				if visibleAttrs[a.Key] {
					check(a.Key+"=", a.Val)
				}
			}
		case html.EndTagToken:
			if name, _ := z.TagName(); string(name) == "style" && skip > 0 {
				skip--
			}
		case html.TextToken:
			if skip == 0 {
				check("", string(z.Text()))
			}
		}
	}
}

func TestUntranslated_Scanner(t *testing.T) {
	src := "<!-- Subject: Order {{.Data.ID}} -->\n<h1>{{ t \"Hi\" }}</h1><p>Total: {{ .Data.Total }}</p><style>p { color: red }</style><img alt=\"Logo\">"
	got := strings.Join(untranslated(src), "|")
	if want := "subject: Order|Total:|alt=Logo"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// PR-2237: every default email writes its text through t / tn, so a
// language pack translates it.
func TestDefaultEmails_NoUntranslatedText(t *testing.T) {
	files, err := fs.Glob(templates.Emails, templates.EmailsDir+"/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("emails: %v %v", files, err)
	}
	for _, f := range files {
		data, err := fs.ReadFile(templates.Emails, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range untranslated(string(data)) {
			t.Errorf("%s: untranslated %q (wrap it in t)", f, s)
		}
	}
}
