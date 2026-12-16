package pricing_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/tax"
)

type shelfConfig map[string]interface{}

func (m shelfConfig) Get(_ context.Context, key string) (interface{}, error) { return m[key], nil }

func TestShelfTaxResolver_ForProduct(t *testing.T) {
	rates := &mockRateRepo{rates: map[string]*tax.TaxRate{
		"PL:standard:":   {Country: "PL", Class: "standard", Rate: 2300},
		"PL:reduced:":    {Country: "PL", Class: "reduced", Rate: 800},
		"PL:digital:s1":  {Country: "PL", Class: "digital", Rate: 2300},
		"PL:standard:s2": {Country: "PL", Class: "standard", Rate: 2000},
	}}
	simple := &catalog.Product{ID: "p1", Type: catalog.TypeSimple}
	download := &catalog.Product{ID: "p2", Type: catalog.TypeDownloadable}
	cases := []struct {
		name     string
		cfg      shelfConfig
		product  *catalog.Product
		store    string
		country  string
		rate     int
		included bool
	}{
		{name: "standard global rate, default included", cfg: shelfConfig{}, product: simple, store: "s1", country: "PL", rate: 2300, included: true},
		{name: "store default class reduced", cfg: shelfConfig{"tax.default_class": "reduced", "tax.included": false}, product: simple, store: "s1", country: "PL", rate: 800},
		{name: "digital store row", cfg: shelfConfig{}, product: download, store: "s1", country: "PL", rate: 2300, included: true},
		{name: "store own standard row first", cfg: shelfConfig{}, product: simple, store: "s2", country: "PL", rate: 2000, included: true},
		{name: "no rate for country", cfg: shelfConfig{}, product: simple, store: "s1", country: "DE", rate: 0, included: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pricing.NewShelfTaxResolver(rates, tc.cfg).ForProduct(context.Background(), tc.product, tc.store, tc.country)
			if err != nil {
				t.Fatal(err)
			}
			if got.RateBps != tc.rate || got.Included != tc.included || !got.Display.TaxRate {
				t.Fatalf("got %+v, want rate %d included %v", got, tc.rate, tc.included)
			}
		})
	}
}

func TestShelfTaxResolver_NilIsDefaults(t *testing.T) {
	var r *pricing.ShelfTaxResolver
	got, err := r.ForProduct(context.Background(), &catalog.Product{}, "s1", "PL")
	if err != nil || got.RateBps != 0 || got.Display != tax.DefaultDisplaySettings() {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// countingRates counts rate reads (PR-1913h: one per class per page).
type countingRates struct {
	tax.RateRepository
	reads int
}

func (c *countingRates) FindByCountryClassAndStore(ctx context.Context, country, class, storeID string) (*tax.TaxRate, error) {
	c.reads++
	return c.RateRepository.FindByCountryClassAndStore(ctx, country, class, storeID)
}

func TestShelfTaxResolver_ForProducts(t *testing.T) {
	rates := &countingRates{RateRepository: &mockRateRepo{rates: map[string]*tax.TaxRate{
		"PL:standard:s1": {Country: "PL", Class: "standard", Rate: 2300},
		"PL:digital:s1":  {Country: "PL", Class: "digital", Rate: 800},
	}}}
	products := []*catalog.Product{
		{ID: "a", Type: catalog.TypeSimple},
		{ID: "b", Type: catalog.TypeConfigurable},
		nil,
		{ID: "c", Type: catalog.TypeDownloadable},
		{ID: "d", Type: catalog.TypeSimple},
	}
	got, err := pricing.NewShelfTaxResolver(rates, shelfConfig{"tax.included": false}).ForProducts(context.Background(), products, "s1", "PL")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"a": 2300, "b": 2300, "c": 800, "d": 2300}
	if len(got) != len(want) {
		t.Fatalf("got %d products, want %d", len(got), len(want))
	}
	for id, bps := range want {
		if got[id].RateBps != bps || got[id].Included {
			t.Errorf("%s = %+v, want rate %d, excluded", id, got[id], bps)
		}
	}
	if rates.reads != 2 {
		t.Fatalf("rate reads = %d, want 2 (one per class)", rates.reads)
	}
}

// PR-1913e: the storefront rate follows the product's own class.
func TestShelfTaxResolver_ProductClass(t *testing.T) {
	rates := &mockRateRepo{rates: map[string]*tax.TaxRate{
		"PL:standard:": {Country: "PL", Class: "standard", Rate: 2300},
		"PL:reduced:":  {Country: "PL", Class: "reduced", Rate: 500},
	}}
	got, err := pricing.NewShelfTaxResolver(rates, shelfConfig{}).ForProducts(context.Background(), []*catalog.Product{
		{ID: "book", Type: catalog.TypeSimple, TaxClass: "reduced"},
		{ID: "pen", Type: catalog.TypeSimple},
	}, "s1", "PL")
	if err != nil {
		t.Fatal(err)
	}
	if got["book"].RateBps != 500 || got["pen"].RateBps != 2300 {
		t.Fatalf("got %+v", got)
	}
}
