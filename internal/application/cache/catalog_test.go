package cache

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// PR-1906c: every tag constructor in the package is in the catalog, and
// the catalog builds the same strings.
func TestClearCatalogTags(t *testing.T) {
	byCode := map[string]CatalogEntry{}
	for _, e := range ClearCatalog().Tags {
		byCode[e.Code] = e
	}
	constructors := map[string]func(string) string{
		"ProductTag":  ProductTag,
		"CategoryTag": CategoryTag,
		"PageTag":     PageTag,
		"CMSTag":      CMSTag,
		"BrandingTag": BrandingTag,
		"IdentityTag": IdentityTag,
		"LanguageTag": LanguageTag,
	}
	codes := map[string]string{
		"ProductTag": "product", "CategoryTag": "category", "PageTag": "page", "CMSTag": "cms",
		"BrandingTag": "branding", "IdentityTag": "identity", "LanguageTag": "lang",
		"ListingTag": "listing", "NavigationTag": "navigation", "HeaderMenuTag": "header", "FooterMenuTag": "footer",
		"RecommendationsTag": "recommendations", "TaxDisplayTag": "tax_display", "StockRulesTag": "stock_rules",
	}
	fixed := map[string]func() string{
		"ListingTag": ListingTag, "NavigationTag": NavigationTag, "HeaderMenuTag": HeaderMenuTag, "FooterMenuTag": FooterMenuTag,
		"RecommendationsTag": RecommendationsTag, "TaxDisplayTag": TaxDisplayTag, "StockRulesTag": StockRulesTag,
	}
	// Helpers that are not a tag family of their own.
	helpers := map[string]bool{"MenuSaveTag": true, "LanguageTags": true, "IsFPCTag": true, "AddPageTags": true, "PageTags": true}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	decl := regexp.MustCompile(`(?m)^func ([A-Z]\w*Tags?)\(`)
	var found []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range decl.FindAllStringSubmatch(string(src), -1) {
			if !helpers[m[1]] {
				found = append(found, m[1])
			}
		}
	}
	sort.Strings(found)
	if len(found) != len(codes) {
		t.Fatalf("tag constructors %v; the catalog test knows %d: add the new one to the catalog", found, len(codes))
	}
	for _, name := range found {
		code, ok := codes[name]
		if !ok {
			t.Fatalf("%s is not in the catalog", name)
		}
		e, ok := byCode[code]
		if !ok {
			t.Fatalf("catalog has no %q for %s", code, name)
		}
		if build, ok := constructors[name]; ok {
			for _, id := range []string{"p1", " Ab-C ", "pl-PL"} {
				if got, want := e.Build(id), build(id); got != want {
					t.Fatalf("%s Build(%q) = %q, want %q", code, id, got, want)
				}
			}
			if e.Build(" ") != "" || build(" ") != "" {
				t.Fatalf("%s: a blank id builds no tag", code)
			}
		} else if got, want := e.Build("ignored"), fixed[name](); got != want || e.Value != want {
			t.Fatalf("%s = %q, want %q", code, got, want)
		}
		if !IsFPCTag(e.Build("x")) {
			t.Fatalf("%s builds a tag the shop does not treat as a page tag", code)
		}
	}
	if len(byCode) != len(codes) {
		t.Fatalf("catalog has %d tags, constructors %d", len(byCode), len(codes))
	}
	checkEntries(t, ClearCatalog().Tags)
}

// PR-1906c: the prefixes are the ones the core writes.
func TestClearCatalogPrefixes(t *testing.T) {
	byCode := map[string]CatalogEntry{}
	for _, e := range ClearCatalog().Prefixes {
		byCode[e.Code] = e
	}
	if len(byCode) != 3 {
		t.Fatalf("prefixes = %+v", ClearCatalog().Prefixes)
	}
	if byCode["pages"].Build("") != fpcKeyPrefix || !strings.HasPrefix(Key("/", "/", "", Vary{}), byCode["pages"].Value) {
		t.Fatalf("pages = %+v", byCode["pages"])
	}
	if got := byCode["product"].Build(" p1 "); got != ProductKeyPrefix("p1") {
		t.Fatalf("product prefix = %q", got)
	}
	if byCode["product"].Build("") != "" {
		t.Fatal("no product, no prefix")
	}
	src, err := os.ReadFile("../auth/lockout.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const lockoutCachePrefix = "([^"]+)"`).FindStringSubmatch(string(src))
	if m == nil || byCode["lockout"].Value != m[1] {
		t.Fatalf("lockout prefix %q, auth uses %v", byCode["lockout"].Value, m)
	}
	checkEntries(t, ClearCatalog().Prefixes)
}

func checkEntries(t *testing.T, entries []CatalogEntry) {
	t.Helper()
	labels := map[string]bool{}
	codes := map[string]bool{}
	for _, e := range entries {
		if e.Label == "" || e.Description == "" || labels[e.Label] || codes[e.Code] {
			t.Fatalf("entry %+v: label and description needed, code and label unique", e)
		}
		labels[e.Label], codes[e.Code] = true, true
		built := e.Picker != ""
		if built == (e.Value != "") || built != (e.Prefix != "") {
			t.Fatalf("entry %+v: either a fixed value, or a picker with a prefix", e)
		}
	}
}

func TestCatalogEntryBuild(t *testing.T) {
	e := CatalogEntry{Prefix: "a:", Suffix: ":", Picker: PickerProduct}
	if got := e.Build(" X "); got != "a:X:" {
		t.Fatalf("Build = %q", got)
	}
	e.LowerCaseID = true
	if got := e.Build("X"); got != "a:x:" {
		t.Fatalf("lower-case Build = %q", got)
	}
	if got := (CatalogEntry{Value: "v", Prefix: "p"}).Build("x"); got != "v" {
		t.Fatalf("fixed Build = %q", got)
	}
}
