package importer_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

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
