package taxapp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

const (
	// NoticeDigitalZero is a stored digital row at 0 bps. Checkout refuses it.
	NoticeDigitalZero = "digital_zero"
	// NoticeDigitalMissing is a positive standard rate with no digital row.
	NoticeDigitalMissing = "digital_missing"
)

// RateStore is the tax_rates persistence the settings screen uses.
// Upsert writes one row. A non-zero standard write also inserts a missing
// digital row through migration 125's trigger, in that same statement.
// The trigger does not change an existing digital row, including rate 0.
type RateStore interface {
	ListByClass(ctx context.Context, class string) ([]tax.TaxRate, error)
	Upsert(ctx context.Context, r *tax.TaxRate) error
	Delete(ctx context.Context, id string) error
}

// StoreFinder resolves a store id before a store-scoped rate is written.
// An empty store id is the global rate and is not looked up.
type StoreFinder interface {
	FindByID(ctx context.Context, id string) (*store.Store, error)
}

// Notice is an operator warning derived from the stored rate table.
type Notice struct {
	Country string
	StoreID string
	Code    string
	Message string
}

// Service lists and saves tax rates for the admin settings screen.
type Service struct {
	rates  RateStore
	stores StoreFinder
}

// NewService returns a settings service. rates and stores must be non-nil.
func NewService(rates RateStore, stores StoreFinder) *Service {
	if rates == nil {
		panic("tax settings: nil rate store")
	}
	if stores == nil {
		panic("tax settings: nil store finder")
	}
	return &Service{rates: rates, stores: stores}
}

// List returns every known-class rate, ordered by country, class, then store,
// plus notices for a digital rate of 0 or a positive standard rate with no digital row.
func (s *Service) List(ctx context.Context) ([]tax.TaxRate, []Notice, error) {
	var all []tax.TaxRate
	for _, class := range tax.KnownClasses() {
		rows, err := s.rates.ListByClass(ctx, class)
		if err != nil {
			return nil, nil, fmt.Errorf("tax settings: list %s: %w", class, err)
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
	return all, RateNotices(all), nil
}

// Save writes one country+class+store rate.
// Class zero must be exactly 0. Every other known class must be from 1 through
// MaxSettingsBasisPoints. A non-empty store id must already exist.
// Saving standard does not overwrite an existing digital row; the database
// trigger fills a missing digital row when the standard rate is greater than zero.
func (s *Service) Save(ctx context.Context, country, class, storeID string, rate int) (tax.TaxRate, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	class = strings.ToLower(strings.TrimSpace(class))
	storeID = strings.TrimSpace(storeID)
	if !tax.IsKnownClass(class) {
		return tax.TaxRate{}, apperror.Validation("tax class is not recognized")
	}
	if err := validateSettingsRate(class, rate); err != nil {
		return tax.TaxRate{}, err
	}
	if storeID != "" {
		found, err := s.stores.FindByID(ctx, storeID)
		if err != nil {
			return tax.TaxRate{}, fmt.Errorf("tax settings: store: %w", err)
		}
		if found == nil {
			return tax.TaxRate{}, apperror.Validation("store is not known")
		}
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

// Delete removes one rate by id. Deleting standard leaves the digital row.
func (s *Service) Delete(ctx context.Context, rateID string) error {
	rateID = strings.TrimSpace(rateID)
	if !id.IsValid(rateID) {
		return apperror.Validation("tax rate id is not valid")
	}
	if err := s.rates.Delete(ctx, rateID); err != nil {
		if errors.Is(err, tax.ErrRateNotFound) {
			return apperror.NotFound("tax rate was not found")
		}
		return fmt.Errorf("tax settings: delete: %w", err)
	}
	return nil
}

func validateSettingsRate(class string, rate int) error {
	if class == tax.TaxClassZero {
		if rate != 0 {
			return apperror.Validation("class zero stores a rate of 0")
		}
		return nil
	}
	if rate < 0 {
		return apperror.Validation("tax rate must not be negative")
	}
	if rate == 0 {
		return apperror.Validation("a zero rate is allowed only for class zero")
	}
	if rate > tax.MaxSettingsBasisPoints {
		return apperror.Validation("tax rate must be at most 10000 basis points")
	}
	return nil
}

// RateNotices flags destinations where digital checkout will fail closed.
// A digital row at 0 is reported on its own. A missing digital row is reported
// only when that same country and store has a standard rate above 0.
func RateNotices(rows []tax.TaxRate) []Notice {
	type key struct {
		country string
		storeID string
	}
	type bucket struct {
		positiveStandard bool
		digital          *tax.TaxRate
	}
	byPlace := map[key]*bucket{}
	var order []key
	for i := range rows {
		row := rows[i]
		k := key{country: row.Country, storeID: row.StoreID}
		b := byPlace[k]
		if b == nil {
			b = &bucket{}
			byPlace[k] = b
			order = append(order, k)
		}
		switch row.Class {
		case tax.TaxClassStandard:
			if row.Rate > 0 {
				b.positiveStandard = true
			}
		case tax.TaxClassDigital:
			cp := row
			b.digital = &cp
		}
	}
	var notices []Notice
	for _, k := range order {
		b := byPlace[k]
		place := k.country + " (global)"
		if k.storeID != "" {
			place = k.country + " / " + k.storeID
		}
		switch {
		case b.digital != nil && b.digital.Rate == 0:
			notices = append(notices, Notice{
				Country: k.country,
				StoreID: k.storeID,
				Code:    NoticeDigitalZero,
				Message: place + " has a digital rate of 0. Checkout refuses digital goods there until that digital rate is greater than 0. Saving standard does not change it.",
			})
		case b.positiveStandard && b.digital == nil:
			notices = append(notices, Notice{
				Country: k.country,
				StoreID: k.storeID,
				Code:    NoticeDigitalMissing,
				Message: place + " has a standard rate and no digital rate. Checkout refuses digital goods there.",
			})
		}
	}
	sort.Slice(notices, func(i, j int) bool {
		if notices[i].Country != notices[j].Country {
			return notices[i].Country < notices[j].Country
		}
		if notices[i].StoreID != notices[j].StoreID {
			return notices[i].StoreID < notices[j].StoreID
		}
		return notices[i].Code < notices[j].Code
	})
	return notices
}
