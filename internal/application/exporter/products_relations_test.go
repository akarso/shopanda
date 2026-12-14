package exporter_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type relationsByKind map[catalog.RelationKind]map[string][]string

func (r relationsByKind) ListRelatedForProducts(_ context.Context, ids []string, kind catalog.RelationKind) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range ids {
		if list, ok := r[kind][id]; ok {
			out[id] = list
		}
	}
	return out, nil
}

func (r relationsByKind) ListRelated(_ context.Context, productID string, kind catalog.RelationKind) ([]string, error) {
	return r[kind][productID], nil
}

func (r relationsByKind) ReplaceRelated(_ context.Context, productID string, kind catalog.RelationKind, ids []string) error {
	if r[kind] == nil {
		r[kind] = map[string][]string{}
	}
	r[kind][productID] = ids
	return nil
}

// PR-2132: product CSV carries upsells and cross_sells as "|"-separated
// slugs, and export → import into an empty shop keeps them in order.
func TestProductCSV_RelationsRoundTrip(t *testing.T) {
	product := func(id string) catalog.Product {
		return catalog.Product{ID: id, Name: id, Slug: id + "-slug", Type: catalog.TypeSimple, Status: catalog.StatusDraft, VisibilityModes: catalog.DefaultVisibilityAxes()}
	}
	src := &mockProductRepo{products: []catalog.Product{product("mug"), product("cup"), product("saucer")}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"mug":    {{ID: "v1", ProductID: "mug", SKU: "MUG-S"}, {ID: "v2", ProductID: "mug", SKU: "MUG-L"}},
		"cup":    {{ID: "v3", ProductID: "cup", SKU: "CUP-1"}},
		"saucer": {{ID: "v4", ProductID: "saucer", SKU: "SAUCER-1"}},
	}}
	rels := relationsByKind{
		catalog.RelationUpsell:    {"mug": {"saucer", "cup"}},
		catalog.RelationCrossSell: {"mug": {"cup"}, "cup": {"saucer"}},
	}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).WithRelations(rels).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	records := parseCSV(t, bytes.NewBuffer(buf.Bytes()))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	want := map[string][2]string{
		"MUG-S": {"saucer-slug|cup-slug", "cup-slug"}, "MUG-L": {"saucer-slug|cup-slug", "cup-slug"},
		"CUP-1": {"", "saucer-slug"}, "SAUCER-1": {"", ""},
	}
	for _, r := range records[1:] {
		if got := [2]string{r[col["upsells"]], r[col["cross_sells"]]}; got != want[r[col["sku"]]] {
			t.Fatalf("%s cells = %v, want %v", r[col["sku"]], got, want[r[col["sku"]]])
		}
	}

	dst := &roundTripProductRepo{}
	dstRels := relationsByKind{}
	res, err := importer.NewProductImporter(dst, &recordingVariantRepo{}, nil).WithRelations(dstRels).
		Import(context.Background(), bytes.NewReader(buf.Bytes()))
	if err != nil || len(res.Errors) != 0 || res.Products != 3 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	slugOf := map[string]string{}
	for _, p := range dst.products {
		slugOf[p.ID] = p.Slug
	}
	got := map[string]string{}
	for kind, byProduct := range dstRels {
		for id, list := range byProduct {
			slugs := make([]string, len(list))
			for i, rid := range list {
				slugs[i] = slugOf[rid]
			}
			got[string(kind)+" "+slugOf[id]] = fmt.Sprint(slugs)
		}
	}
	wantRels := map[string]string{
		"upsell mug-slug":     "[saucer-slug cup-slug]",
		"cross_sell mug-slug": "[cup-slug]",
		"cross_sell cup-slug": "[saucer-slug]",
	}
	if fmt.Sprint(got) != fmt.Sprint(wantRels) {
		t.Fatalf("imported relations = %v, want %v", got, wantRels)
	}
}
