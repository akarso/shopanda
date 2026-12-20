package admin_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// developerWords are terms visible admin text must not use (PR-1906d): the
// merchant needs to know what to do, not how the admin was built.
var developerWords = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`Magento|WooCommerce|Shopify|PrestaShop`), "another product's name"},
	{regexp.MustCompile(`\bPR-\d+`), "a PR number"},
	{regexp.MustCompile(`\bPhase \d+`), "a phase name"},
	{regexp.MustCompile(`RBAC`), "RBAC"},
	{regexp.MustCompile(`\bL[12]\b`), "L1 / L2 (only as a bracketed name on the Cache screen)"},
	{regexp.MustCompile(`\bFPC\b`), "FPC"},
	{regexp.MustCompile(`(?i)minor units?\b`), "minor units"},
	{regexp.MustCompile(`(?i)basis points|\bbps\b`), "basis points"},
}

// developerWordExceptions: key is a substring of the visible string.
var developerWordExceptions = map[string]string{
	"memory cache (L1)": "Cache screen: technical name in brackets for operators",
	"Shared cache (L2)": "Cache screen: technical name in brackets for operators",
}

var (
	jsStringRe    = regexp.MustCompile(`'(?:[^'\\]|\\.)*'|"(?:[^"\\]|\\.)*"`)
	htmlCommentRe = regexp.MustCompile(`(?s)<!--.*?-->`)
)

func checkVisibleText(t *testing.T, where, text string, used map[string]bool) {
	t.Helper()
	for _, w := range developerWords {
		if !w.re.MatchString(text) {
			continue
		}
		excepted := false
		for key := range developerWordExceptions {
			if strings.Contains(text, key) {
				used[key] = true
				excepted = true
			}
		}
		if !excepted {
			t.Errorf("%s: visible admin text uses %s: %s", where, w.what, text)
		}
	}
}

func TestAdminVisibleTextHasNoDeveloperWords(t *testing.T) {
	used := map[string]bool{}
	files, err := filepath.Glob(filepath.Join("dist", "*.js"))
	if err != nil {
		t.Fatal(err)
	}
	strs := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.js") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if jsCommentLine.MatchString(line) {
				continue
			}
			for _, s := range jsStringRe.FindAllString(line, -1) {
				strs++
				checkVisibleText(t, f+":"+strconv.Itoa(i+1), s, used)
			}
		}
	}
	if strs < 1000 {
		t.Fatalf("found only %d strings; the scan is broken", strs)
	}
	index, err := os.ReadFile(filepath.Join("dist", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(htmlCommentRe.ReplaceAllString(string(index), ""), "\n") {
		checkVisibleText(t, "dist/index.html:"+strconv.Itoa(i+1), line, used)
	}
	for key, why := range developerWordExceptions {
		if !used[key] {
			t.Errorf("exception %q (%s) matches no text; drop it", key, why)
		}
	}
}
