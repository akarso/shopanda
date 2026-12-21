package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type fakeSKUReader struct {
	calls int
	ids   []string
	limit int
	out   map[string]catalog.ProductSKUs
	err   error
}

func (f *fakeSKUReader) ListSKUsByProductIDs(_ context.Context, ids []string, limit int) (map[string]catalog.ProductSKUs, error) {
	f.calls++
	f.ids = append([]string(nil), ids...)
	f.limit = limit
	return f.out, f.err
}

type listedSKUItem struct {
	ID           string    `json:"ID"`
	Name         string    `json:"Name"`
	SKUs         *[]string `json:"skus"`
	VariantCount *int      `json:"variant_count"`
}

func listWithSKUs(t *testing.T, reader catalog.VariantSKUReader) []listedSKUItem {
	t.Helper()
	repo := &mockAdminProductRepo{
		listFn: func(context.Context, catalog.ListFilter) ([]catalog.Product, error) {
			return []catalog.Product{
				{ID: "p1", Name: "Mug"},
				{ID: "p2", Name: "Shirt"},
				{ID: "p3", Name: "Kit"},
			}, nil
		},
	}
	h := admin.NewProductAdminHandler(repo, testAdminBus())
	if reader != nil {
		h = h.WithVariantSKUs(reader)
	}
	rec := httptest.NewRecorder()
	newAdminRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/products", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			Products []listedSKUItem `json:"products"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Products) != 3 {
		t.Fatalf("products = %d, want 3", len(body.Data.Products))
	}
	return body.Data.Products
}

// PR-1958: each list item carries its first SKUs and variant count, from one
// batch read for the page; the product fields keep their names.
func TestProductAdminList_SKUs(t *testing.T) {
	reader := &fakeSKUReader{out: map[string]catalog.ProductSKUs{
		"p1": {SKUs: []string{"MUG-1"}, Count: 1},
		"p2": {SKUs: []string{"SH-S", "SH-M", "SH-L", "SH-XL", "SH-XXL"}, Count: 7},
	}}
	items := listWithSKUs(t, reader)
	if reader.calls != 1 || !reflect.DeepEqual(reader.ids, []string{"p1", "p2", "p3"}) || reader.limit != 5 {
		t.Fatalf("reads = %d ids=%v limit=%d, want one batch read of the page with limit 5", reader.calls, reader.ids, reader.limit)
	}
	want := []struct {
		id    string
		skus  []string
		count int
	}{
		{"p1", []string{"MUG-1"}, 1},
		{"p2", []string{"SH-S", "SH-M", "SH-L", "SH-XL", "SH-XXL"}, 7},
		{"p3", []string{}, 0},
	}
	for i, w := range want {
		got := items[i]
		if got.ID != w.id || got.Name == "" {
			t.Fatalf("item %d = %+v, want product %s with its fields", i, got, w.id)
		}
		if got.SKUs == nil || !reflect.DeepEqual(*got.SKUs, w.skus) || got.VariantCount == nil || *got.VariantCount != w.count {
			t.Errorf("item %s skus/count = %v/%v, want %v/%d", w.id, got.SKUs, got.VariantCount, w.skus, w.count)
		}
	}
}

// Without the reader, or when it fails, the list is still served, without
// SKUs (the cell stays empty rather than claiming "no variants").
func TestProductAdminList_SKUsUnavailable(t *testing.T) {
	for name, reader := range map[string]catalog.VariantSKUReader{
		"unwired": nil,
		"failed":  &fakeSKUReader{err: errors.New("db down")},
	} {
		for _, item := range listWithSKUs(t, reader) {
			if item.SKUs != nil || item.VariantCount != nil {
				t.Errorf("%s: item %s has skus %v / count %v, want both omitted", name, item.ID, item.SKUs, item.VariantCount)
			}
		}
	}
}

// The product grid renders the sku column with the shared SKU cell, from the
// normalised product's skus and variant_count.
func TestProductListSPA_SKUColumn(t *testing.T) {
	src := readAdminDist(t, "admin.js")
	for _, want := range []string{
		`if (col.name === "sku") {`,
		`html += paging.skuCellHTML(p.skus, p.variantCount, p.id ? "/admin/products/" + encodeURIComponent(String(p.id)) : "");`,
		`skus: Array.isArray(raw.skus) ? raw.skus.slice() : undefined,`,
		`variantCount: raw.variant_count,`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("admin.js missing %q", want)
		}
	}
}
