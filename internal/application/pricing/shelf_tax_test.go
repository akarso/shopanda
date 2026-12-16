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
