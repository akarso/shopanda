package importer_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// PR-1948: the CSV carries values only, so an import keeps the stored labels
// of the values it lists.
func TestAttrImport_KeepsStoredOptionLabels(t *testing.T) {
	repo := newMockConfigRepoForAttrImport()
	repo.store["catalog.attributes"] = []catalog.Attribute{
		{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect, Options: []catalog.AttributeOption{
			{Value: "red", Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
			{Value: "gone", Label: "Gone"},
		}},
		{Code: "size", Label: "Size", Type: catalog.AttributeTypeSelect, Options: []catalog.AttributeOption{{Value: "blue", Label: "Not this attribute"}}},
	}
	imp := importer.NewAttributeImporter(repo)
	csv := "code,label,type,options\ncolor,Color,select,\"blue, red\"\nsize,Size,select,S\n"
	if _, err := imp.Import(context.Background(), strings.NewReader(csv)); err != nil {
		t.Fatalf("Import: %v", err)
	}
	saved, ok := repo.store["catalog.attributes"].([]catalog.Attribute)
	if !ok || len(saved) != 2 {
		t.Fatalf("saved = %#v", repo.store["catalog.attributes"])
	}
	want := []catalog.AttributeOption{{Value: "blue"}, {Value: "red", Label: "Red", Labels: map[string]string{"pl": "Czerwony"}}}
	if !reflect.DeepEqual(saved[0].Options, want) {
		t.Fatalf("color options = %#v, want %#v", saved[0].Options, want)
	}
	if !reflect.DeepEqual(saved[1].Options, catalog.AttributeOptionsFromValues("S")) {
		t.Fatalf("size options = %#v", saved[1].Options)
	}
}

func TestAttrImport_ReadsOldStoredOptions(t *testing.T) {
	repo := newMockConfigRepoForAttrImport()
	repo.store["catalog.attributes"] = []interface{}{
		map[string]interface{}{"Code": "color", "Label": "Color", "Type": "select", "Options": []interface{}{"red"}},
	}
	imp := importer.NewAttributeImporter(repo)
	if _, err := imp.Import(context.Background(), strings.NewReader("code,label,type,options\ncolor,Color,select,red\n")); err != nil {
		t.Fatalf("Import: %v", err)
	}
	saved := repo.store["catalog.attributes"].([]catalog.Attribute)
	if !reflect.DeepEqual(saved[0].Options, catalog.AttributeOptionsFromValues("red")) {
		t.Fatalf("options = %#v", saved[0].Options)
	}
}

type importLanguages struct {
	langs []string
	err   error
}

func (l importLanguages) Languages(context.Context) ([]string, error) { return l.langs, l.err }

func importAttrs(t *testing.T, repo *mockConfigRepoForAttrImport, imp *importer.AttributeImporter, csv string) *importer.AttributeResult {
	t.Helper()
	result, err := imp.Import(context.Background(), strings.NewReader(csv))
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return result
}

func savedOptions(t *testing.T, repo *mockConfigRepoForAttrImport, code string) []catalog.AttributeOption {
	t.Helper()
	saved, ok := repo.store["catalog.attributes"].([]catalog.Attribute)
	if !ok {
		t.Fatalf("saved = %#v", repo.store["catalog.attributes"])
	}
	for _, a := range saved {
		if a.Code == code {
			return a.Options
		}
	}
	t.Fatalf("%s not saved", code)
	return nil
}

// PR-1948c: option rows with labels and commas in values.
func TestAttrImport_OptionRowsWithLabels(t *testing.T) {
	repo := newMockConfigRepoForAttrImport()
	repo.store["catalog.attributes"] = []catalog.Attribute{
		{Code: "genre", Label: "Genre", Type: catalog.AttributeTypeSelect, Options: []catalog.AttributeOption{
			{Value: "vinyl", Label: "Vinyl", Labels: map[string]string{"pl": "Winyl"}},
			{Value: "film", Label: "Film", Labels: map[string]string{"pl": "Film PL", "en-GB": "Old"}},
		}},
	}
	imp := importer.NewAttributeImporter(repo).WithLanguages(importLanguages{langs: []string{"de", "pl"}})
	csv := "code,label,type,options\n" +
		"genre,Genre,select,\"vinyl|books, magazines::Books::PL=Książki::de=Bücher|film::|cd::::pl=Płyta\"\n" +
		"single,Single,select,\"a, b|\"\n" +
		"same,Same,select,\"x::x|y::Y::de=y\"\n"
	result := importAttrs(t, repo, imp, csv)
	if len(result.Errors) != 0 || result.Attributes != 3 {
		t.Fatalf("result = %+v", result)
	}
	want := []catalog.AttributeOption{
		{Value: "vinyl", Label: "Vinyl", Labels: map[string]string{"pl": "Winyl"}},
		{Value: "books, magazines", Label: "Books", Labels: map[string]string{"pl": "Książki", "de": "Bücher"}},
		{Value: "film"},
		{Value: "cd", Labels: map[string]string{"pl": "Płyta"}},
	}
	if got := savedOptions(t, repo, "genre"); !reflect.DeepEqual(got, want) {
		t.Fatalf("genre = %#v\nwant   %#v", got, want)
	}
	if got := savedOptions(t, repo, "same"); !reflect.DeepEqual(got, []catalog.AttributeOption{{Value: "x"}, {Value: "y", Label: "Y", Labels: map[string]string{"de": "y"}}}) {
		t.Fatalf("same = %#v, want a label equal to its value dropped", got)
	}
	if got := savedOptions(t, repo, "single"); !reflect.DeepEqual(got, catalog.AttributeOptionsFromValues("a, b")) {
		t.Fatalf("single = %#v", got)
	}
}

func TestAttrImport_OptionRowErrors(t *testing.T) {
	stored := []catalog.Attribute{{Code: "genre", Label: "Genre", Type: catalog.AttributeTypeSelect, Options: []catalog.AttributeOption{
		{Value: "vinyl", Labels: map[string]string{"en-GB": "Vinyl GB"}},
	}}}
	cases := map[string]string{
		"genre,Genre,select,\"a|b|a\"\n":                `line 2: options: option value "a" is used twice`,
		"genre,Genre,select,\"a::A::fr=Rouge\"\n":       `line 2: options: option "a" has a label for "fr", which no store offers`,
		"genre,Genre,select,\"vinyl::V::fr=Rouge\"\n":   `which no store offers`,
		"genre,Genre,select,\"a::A::pl\"\n":             `line 2: options: option "a": "pl" is not language=label`,
		"genre,Genre,select,\"::A|b\"\n":                `line 2: options: an option has labels but no value`,
		"genre,Genre,select,\"a::" + long201() + "\"\n": `label is longer than 200 characters`,
	}
	for row, want := range cases {
		repo := newMockConfigRepoForAttrImport()
		repo.store["catalog.attributes"] = stored
		imp := importer.NewAttributeImporter(repo).WithLanguages(importLanguages{langs: []string{"pl"}})
		result := importAttrs(t, repo, imp, "code,label,type,options\n"+row)
		if result.Skipped != 1 || len(result.Errors) != 1 || !strings.Contains(result.Errors[0], want) {
			t.Errorf("%q: result = %+v, want %q", row, result, want)
		}
		if saved, _ := repo.store["catalog.attributes"].([]catalog.Attribute); len(saved) != 0 {
			t.Errorf("%q: the refused row was kept: %#v", row, saved)
		}
	}
}

func long201() string { return strings.Repeat("x", 201) }

func TestAttrImport_KeepsLabelOfDroppedLanguage(t *testing.T) {
	repo := newMockConfigRepoForAttrImport()
	repo.store["catalog.attributes"] = []catalog.Attribute{{Code: "genre", Label: "Genre", Type: catalog.AttributeTypeSelect, Options: []catalog.AttributeOption{
		{Value: "vinyl", Labels: map[string]string{"en-GB": "Vinyl GB"}},
	}}}
	imp := importer.NewAttributeImporter(repo).WithLanguages(importLanguages{langs: []string{"pl"}})
	result := importAttrs(t, repo, imp, "code,label,type,options\ngenre,Genre,select,\"vinyl::::EN-gb=Vinyl new::pl=Winyl|cd\"\n")
	if len(result.Errors) != 0 {
		t.Fatalf("errors = %v", result.Errors)
	}
	want := []catalog.AttributeOption{{Value: "vinyl", Labels: map[string]string{"en-GB": "Vinyl new", "pl": "Winyl"}}, {Value: "cd"}}
	if got := savedOptions(t, repo, "genre"); !reflect.DeepEqual(got, want) {
		t.Fatalf("options = %#v", got)
	}
}

func TestAttrImport_StoreLanguages(t *testing.T) {
	repo := newMockConfigRepoForAttrImport()
	imp := importer.NewAttributeImporter(repo).WithLanguages(importLanguages{err: errors.New("stores down")})
	if _, err := imp.Import(context.Background(), strings.NewReader("code,label,type\nc,C,text\n")); err == nil || !strings.Contains(err.Error(), "stores down") {
		t.Fatalf("err = %v", err)
	}
	if _, ok := repo.store["catalog.attributes"]; ok {
		t.Fatal("saved after a store language error")
	}

	repo = newMockConfigRepoForAttrImport()
	result := importAttrs(t, repo, importer.NewAttributeImporter(repo).WithLanguages(importLanguages{}), "code,label,type,options\nc,C,select,\"a::A::pl=P\"\nd,D,select,b::B\n")
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], `"pl", which no store offers`) {
		t.Fatalf("no stores: errors = %v", result.Errors)
	}

	repo = newMockConfigRepoForAttrImport()
	result = importAttrs(t, repo, importer.NewAttributeImporter(repo), "code,label,type,options\nc,C,select,\"a::A::xx=P\"\n")
	if len(result.Errors) != 0 || savedOptions(t, repo, "c")[0].Labels["xx"] != "P" {
		t.Fatalf("without a language source: %+v", result)
	}
}

