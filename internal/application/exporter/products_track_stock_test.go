package exporter_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/application/importer"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

type stockSettings struct {
	byProduct map[string]inventory.ProductStockSettings
	asked     [][]string
	err       error
}

func (s *stockSettings) ListProductStockSettings(_ context.Context, ids []string) (map[string]inventory.ProductStockSettings, error) {
	s.asked = append(s.asked, ids)
	return s.byProduct, s.err
}

func (s *stockSettings) GetProductStockSettings(_ context.Context, id string) (inventory.ProductStockSettings, error) {
	return inventory.ProductStockSettings{ProductID: id}, nil
}

func (s *stockSettings) SaveProductStockSettings(_ context.Context, v inventory.ProductStockSettings) error {
	if s.byProduct == nil {
		s.byProduct = map[string]inventory.ProductStockSettings{}
	}
	s.byProduct[v.ProductID] = v
	return nil
}

// PR-1982d: export writes the product's own track_stock choice on every
// row (empty when it follows the shop, stored or not), read in one batch,
// and import into an empty shop gives the same choices back.
func TestProductCSV_TrackStockRoundTrip(t *testing.T) {
	product := func(id string) catalog.Product {
		return catalog.Product{ID: id, Name: id, Slug: id + "-slug", Type: catalog.TypeSimple, Status: catalog.StatusDraft, VisibilityModes: catalog.DefaultVisibilityAxes()}
	}
	src := &mockProductRepo{products: []catalog.Product{product("print"), product("mug"), product("sock"), product("cap")}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{
		"print": {{ID: "v1", ProductID: "print", SKU: "P-A4"}, {ID: "v2", ProductID: "print", SKU: "P-A3"}},
		"mug":   {{ID: "v3", ProductID: "mug", SKU: "M-1"}},
		"sock":  {{ID: "v4", ProductID: "sock", SKU: "S-1"}},
		"cap":   {{ID: "v5", ProductID: "cap", SKU: "C-1"}},
	}}
	stock := &stockSettings{byProduct: map[string]inventory.ProductStockSettings{
		"print": {ProductID: "print", TrackStock: inventory.TrackStockOff},
		"mug":   {ProductID: "mug", TrackStock: inventory.TrackStockOn},
		"sock":  {ProductID: "sock", Backorders: inventory.BackorderAllow},
	}}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).WithStockSettings(stock).Export(context.Background(), &buf); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if fmt.Sprint(stock.asked) != "[[print mug sock cap]]" {
		t.Fatalf("asked %v, want one batch", stock.asked)
	}
	records := parseCSV(t, bytes.NewBuffer(buf.Bytes()))
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	want := map[string]string{"P-A4": "off", "P-A3": "off", "M-1": "on", "S-1": "", "C-1": ""}
	for _, r := range records[1:] {
		if got := r[col["track_stock"]]; got != want[r[col["sku"]]] {
			t.Fatalf("%s track_stock = %q, want %q", r[col["sku"]], got, want[r[col["sku"]]])
		}
	}

	dst := &roundTripProductRepo{}
	imported := &stockSettings{}
	res, err := importer.NewProductImporter(dst, &recordingVariantRepo{}, nil).
		WithStockSettings(imported).
		Import(context.Background(), bytes.NewReader(buf.Bytes()))
	if err != nil || len(res.Errors) != 0 || res.Products != 4 {
		t.Fatalf("Import: %+v %v", res, err)
	}
	bySlug := map[string]inventory.TrackStockMode{}
	for _, p := range dst.products {
		if s, ok := imported.byProduct[p.ID]; ok {
			bySlug[p.Slug] = s.TrackStock
		}
	}
	if fmt.Sprint(bySlug) != "map[mug-slug:on print-slug:off]" {
		t.Fatalf("imported = %v", bySlug)
	}
}

func TestProductExport_TrackStockErrorAndNone(t *testing.T) {
	src := &mockProductRepo{products: []catalog.Product{{ID: "print", Name: "Print", Slug: "print", Type: catalog.TypeSimple, VisibilityModes: catalog.DefaultVisibilityAxes()}}}
	vars := &mockVariantRepo{variants: map[string][]catalog.Variant{"print": {{ID: "v1", ProductID: "print", SKU: "P1"}}}}
	_, err := exporter.NewProductExporter(src, vars).WithStockSettings(&stockSettings{err: errors.New("db down")}).Export(context.Background(), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "export: list stock settings: db down") {
		t.Fatalf("err = %v", err)
	}
	var buf bytes.Buffer
	if _, err := exporter.NewProductExporter(src, vars).Export(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	records := parseCSV(t, &buf)
	for i, h := range records[0] {
		if h == "track_stock" && records[1][i] != "" {
			t.Fatalf("track_stock without a lister = %q", records[1][i])
		}
	}
}
