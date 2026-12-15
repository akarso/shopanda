package i18n_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

func TestPluralForms(t *testing.T) {
	for lang, want := range map[string][]string{
		"pl":    {"one", "few", "many", "other"},
		"pl-PL": {"one", "few", "many", "other"},
		"en":    {"one", "other"},
		"ja":    {"other"},
		"bad!":  {"other"},
	} {
		if got := i18n.PluralForms(lang); !reflect.DeepEqual(got, want) {
			t.Errorf("PluralForms(%s) = %v, want %v", lang, got, want)
		}
	}
}

func mustPack(t *testing.T, lang string, msgs map[string]i18n.Message) i18n.Pack {
	t.Helper()
	p, err := i18n.NewPack(lang+".yaml", lang, msgs)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheck(t *testing.T) {
	source := mustPack(t, "en", map[string]i18n.Message{
		"Add to cart":    {Text: "Add to cart"},
		"Hello, {name}":  {Text: "Hello, {name}"},
		"Sale":           {Text: "Sale"},
		"Footer":         {Text: "Footer"},
		"{count} item":   {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
		"{count} review": {Plural: map[string]string{"one": "{count} review", "other": "{count} reviews"}},
		"{count} order":  {Plural: map[string]string{"one": "{count} order", "other": "{count} orders"}},
	})
	pack := mustPack(t, "pl", map[string]i18n.Message{
		"Add to cart":   {Text: "Dodaj do koszyka"},
		"Hello, {name}": {Text: "Witaj, {imie}"},
		"Sale":          {Plural: map[string]string{"other": "Promocja"}},
		"{count} item": {Plural: map[string]string{
			"one": "jeden produkt", "few": "{count} produkty", "many": "{count} produktów", "other": "{count} produktu", "two": "{count} x",
		}},
		"{count} review": {Plural: map[string]string{"one": "{count} opinia", "other": "{count} opinii"}},
		"{count} order":  {Text: "{count} zamówień"},
		"Old text":       {Text: "Stary tekst"},
	})
	got := i18n.Check(source, pack)
	var lines []string
	for _, p := range got {
		lines = append(lines, p.String())
	}
	want := []string{
		`error: "Hello, {name}": placeholder {imie} is not in the msgid`,
		`error: "Hello, {name}": placeholder {name} is missing`,
		`error: "Sale": must be a single text, not plural forms`,
		`error: "{count} order": needs plural forms (one, few, many, other)`,
		`error: "{count} review": missing plural forms few, many`,
		`warning: "Footer": missing translation`,
		`warning: "Old text": unused (not in the source)`,
		`warning: "{count} item": plural form "two" is not used by pl`,
	}
	if !reflect.DeepEqual(lines, want) {
		t.Fatalf("Check:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if !i18n.HasErrors(got) {
		t.Fatal("HasErrors = false")
	}
	if i18n.HasErrors(i18n.Check(source, source)) {
		t.Fatalf("source against itself: %v", i18n.Check(source, source))
	}
}
