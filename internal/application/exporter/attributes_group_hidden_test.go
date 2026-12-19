package exporter_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// PR-2133: attribute export writes the group's Hidden flag as group_hidden.
func TestAttrExport_GroupHidden(t *testing.T) {
	repo := newMockConfigRepoForAttrExport()
	repo.store["catalog.attributes"] = []catalog.Attribute{
		{Code: "ean", Label: "EAN", Type: catalog.AttributeTypeText},
		{Code: "size", Label: "Size", Type: catalog.AttributeTypeText},
		{Code: "note", Label: "Note", Type: catalog.AttributeTypeText},
	}
	repo.store["catalog.attribute_groups"] = []catalog.AttributeGroup{
		{Code: "physical", Label: "Physical", Attributes: []string{"ean"}, Hidden: true},
		{Code: "apparel", Label: "Apparel", Attributes: []string{"size"}},
	}
	var buf bytes.Buffer
	if _, err := exporter.NewAttributeExporter(repo).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	exported := buf.Bytes()
	records := parseCSV(t, bytes.NewBuffer(exported))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	idx, ok := col["group_hidden"]
	if !ok {
		t.Fatalf("header = %v, want group_hidden", records[0])
	}
	want := map[string]string{"ean": "true", "size": "false", "note": ""}
	for _, r := range records[1:] {
		if r[idx] != want[r[col["code"]]] {
			t.Fatalf("%s group_hidden = %q, want %q", r[col["code"]], r[idx], want[r[col["code"]]])
		}
	}

	dst := newMockConfigRepoForAttrExport()
	if res, err := importer.NewAttributeImporter(dst).Import(context.Background(), bytes.NewReader(exported)); err != nil || len(res.Errors) > 0 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	for _, g := range dst.store["catalog.attribute_groups"].([]catalog.AttributeGroup) {
		if g.Hidden != (g.Code == "physical") {
			t.Fatalf("round trip group %s hidden = %v", g.Code, g.Hidden)
		}
	}
}

// PR-2157b: attribute export writes group_per_product; the file imports
// back to the same choice.
func TestAttrExport_GroupPerProduct(t *testing.T) {
	repo := newMockConfigRepoForAttrExport()
	repo.store["catalog.attributes"] = []catalog.Attribute{
		{Code: "ean", Label: "EAN", Type: catalog.AttributeTypeText},
		{Code: "size", Label: "Size", Type: catalog.AttributeTypeText},
		{Code: "note", Label: "Note", Type: catalog.AttributeTypeText},
	}
	repo.store["catalog.attribute_groups"] = []catalog.AttributeGroup{
		{Code: "basic", Label: "Basic", Attributes: []string{"ean"}},
		{Code: "apparel", Label: "Apparel", Attributes: []string{"size"}, PerProduct: true},
	}
	var buf bytes.Buffer
	if _, err := exporter.NewAttributeExporter(repo).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	exported := buf.Bytes()
	records := parseCSV(t, bytes.NewBuffer(exported))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	idx, ok := col["group_per_product"]
	if !ok {
		t.Fatalf("header = %v, want group_per_product", records[0])
	}
	want := map[string]string{"ean": "false", "size": "true", "note": ""}
	for _, r := range records[1:] {
		if r[idx] != want[r[col["code"]]] {
			t.Fatalf("%s group_per_product = %q, want %q", r[col["code"]], r[idx], want[r[col["code"]]])
		}
	}
	dst := newMockConfigRepoForAttrExport()
	if res, err := importer.NewAttributeImporter(dst).Import(context.Background(), bytes.NewReader(exported)); err != nil || len(res.Errors) > 0 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	for _, g := range dst.store["catalog.attribute_groups"].([]catalog.AttributeGroup) {
		if g.PerProduct != (g.Code == "apparel") {
			t.Fatalf("round trip group %s per product = %v", g.Code, g.PerProduct)
		}
	}
}
