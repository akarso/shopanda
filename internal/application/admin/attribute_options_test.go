package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type fakeLanguages struct {
	langs []string
	err   error
	calls int
}

func (f *fakeLanguages) Languages(context.Context) ([]string, error) {
	f.calls++
	return f.langs, f.err
}

func storedAttributesJSON(t *testing.T, repo *mockConfigRepo) string {
	t.Helper()
	raw, err := json.Marshal(repo.store["catalog.attributes"])
	if err != nil {
		t.Fatalf("marshal stored: %v", err)
	}
	return string(raw)
}

func TestAttributeStore_ReadsOldStringOptions(t *testing.T) {
	repo := newMockConfigRepo()
	repo.store["catalog.attributes"] = []interface{}{
		map[string]interface{}{"Code": "color", "Label": "Color", "Type": "select", "Options": []interface{}{"red", "blue"}},
	}
	store := adminApp.NewAttributeStore(repo)
	ctx := context.Background()
	got, err := store.GetAttribute(ctx, "color")
	if err != nil {
		t.Fatalf("GetAttribute: %v", err)
	}
	if !reflect.DeepEqual(got.Options, catalog.AttributeOptionsFromValues("red", "blue")) {
		t.Fatalf("options = %+v", got.Options)
	}
	if err := store.UpdateAttribute(ctx, "color", got); err != nil {
		t.Fatalf("UpdateAttribute: %v", err)
	}
	if s := storedAttributesJSON(t, repo); !strings.Contains(s, `"Options":[{"value":"red"},{"value":"blue"}]`) {
		t.Fatalf("stored = %s, want new shape", s)
	}
}

func TestAttributeStore_SavesOptionLabelsInStoreSpelling(t *testing.T) {
	repo := newMockConfigRepo()
	langs := &fakeLanguages{langs: []string{"de", "pl-PL"}}
	store := adminApp.NewAttributeStore(repo).WithLanguages(langs)
	ctx := context.Background()
	err := store.CreateAttribute(ctx, catalog.Attribute{
		Code: "genre", Label: "Genre", Type: catalog.AttributeTypeSelect,
		Options: []catalog.AttributeOption{
			{Value: " books, magazines ", Label: "Books", Labels: map[string]string{"PL-pl": " Książki ", "DE": "Bücher"}},
			{Value: "film"},
		},
	})
	if err != nil {
		t.Fatalf("CreateAttribute: %v", err)
	}
	got, _ := store.GetAttribute(ctx, "genre")
	want := []catalog.AttributeOption{
		{Value: "books, magazines", Label: "Books", Labels: map[string]string{"pl-PL": "Książki", "de": "Bücher"}},
		{Value: "film"},
	}
	if !reflect.DeepEqual(got.Options, want) {
		t.Fatalf("options = %#v, want %#v", got.Options, want)
	}
	if langs.calls != 1 {
		t.Fatalf("languages read %d times", langs.calls)
	}
}

func TestAttributeStore_RefusesOptionLabelForUnknownLanguage(t *testing.T) {
	repo := newMockConfigRepo()
	store := adminApp.NewAttributeStore(repo).WithLanguages(&fakeLanguages{langs: []string{"pl"}})
	ctx := context.Background()
	attr := catalog.Attribute{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect,
		Options: []catalog.AttributeOption{{Value: "red", Labels: map[string]string{"pl": "Czerwony", "fr": "Rouge"}}}}
	err := store.CreateAttribute(ctx, attr)
	if !adminApp.IsValidationError(err) || !strings.Contains(err.Error(), `"fr"`) {
		t.Fatalf("err = %v, want validation error naming fr", err)
	}
	if _, ok := repo.store["catalog.attributes"]; ok {
		t.Fatal("refused attribute was saved")
	}
	attr.Options[0].Labels = map[string]string{"pl": "Czerwony"}
	if err := store.CreateAttribute(ctx, attr); err != nil {
		t.Fatalf("CreateAttribute: %v", err)
	}
	attr.Options[0].Labels = map[string]string{"fr": "Rouge"}
	if err := store.UpdateAttribute(ctx, "color", attr); !adminApp.IsValidationError(err) {
		t.Fatalf("update err = %v, want validation error", err)
	}
}

func TestAttributeStore_RefusesDuplicateOptionValues(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepo())
	ctx := context.Background()
	attr := catalog.Attribute{Code: "size", Label: "Size", Type: catalog.AttributeTypeSelect,
		Options: catalog.AttributeOptionsFromValues("S", " S ")}
	if err := store.CreateAttribute(ctx, attr); !adminApp.IsValidationError(err) {
		t.Fatalf("create err = %v, want validation error", err)
	}
	attr.Options = catalog.AttributeOptionsFromValues("S")
	if err := store.CreateAttribute(ctx, attr); err != nil {
		t.Fatalf("CreateAttribute: %v", err)
	}
	attr.Options = catalog.AttributeOptionsFromValues("M", "M")
	if err := store.UpdateAttribute(ctx, "size", attr); !adminApp.IsValidationError(err) {
		t.Fatalf("update err = %v, want validation error", err)
	}
}