// Export then import gives the same options, commas, labels and escapes included.
func TestAttrExportImport_OptionRowsRoundTrip(t *testing.T) {
	opts := []catalog.AttributeOption{
		{Value: "books, magazines", Label: "Books", Labels: map[string]string{"pl": "Książki", "de": "Bücher"}},
		{Value: "a|b::c", Label: `x\y:`},
		{Value: "vinyl"},
	}
	src := newMockConfigRepoForAttrImport()
	src.store["catalog.attributes"] = []catalog.Attribute{
		{Code: "genre", Label: "Genre", Type: catalog.AttributeTypeSelect, Options: opts},
		{Code: "one", Label: "One", Type: catalog.AttributeTypeSelect, Options: catalog.AttributeOptionsFromValues("x, y")},
	}
	var buf bytes.Buffer
	if _, err := exporter.NewAttributeExporter(src).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	dst := newMockConfigRepoForAttrImport()
	result := importAttrs(t, dst, importer.NewAttributeImporter(dst).WithLanguages(importLanguages{langs: []string{"de", "pl"}}), buf.String())
	if len(result.Errors) != 0 {
		t.Fatalf("errors = %v\n%s", result.Errors, buf.String())
	}
	if got := savedOptions(t, dst, "genre"); !reflect.DeepEqual(got, opts) {
		t.Fatalf("genre = %#v\nfile:\n%s", got, buf.String())
	}
	if got := savedOptions(t, dst, "one"); !reflect.DeepEqual(got, catalog.AttributeOptionsFromValues("x, y")) {
		t.Fatalf("one = %#v\nfile:\n%s", got, buf.String())
	}
}
