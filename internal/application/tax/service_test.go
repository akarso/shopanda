package taxapp_test

import (
	"context"
	"errors"
	"testing"

	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

type memRates struct {
	byClass map[string][]tax.TaxRate
	saved   *tax.TaxRate
	deleted string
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

func (m *memRates) Delete(_ context.Context, rateID string) error {
	if m.err != nil {
		return m.err
	}
	m.deleted = rateID
	return nil
}

type memStores struct {
	ids map[string]bool
	err error
}

func (m memStores) FindByID(_ context.Context, storeID string) (*store.Store, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.ids[storeID] {
		return &store.Store{ID: storeID}, nil
	}
	return nil, nil
}

func newSvc(rates *memRates) *taxapp.Service {
	return taxapp.NewService(rates, memStores{ids: map[string]bool{"store-1": true}})
}

func TestListOrdersKnownClasses(t *testing.T) {
	svc := newSvc(&memRates{byClass: map[string][]tax.TaxRate{
		tax.TaxClassDigital:  {{Country: "DE", Class: tax.TaxClassDigital, Rate: 1900}},
		tax.TaxClassStandard: {{Country: "DE", Class: tax.TaxClassStandard, StoreID: "store-1", Rate: 1900}, {Country: "AT", Class: tax.TaxClassStandard, Rate: 2000}},
	}})
	got, notices, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Country != "AT" || got[1].Class != tax.TaxClassDigital || got[2].StoreID != "store-1" {
		t.Fatalf("list = %#v", got)
	}
	if len(notices) != 2 {
		t.Fatalf("notices = %#v", notices)
	}
	if notices[0].Country != "AT" || notices[0].Code != taxapp.NoticeDigitalMissing {
		t.Fatalf("AT notice = %#v", notices[0])
	}
	if notices[1].Country != "DE" || notices[1].StoreID != "store-1" || notices[1].Code != taxapp.NoticeDigitalMissing {
		t.Fatalf("DE notice = %#v", notices[1])
	}
}

func TestListFlagsDigitalZeroAndSkipsHealthyPair(t *testing.T) {
	svc := newSvc(&memRates{byClass: map[string][]tax.TaxRate{
		tax.TaxClassStandard: {{Country: "DE", Class: tax.TaxClassStandard, Rate: 1900}},
		tax.TaxClassDigital:  {{Country: "DE", Class: tax.TaxClassDigital, Rate: 0}, {Country: "FR", Class: tax.TaxClassDigital, Rate: 2000}},
	}})
	_, notices, err := svc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notices) != 1 || notices[0].Code != taxapp.NoticeDigitalZero || notices[0].Country != "DE" {
		t.Fatalf("notices = %#v", notices)
	}
}

func TestSaveStandardDoesNotWriteDigital(t *testing.T) {
	mem := &memRates{}
	svc := newSvc(mem)
	row, err := svc.Save(context.Background(), "de", "Standard", " ", 1900)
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
	svc := newSvc(&memRates{})
	_, err := svc.Save(context.Background(), "DE", tax.TaxClassDigital, "", 0)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("digital 0 = %v", err)
	}
	_, err = svc.Save(context.Background(), "DE", tax.TaxClassZero, "", 1900)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("zero class non-zero = %v", err)
	}
	row, err := svc.Save(context.Background(), "DE", tax.TaxClassZero, "", 0)
	if err != nil || row.Class != tax.TaxClassZero || row.Rate != 0 {
		t.Fatalf("zero class = %#v, %v", row, err)
	}
}

func TestSaveRejectsNegativeAndAboveMax(t *testing.T) {
	svc := newSvc(&memRates{})
	_, err := svc.Save(context.Background(), "DE", tax.TaxClassStandard, "", -1)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("negative = %v", err)
	}
	_, err = svc.Save(context.Background(), "DE", tax.TaxClassReduced, "", tax.MaxSettingsBasisPoints+1)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("above max = %v", err)
	}
	row, err := svc.Save(context.Background(), "DE", tax.TaxClassReduced, "", tax.MaxSettingsBasisPoints)
	if err != nil || row.Rate != tax.MaxSettingsBasisPoints {
		t.Fatalf("max = %#v, %v", row, err)
	}
}

func TestSaveRejectsUnknownStore(t *testing.T) {
	svc := newSvc(&memRates{})
	_, err := svc.Save(context.Background(), "DE", tax.TaxClassStandard, "missing", 1900)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("store = %v", err)
	}
	row, err := svc.Save(context.Background(), "DE", tax.TaxClassStandard, "store-1", 1900)
	if err != nil || row.StoreID != "store-1" {
		t.Fatalf("known store = %#v, %v", row, err)
	}
}

func TestSaveRejectsUnknownClassAndBadCountry(t *testing.T) {
	svc := newSvc(&memRates{})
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
	svc := newSvc(&memRates{err: errors.New("db down")})
	_, err := svc.Save(context.Background(), "DE", tax.TaxClassStandard, "", 1900)
	if err == nil || apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("save = %v", err)
	}
}

func TestDeleteRequiresUUIDAndForwardsID(t *testing.T) {
	mem := &memRates{}
	svc := newSvc(mem)
	if err := svc.Delete(context.Background(), "nope"); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("bad id = %v", err)
	}
	rateID := id.New()
	if err := svc.Delete(context.Background(), rateID); err != nil {
		t.Fatal(err)
	}
	if mem.deleted != rateID {
		t.Fatalf("deleted = %q", mem.deleted)
	}
	svc = taxapp.NewService(&memRates{err: tax.ErrRateNotFound}, memStores{})
	if err := svc.Delete(context.Background(), rateID); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("missing = %v", err)
	}
}
