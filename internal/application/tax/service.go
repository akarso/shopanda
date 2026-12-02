package taxapp

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// RateStore is the tax_rates persistence the settings screen uses.
// Upsert writes one row. A non-zero standard write also inserts a missing
// digital row through migration 125's trigger, in that same statement.
// The trigger does not change an existing digital row.
type RateStore interface {
	ListByClass(ctx context.Context, class string) ([]tax.TaxRate, error)
	Upsert(ctx context.Context, r *tax.TaxRate) error
}

// Service lists and saves tax rates for the admin settings screen.
type Service struct {
	rates RateStore
}

// NewService returns a settings service. rates must be non-nil.
func NewService(rates RateStore) *Service {
	if rates == nil {
		panic("tax settings: nil rate store")
	}
	return &Service{rates: rates}
}

// knownClasses is the rate-table set the screen lists and accepts.
func knownClasses() []string {
	return []string{tax.TaxClassStandard, tax.TaxClassReduced, tax.TaxClassDigital, tax.TaxClassZero}
}

// List returns every known-class rate, ordered by country, class, then store.
func (s *Service) List(ctx context.Context) ([]tax.TaxRate, error) {
	var all []tax.TaxRate
	for _, class := range knownClasses() {
		rows, err := s.rates.ListByClass(ctx, class)
		if err != nil {
			return nil, fmt.Errorf("tax settings: list %s: %w", class, err)
		}
		all = append(all, rows...)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Country != all[j].Country {
			return all[i].Country < all[j].Country
		}
		if all[i].Class != all[j].Class {
			return all[i].Class < all[j].Class
		}
		return all[i].StoreID < all[j].StoreID
	})
	return all, nil
}

// Save writes one country+class+store rate. A zero rate is allowed only for
// class zero. Saving standard does not overwrite an existing digital row;
// the database trigger fills a missing digital row when the standard rate
// is greater than zero. Saving digital writes only that class.
func (s *Service) Save(ctx context.Context, country, class, storeID string, rate int) (tax.TaxRate, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	class = strings.TrimSpace(class)
	storeID = strings.TrimSpace(storeID)
	if !tax.IsKnownClass(class) {
		return tax.TaxRate{}, apperror.Validation("tax class is not recognized")
	}
	if rate == 0 && class != tax.TaxClassZero {
		return tax.TaxRate{}, apperror.Validation("a zero rate is allowed only for class zero")
	}
	row, err := tax.NewTaxRate(id.New(), country, class, storeID, rate)
	if err != nil {
		return tax.TaxRate{}, apperror.Validation(err.Error())
	}
	if err := s.rates.Upsert(ctx, &row); err != nil {
		return tax.TaxRate{}, fmt.Errorf("tax settings: save: %w", err)
	}
	return row, nil
}