func TestAttributeStore_LanguagesOnlyReadForLabels(t *testing.T) {
	langs := &fakeLanguages{err: errors.New("stores down")}
	store := adminApp.NewAttributeStore(newMockConfigRepo()).WithLanguages(langs)
	ctx := context.Background()
	attr := catalog.Attribute{Code: "size", Label: "Size", Type: catalog.AttributeTypeSelect,
		Options: []catalog.AttributeOption{{Value: "S", Label: "Small"}}}
	if err := store.CreateAttribute(ctx, attr); err != nil {
		t.Fatalf("CreateAttribute without language labels: %v", err)
	}
	if langs.calls != 0 {
		t.Fatalf("languages read %d times", langs.calls)
	}
	attr.Options[0].Labels = map[string]string{"pl": "Mały"}
	err := store.UpdateAttribute(ctx, "size", attr)
	if err == nil || adminApp.IsValidationError(err) || !strings.Contains(err.Error(), "stores down") {
		t.Fatalf("err = %v, want store language failure", err)
	}
}

func TestAttributeStore_WithoutLanguagesKeepsKeys(t *testing.T) {
	store := adminApp.NewAttributeStore(newMockConfigRepo())
	ctx := context.Background()
	attr := catalog.Attribute{Code: "size", Label: "Size", Type: catalog.AttributeTypeSelect,
		Options: []catalog.AttributeOption{{Value: "S", Labels: map[string]string{"xx": "Small"}}}}
	if err := store.CreateAttribute(ctx, attr); err != nil {
		t.Fatalf("CreateAttribute: %v", err)
	}
	got, _ := store.GetAttribute(ctx, "size")
	if got.Options[0].Labels["xx"] != "Small" {
		t.Fatalf("labels = %v", got.Options[0].Labels)
	}
}

func TestAttributeToFormField_OptionLabels(t *testing.T) {
	field, err := adminApp.AttributeToFormField(catalog.Attribute{
		Code: "size", Label: "Size", Type: catalog.AttributeTypeSelect,
		Options: []catalog.AttributeOption{{Value: "s", Label: "Small", Labels: map[string]string{"pl": "Mały"}}, {Value: "m"}},
	})
	if err != nil {
		t.Fatalf("AttributeToFormField: %v", err)
	}
	if len(field.Options) != 2 || field.Options[0].Value != "s" || field.Options[0].Label != "Small" ||
		field.Options[1].Value != "m" || field.Options[1].Label != "m" {
		t.Fatalf("options = %+v", field.Options)
	}
}

// PR-1948b: a label kept from before a store dropped its language stays;
// a new one for that language is still refused.
func TestAttributeStore_KeepsStoredLabelOfDroppedLanguage(t *testing.T) {
	repo := newMockConfigRepo()
	langs := &fakeLanguages{langs: []string{"pl", "de-AT"}}
	store := adminApp.NewAttributeStore(repo).WithLanguages(langs)
	ctx := context.Background()
	attr := catalog.Attribute{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect,
		Options: []catalog.AttributeOption{
			{Value: "red", Labels: map[string]string{"pl": "Czerwony", "de-AT": "Rot"}},
			{Value: "blue", Labels: map[string]string{"pl": "Niebieski"}},
		}}
	if err := store.CreateAttribute(ctx, attr); err != nil {
		t.Fatalf("CreateAttribute: %v", err)
	}
	langs.langs = []string{"pl"}
	attr.Options[0].Labels = map[string]string{"pl": "Czerwony", "DE-at": "Rot neu"}
	if err := store.UpdateAttribute(ctx, "color", attr); err != nil {
		t.Fatalf("UpdateAttribute keeping de-AT: %v", err)
	}
	got, _ := store.GetAttribute(ctx, "color")
	if got.Options[0].Labels["de-AT"] != "Rot neu" || len(got.Options[0].Labels) != 2 {
		t.Fatalf("labels = %v", got.Options[0].Labels)
	}
	attr.Options[1].Labels = map[string]string{"de-AT": "Blau"}
	if err := store.UpdateAttribute(ctx, "color", attr); !adminApp.IsValidationError(err) {
		t.Fatalf("new label for dropped language: err = %v, want validation error", err)
	}
	if got, _ := store.Languages(ctx); !reflect.DeepEqual(got, []string{"pl"}) {
		t.Fatalf("Languages = %v", got)
	}
	langs.err = errors.New("stores down")
	if _, err := store.Languages(ctx); err == nil || !strings.Contains(err.Error(), "stores down") {
		t.Fatalf("Languages err = %v", err)
	}
}
