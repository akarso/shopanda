package i18n_test

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

// PR-2239: merchant overrides sit above every layer, theme packs included.
func TestCatalog_OverridesAboveThemeLayer(t *testing.T) {
	core := mustPack(t, "pl", map[string]i18n.Message{
		"Add to cart": {Text: "Dodaj do koszyka"},
		"Close":       {Text: "Zamknij"},
	})
	themePack := mustPack(t, "pl", map[string]i18n.Message{
		"Add to cart": {Text: "Do koszyka"},
		"Close":       {Text: "Zamknij okno"},
	})
	overrides := i18n.NewOverrideLayer()
	overrides.Replace(map[string]map[string]i18n.Message{
		"pl": {"Add to cart": {Text: "Kup teraz"}},
	})
	shop := i18n.NewCatalog(i18n.NewPackLayer(core)).WithOverrides(overrides)
	themed := shop.WithLayer(i18n.NewPackLayer(themePack))

	if got := themed.Lookup("pl-PL", "Add to cart"); got != "Kup teraz" {
		t.Errorf("override: got %q, want Kup teraz", got)
	}
	if got := themed.Lookup("pl", "Close"); got != "Zamknij okno" {
		t.Errorf("no override: got %q, want the theme text", got)
	}
	if got := shop.Lookup("pl", "Add to cart"); got != "Kup teraz" {
		t.Errorf("shop catalog: got %q, want Kup teraz", got)
	}

	overrides.Replace(nil)
	if got := themed.Lookup("pl", "Add to cart"); got != "Do koszyka" {
		t.Errorf("after removal: got %q, want the theme text", got)
	}
}

func TestOverrideLayer_HasUsesLanguageChain(t *testing.T) {
	l := i18n.NewOverrideLayer()
	l.Replace(map[string]map[string]i18n.Message{"PL": {"Close": {Text: "Zamknij"}}})
	if !l.Has("pl-PL", "Close") || !l.Has("pl", "Close") {
		t.Error("Has: want the override for pl and pl-PL")
	}
	if l.Has("de", "Close") || l.Has("pl", "Open") {
		t.Error("Has: other language or msgid must miss")
	}
	var nilLayer *i18n.OverrideLayer
	if nilLayer.Has("pl", "Close") {
		t.Error("nil layer must miss")
	}
}

func TestOverrideValue_RoundTrip(t *testing.T) {
	plain := i18n.Message{Text: "Kup teraz"}
	v, err := i18n.EncodeOverride(plain)
	if err != nil || v != "Kup teraz" {
		t.Fatalf("encode plain: %q %v", v, err)
	}
	got, err := i18n.DecodeOverride(i18n.Message{Text: "Add to cart"}, v)
	if err != nil || got.Text != "Kup teraz" {
		t.Fatalf("decode plain: %+v %v", got, err)
	}

	forms := i18n.Message{Plural: map[string]string{"one": "{count} rzecz", "other": "{count} rzeczy"}}
	v, err = i18n.EncodeOverride(forms)
	if err != nil {
		t.Fatal(err)
	}
	src := i18n.Message{Plural: map[string]string{"one": "{count} item", "other": "{count} items"}}
	got, err = i18n.DecodeOverride(src, v)
	if err != nil || got.Plural["one"] != "{count} rzecz" || got.Plural["other"] != "{count} rzeczy" {
		t.Fatalf("decode plural: %+v %v", got, err)
	}
	if _, err := i18n.DecodeOverride(src, "not json"); err == nil {
		t.Error("plural source with a plain value: want an error")
	}
}

func TestCheckOverride(t *testing.T) {
	plain := i18n.Message{Text: "Hello, {name}"}
	counted := i18n.Message{Plural: map[string]string{"one": "{count} item", "other": "{count} items"}}
	for _, tc := range []struct {
		name, lang, msgid string
		src, m            i18n.Message
		want              string // substring of the problems, "" = ok
	}{
		{"plain ok", "pl", "Hello, {name}", plain, i18n.Message{Text: "Cześć, {name}"}, ""},
		{"placeholder missing", "pl", "Hello, {name}", plain, i18n.Message{Text: "Cześć"}, "placeholder {name} is missing"},
		{"unknown placeholder", "pl", "Hello, {name}", plain, i18n.Message{Text: "Cześć, {imie}"}, "{imie} is not in the msgid"},
		{"plural for plain", "pl", "Hello, {name}", plain, i18n.Message{Plural: map[string]string{"other": "x {name}"}}, "single text"},
		{"plural ok", "pl", "{count} item", counted, i18n.Message{Plural: map[string]string{
			"one": "{count} produkt", "few": "{count} produkty", "many": "{count} produktów", "other": "{count} produktu"}}, ""},
		{"plural forms missing", "pl", "{count} item", counted, i18n.Message{Plural: map[string]string{"one": "1", "other": "{count}"}}, "missing plural forms few, many"},
		{"form not used", "en", "{count} item", counted, i18n.Message{Plural: map[string]string{"one": "a", "few": "b", "other": "{count}"}}, `plural form "few" is not used`},
		{"empty text", "pl", "Hello, {name}", plain, i18n.Message{Text: "  "}, "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			problems := i18n.CheckOverride(tc.lang, tc.msgid, tc.src, tc.m)
			var b strings.Builder
			for _, p := range problems {
				b.WriteString(p.Detail + "; ")
			}
			if tc.want == "" {
				if len(problems) > 0 {
					t.Fatalf("want no problems, got %s", b.String())
				}
				return
			}
			if !strings.Contains(b.String(), tc.want) {
				t.Fatalf("want %q in %s", tc.want, b.String())
			}
		})
	}
}
