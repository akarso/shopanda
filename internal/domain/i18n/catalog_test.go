package i18n_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

func pack(t *testing.T, lang string, msgs map[string]i18n.Message) i18n.Pack {
	t.Helper()
	p, err := i18n.NewPack("test-"+lang, lang, msgs)
	if err != nil {
		t.Fatalf("NewPack(%s): %v", lang, err)
	}
	return p
}

// PR-2231: layers in precedence order, each language through the chain
// pl-PL → pl, then the msgid.
func TestCatalog_LookupPrecedenceAndChain(t *testing.T) {
	core := i18n.NewPackLayer(
		pack(t, "pl", map[string]i18n.Message{"Add to cart": {Text: "Dodaj do koszyka"}, "Cart": {Text: "Koszyk"}}),
		pack(t, "pl-PL", map[string]i18n.Message{"Search": {Text: "Szukaj (PL)"}}),
	)
	installed := i18n.NewPackLayer(pack(t, "pl", map[string]i18n.Message{"Cart": {Text: "Koszyk zakupów"}}))
	c := i18n.NewCatalog(installed, core)

	for _, tc := range []struct{ lang, msgid, want string }{
		{"pl", "Cart", "Koszyk zakupów"},             // higher layer wins
		{"pl", "Add to cart", "Dodaj do koszyka"},    // misses through to core
		{"pl-PL", "Add to cart", "Dodaj do koszyka"}, // region → base language
		{"pl-PL", "Search", "Szukaj (PL)"},
		{"pl", "Search", "Search"}, // pl-PL text is not used for pl
		{"de", "Cart", "Cart"},     // no pack → msgid
		{"", "Cart", "Cart"},
		{"PL-pl", "Search", "Szukaj (PL)"}, // case-insensitive tag
	} {
		if got := c.Lookup(tc.lang, tc.msgid); got != tc.want {
			t.Errorf("Lookup(%q, %q) = %q, want %q", tc.lang, tc.msgid, got, tc.want)
		}
	}
	var nilCatalog *i18n.Catalog
	if got := nilCatalog.Lookup("pl", "Cart"); got != "Cart" {
		t.Errorf("nil catalog = %q, want the msgid", got)
	}
}

// CLDR plural categories: Polish one/few/many/other, English one/other.
func TestCatalog_Plural(t *testing.T) {
	c := i18n.NewCatalog(i18n.NewPackLayer(
		pack(t, "pl", map[string]i18n.Message{"{count} item": {Plural: map[string]string{
			"one": "{count} produkt", "few": "{count} produkty", "many": "{count} produktów", "other": "{count} produktu",
		}}}),
		pack(t, "en", map[string]i18n.Message{"{count} item": {Plural: map[string]string{
			"one": "{count} item", "other": "{count} items",
		}}}),
		pack(t, "de", map[string]i18n.Message{"{count} item": {Plural: map[string]string{"other": "{count} Artikel"}}}),
	))
	for _, tc := range []struct {
		lang string
		n    int
		want string
	}{
		{"pl", 1, "{count} produkt"},
		{"pl", 2, "{count} produkty"},
		{"pl", 4, "{count} produkty"},
		{"pl", 5, "{count} produktów"},
		{"pl", 12, "{count} produktów"},
		{"pl", 22, "{count} produkty"},
		{"pl", 0, "{count} produktów"},
		{"en", 1, "{count} item"},
		{"en", 2, "{count} items"},
		{"en-GB", 0, "{count} items"},
		{"de", 1, "{count} Artikel"}, // missing form → other
		{"fr", 3, "{count} item"},    // no pack → msgid
	} {
		if got := c.Plural(tc.lang, "{count} item", tc.n); got != tc.want {
			t.Errorf("Plural(%q, %d) = %q, want %q", tc.lang, tc.n, got, tc.want)
		}
	}
	// A plain message used as a plural is its text for every n.
	plain := i18n.NewCatalog(i18n.NewPackLayer(pack(t, "pl", map[string]i18n.Message{"Items": {Text: "Produkty"}})))
	if got := plain.Plural("pl", "Items", 5); got != "Produkty" {
		t.Errorf("plain as plural = %q", got)
	}
	// Lookup of a plural message gives its other form.
	if got := c.Lookup("pl", "{count} item"); got != "{count} produktu" {
		t.Errorf("Lookup of plural = %q", got)
	}
}

