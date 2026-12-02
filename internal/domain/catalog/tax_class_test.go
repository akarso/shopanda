package catalog_test

import (
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

func TestTaxClassCode(t *testing.T) {
	tests := []struct {
		typ  catalog.Type
		want string
	}{
		{catalog.TypeSimple, "standard"},
		{catalog.TypeVirtual, "standard"},
		{catalog.TypeBundle, "standard"},
		{catalog.TypeGrouped, "standard"},
		{catalog.TypeConfigurable, "standard"},
		{catalog.TypeDownloadable, "digital"},
		{catalog.Type(""), "standard"},
		{catalog.Type("unknown"), "standard"},
	}
	for _, tt := range tests {
		if got := catalog.TaxClassCode(tt.typ); got != tt.want {
			t.Errorf("TaxClassCode(%q) = %q, want %q", tt.typ, got, tt.want)
		}
	}
	// AllTypes coverage — every recognised type must map explicitly above.
	for _, typ := range catalog.AllTypes() {
		got := catalog.TaxClassCode(typ)
		switch typ {
		case catalog.TypeDownloadable:
			if got != "digital" {
				t.Errorf("AllTypes TaxClassCode(%q) = %q, want digital", typ, got)
			}
		default:
			if got != "standard" {
				t.Errorf("AllTypes TaxClassCode(%q) = %q, want standard", typ, got)
			}
		}
	}
}

func TestBundleTaxClass(t *testing.T) {
	digital, err := catalog.BundleTaxClass([]catalog.Type{catalog.TypeDownloadable, catalog.TypeDownloadable})
	if err != nil || digital != "digital" {
		t.Fatalf("all downloadable = %q, %v", digital, err)
	}
	standard, err := catalog.BundleTaxClass([]catalog.Type{catalog.TypeDownloadable, catalog.TypeSimple})
	if err != nil || standard != "standard" {
		t.Fatalf("mixed required = %q, %v", standard, err)
	}
	virtual, err := catalog.BundleTaxClass([]catalog.Type{catalog.TypeVirtual})
	if err != nil || virtual != "standard" {
		t.Fatalf("virtual required = %q, %v", virtual, err)
	}
	none, err := catalog.BundleTaxClass([]catalog.Type{})
	if err != nil || none != "standard" {
		t.Fatalf("no required = %q, %v", none, err)
	}
	if _, err := catalog.BundleTaxClass(nil); !errors.Is(err, catalog.ErrBundleTaxTypesMissing) {
		t.Fatalf("nil component list = %v", err)
	}
	if _, err := catalog.BundleTaxClass([]catalog.Type{catalog.TypeBundle}); !errors.Is(err, catalog.ErrBundleTaxTypeNotLeaf) {
		t.Fatalf("nested bundle = %v", err)
	}
}

func TestLineTaxClassCode(t *testing.T) {
	got, err := catalog.LineTaxClassCode(catalog.TypeBundle, false, []catalog.Type{catalog.TypeDownloadable})
	if err != nil || got != "digital" {
		t.Fatalf("unexploded downloadable bundle = %q, %v", got, err)
	}
	got, err = catalog.LineTaxClassCode(catalog.TypeBundle, true, []catalog.Type{catalog.TypeDownloadable})
	if err != nil || got != "digital" {
		t.Fatalf("exploded downloadable bundle = %q, %v", got, err)
	}
	got, err = catalog.LineTaxClassCode(catalog.TypeBundle, true, []catalog.Type{catalog.TypeDownloadable, catalog.TypeSimple})
	if err != nil || got != "standard" {
		t.Fatalf("exploded mixed bundle = %q, %v", got, err)
	}
	if _, err := catalog.LineTaxClassCode(catalog.TypeBundle, true, nil); !errors.Is(err, catalog.ErrBundleTaxTypesMissing) {
		t.Fatalf("exploded bundle without component types = %v", err)
	}
	got, err = catalog.LineTaxClassCode(catalog.TypeGrouped, false, nil)
	if err != nil || got != "standard" {
		t.Fatalf("grouped = %q, %v", got, err)
	}
	got, err = catalog.LineTaxClassCode(catalog.TypeConfigurable, false, nil)
	if err != nil || got != "standard" {
		t.Fatalf("configurable = %q, %v", got, err)
	}
	if _, err := catalog.LineTaxClassCode(catalog.TypeBundle, false, nil); !errors.Is(err, catalog.ErrBundleTaxTypesMissing) {
		t.Fatalf("unexploded bundle without component types = %v", err)
	}
}
