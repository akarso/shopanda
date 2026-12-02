package taxapp_test

import (
	"context"
	"errors"
	"testing"

	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type memRates struct {
	byClass map[string][]tax.TaxRate
	saved   *tax.TaxRate
	err     error
}

func (m *memRates) ListByClass(_ context.Context, class string) ([]tax.TaxRate, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.byClass[class], nil
}

func (m *memRates) Upsert(_ context.Context, r *tax.TaxRate) error {
	if m.err != nil {
		return m.err
	}
	cp := *r
	m.saved = &cp
	return nil
}

func TestListOrdersKnownClasses(t *testing.T) {
	svc := taxapp.NewService(&memRates{byClass: map[string][]tax.TaxRate{
		tax.TaxClassDigital:  {{Country: "DE", Class: tax.TaxClassDigital, Rate: 1900}},
		tax.TaxClassStandard: {{Country: "DE", Class: tax.TaxClassStandard, StoreID: "store-1", Rate: 1900}, {Country: "AT", Class: tax.TaxClassStandard, Rate: 2000}},
	}})
	got, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Country != "AT" || got[1].Class != tax.TaxClassDigital || got[2].StoreID != "store-1" {
		t.Fatalf("list = %#v", got)
	}
}

func TestSaveStandardDoesNotWriteDigital(t *testing.T) {
	mem := &memRates{}
	svc := taxapp.NewService(mem)
	row, err := svc.Save(context.Background(), "de", tax.TaxClassStandard, " ", 1900)
	if err != nil {
		t.Fatal(err)
	}
	if row.Country != "DE" || row.Class != tax.TaxClassStandard || row.StoreID != "" || row.Rate != 1900 {
		t.Fatalf("saved domain = %#v", row)
	}
	if mem.saved == nil || mem.saved.Class != tax.TaxClassStandard {
		t.Fatalf("upsert = %#v, want standard only", mem.saved)
	}
}

func TestSaveRejectsZeroExceptClassZero(t *testing.T) {
	svc := taxapp.NewService(&memRates{})
	_, err := svc.Save(context.Background(), "DE", tax.TaxClassDigital, "", 0)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("digital 0 = %v", err)
	}
	row, err := svc.Save(context.Background(), "DE", tax.TaxClassZero, "", 0)
	if err != nil || row.Class != tax.TaxClassZero || row.Rate != 0 {
		t.Fatalf("zero class = %#v, %v", row, err)
	}
}

func TestSaveRejectsUnknownClassAndBadCountry(t *testing.T) {
	svc := taxapp.NewService(&memRates{})
	_, err := svc.Save(context.Background(), "DE", "luxury", "", 1000)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("class = %v", err)
	}
	_, err = svc.Save(context.Background(), "Deutschland", tax.TaxClassStandard, "", 1900)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("country = %v", err)
	}
}

func TestSaveReturnsStoreError(t *testing.T) {
	svc := taxapp.NewService(&memRates{err: errors.New("db down")})
	_, err := svc.Save(context.Background(), "DE", tax.TaxClassStandard, "", 1900)
	if err == nil || apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("save = %v", err)
	}
}