func TestNewPack_Validation(t *testing.T) {
	for _, tc := range []struct {
		name string
		lang string
		msgs map[string]i18n.Message
		want string
	}{
		{"bad language", "x!", nil, `language "x!"`},
		{"blank msgid", "pl", map[string]i18n.Message{" ": {Text: "a"}}, "empty msgid"},
		{"empty text", "pl", map[string]i18n.Message{"Cart": {}}, `message "Cart": empty`},
		{"text and plural", "pl", map[string]i18n.Message{"Cart": {Text: "a", Plural: map[string]string{"other": "b"}}}, `message "Cart": both`},
		{"unknown form", "pl", map[string]i18n.Message{"{count} item": {Plural: map[string]string{"other": "a", "several": "b"}}}, `unknown plural form "several"`},
		{"no other", "pl", map[string]i18n.Message{"{count} item": {Plural: map[string]string{"one": "a"}}}, `plural form "other" is required`},
		{"empty form", "pl", map[string]i18n.Message{"{count} item": {Plural: map[string]string{"other": ""}}}, `plural form "other" is empty`},
	} {
		_, err := i18n.NewPack("shop.yaml", tc.lang, tc.msgs)
		if err == nil || !errors.Is(err, i18n.ErrInvalidPack) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "shop.yaml") {
			t.Errorf("%s: err = %v, want ErrInvalidPack naming shop.yaml and %q", tc.name, err, tc.want)
		}
	}
	p, err := i18n.NewPack("pl.yaml", "pl-pl", nil)
	if err != nil || p.Language != "pl-PL" {
		t.Fatalf("canonical language = %q, %v", p.Language, err)
	}
}

// Two packs for one language in one layer: the later one wins per msgid.
func TestNewPackLayer_LaterPackWins(t *testing.T) {
	layer := i18n.NewPackLayer(
		pack(t, "pl", map[string]i18n.Message{"Cart": {Text: "A"}, "Search": {Text: "Szukaj"}}),
		pack(t, "pl", map[string]i18n.Message{"Cart": {Text: "B"}}),
	)
	c := i18n.NewCatalog(layer)
	if c.Lookup("pl", "Cart") != "B" || c.Lookup("pl", "Search") != "Szukaj" {
		t.Fatalf("got %q %q", c.Lookup("pl", "Cart"), c.Lookup("pl", "Search"))
	}
	if got := layer.Languages(); len(got) != 1 || got[0] != "pl" {
		t.Fatalf("Languages = %v", got)
	}
}

// PR-2235: a theme layer goes on top of the shop catalog.
func TestCatalog_WithLayer(t *testing.T) {
	core, err := i18n.NewPack("core/pl.yaml", "pl", map[string]i18n.Message{
		"Cart": {Text: "Koszyk"}, "Home": {Text: "Strona główna"},
	})
	if err != nil {
		t.Fatal(err)
	}
	themePack, err := i18n.NewPack("theme/pl.yaml", "pl", map[string]i18n.Message{"Cart": {Text: "Twój koszyk"}})
	if err != nil {
		t.Fatal(err)
	}
	base := i18n.NewCatalog(i18n.NewPackLayer(core))
	layered := base.WithLayer(i18n.NewPackLayer(themePack))
	if got := layered.Lookup("pl", "Cart"); got != "Twój koszyk" {
		t.Errorf("theme layer: %q", got)
	}
	if got := layered.Lookup("pl-PL", "Home"); got != "Strona główna" {
		t.Errorf("falls through to base: %q", got)
	}
	if got := base.Lookup("pl", "Cart"); got != "Koszyk" {
		t.Errorf("base unchanged: %q", got)
	}
	var none *i18n.Catalog
	if got := none.WithLayer(i18n.NewPackLayer(themePack)).Lookup("pl", "Cart"); got != "Twój koszyk" {
		t.Errorf("nil base: %q", got)
	}
}
