package i18nfs_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
)

const plPack = `language: pl
messages:
  "Add to cart": "Dodaj do koszyka"
  "{count} item":
    one: "{count} produkt"
    few: "{count} produkty"
    many: "{count} produktów"
    other: "{count} produktu"
`

// PR-2231: a pack file is YAML with language and messages; a message is a
// string or CLDR plural forms.
func TestParsePack(t *testing.T) {
	p, err := i18nfs.ParsePack("pl.yaml", []byte(plPack))
	if err != nil {
		t.Fatal(err)
	}
	if p.Language != "pl" || p.Source != "pl.yaml" || p.Messages["Add to cart"].Text != "Dodaj do koszyka" || p.Messages["{count} item"].Plural["few"] != "{count} produkty" {
		t.Fatalf("pack = %+v", p)
	}
	c := i18n.NewCatalog(i18n.NewPackLayer(p))
	if got := c.Plural("pl", "{count} item", 5); got != "{count} produktów" {
		t.Fatalf("Plural = %q", got)
	}
}

func TestParsePack_Errors(t *testing.T) {
	for _, tc := range []struct {
		name, file, body, want string
	}{
		{"syntax", "pl.yaml", "language: pl\nmessages: [", "pl.yaml"},
		{"unknown key", "pl.yaml", "language: pl\nmesages: {}\n", "mesages"},
		{"no language", "pl.yaml", "messages: {}\n", "language is required"},
		{"file name differs", "de.yaml", "language: pl\nmessages: {}\n", `file name de.yaml does not match language "pl"`},
		{"list value", "pl.yaml", "language: pl\nmessages:\n  \"Cart\": [a, b]\n", `message "Cart": must be a string or plural forms`},
		{"nested value", "pl.yaml", "language: pl\nmessages:\n  \"Cart\":\n    one: {x: y}\n    other: a\n", `message "Cart": plural form "one" must be a string`},
		{"bad form", "pl.yaml", "language: pl\nmessages:\n  \"{count} item\":\n    several: a\n    other: b\n", `unknown plural form "several"`},
		{"duplicate msgid", "pl.yaml", "language: pl\nmessages:\n  \"Cart\": a\n  \"Cart\": b\n", "Cart"},
	} {
		_, err := i18nfs.ParsePack(tc.file, []byte(tc.body))
		if err == nil || !errors.Is(err, i18n.ErrInvalidPack) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), tc.file) {
			t.Errorf("%s: err = %v, want ErrInvalidPack naming %s and %q", tc.name, err, tc.file, tc.want)
		}
	}
	if _, err := i18nfs.ParsePack("pl-PL.yaml", []byte("language: pl-pl\nmessages: {}\n")); err != nil {
		t.Errorf("region file: %v", err)
	}
}

func TestLoadDir(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"pl.yaml":   plPack,
		"de.yaml":   "language: de\nmessages:\n  \"Cart\": \"Warenkorb\"\n",
		"README.md": "not a pack",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	packs, err := i18nfs.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 2 || packs[0].Language != "de" || packs[1].Language != "pl" {
		t.Fatalf("packs = %+v", packs)
	}
	if !strings.HasSuffix(packs[0].Source, filepath.Join(filepath.Base(dir), "de.yaml")) {
		t.Errorf("source = %q, want the file path", packs[0].Source)
	}

	if _, err := i18nfs.LoadDir(filepath.Join(dir, "missing")); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("missing dir: err = %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fr.yaml"), []byte("language: fr\nmessages:\n  \"Cart\": \"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := i18nfs.LoadDir(dir); err == nil || !strings.Contains(err.Error(), "fr.yaml") || !strings.Contains(err.Error(), `"Cart"`) {
		t.Errorf("invalid pack: err = %v, want file and key", err)
	}
}

func TestLoadFS(t *testing.T) {
	fsys := fstest.MapFS{
		"packs/en.yaml": {Data: []byte("language: en\nmessages: {}\n")},
		"packs/pl.yaml": {Data: []byte(plPack)},
	}
	packs, err := i18nfs.LoadFS(fsys, "packs")
	if err != nil || len(packs) != 2 || packs[1].Source != "packs/pl.yaml" {
		t.Fatalf("LoadFS = %+v, %v", packs, err)
	}
}
