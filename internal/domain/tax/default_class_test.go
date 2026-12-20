package tax_test

import (
	"context"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/tax"
)

type mapConfig map[string]interface{}

func (m mapConfig) Get(_ context.Context, key string) (interface{}, error) {
	if v, ok := m[key]; ok {
		return v, nil
	}
	return nil, nil
}

type failingConfig struct{}

func (failingConfig) Get(context.Context, string) (interface{}, error) {
	return nil, errors.New("db down")
}

func TestDefaultClass(t *testing.T) {
	cases := []struct {
		name    string
		cfg     mapConfig
		storeID string
		want    string
	}{
		{"nothing stored", mapConfig{}, "s1", tax.TaxClassStandard},
		{"shop-wide value", mapConfig{"tax.default_class": "reduced"}, "s1", tax.TaxClassReduced},
		{"store override wins", mapConfig{"tax.default_class": "reduced", "store::s1::tax.default_class": "zero"}, "s1", tax.TaxClassZero},
		{"other store uses shop-wide", mapConfig{"tax.default_class": "reduced", "store::s2::tax.default_class": "zero"}, "s1", tax.TaxClassReduced},
		{"no store reads shop-wide", mapConfig{"tax.default_class": "reduced", "store::s1::tax.default_class": "zero"}, "", tax.TaxClassReduced},
		{"blank store override falls through", mapConfig{"tax.default_class": "reduced", "store::s1::tax.default_class": " "}, "s1", tax.TaxClassReduced},
		{"case and spaces", mapConfig{"tax.default_class": " Reduced "}, "s1", tax.TaxClassReduced},
		{"unknown free text is standard", mapConfig{"tax.default_class": "23%"}, "s1", tax.TaxClassStandard},
		{"non-string is standard", mapConfig{"tax.default_class": 23.0}, "s1", tax.TaxClassStandard},
	}
	for _, tc := range cases {
		got, err := tax.DefaultClass(context.Background(), tc.cfg, tc.storeID)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: DefaultClass = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDefaultClass_ReadErrorIsReturned(t *testing.T) {
	if _, err := tax.DefaultClass(context.Background(), failingConfig{}, "s1"); err == nil {
		t.Fatal("expected the config read error")
	}
}

func TestDefaultClass_NilConfigIsStandard(t *testing.T) {
	got, err := tax.DefaultClass(context.Background(), nil, "s1")
	if err != nil || got != tax.TaxClassStandard {
		t.Fatalf("DefaultClass(nil) = %q, %v", got, err)
	}
}
