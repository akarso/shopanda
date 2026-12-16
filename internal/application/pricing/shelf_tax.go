package pricing

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/tax"
)

// ShelfTax is what the storefront needs to show a product price with its
// VAT (PR-1913d): the rate for the product, whether entered prices contain
// VAT, and the store's display switches.
type ShelfTax struct {
	RateBps  int
	Included bool
	Display  tax.DisplaySettings
}

// ShelfTaxResolver finds a product's shelf VAT for a store and country.
type ShelfTaxResolver struct {
	rates tax.RateRepository
	cfg   tax.ConfigGetter
}

// NewShelfTaxResolver returns a resolver. rates may be nil (no rate: prices
// are shown as entered, with no VAT note).
func NewShelfTaxResolver(rates tax.RateRepository, cfg tax.ConfigGetter) *ShelfTaxResolver {
	return &ShelfTaxResolver{rates: rates, cfg: cfg}
}

// ForProduct resolves the shelf VAT. The class follows checkout: the type
// rule (downloadable → digital), with the store's default class for
// standard lines. A bundle shows the default class rate: its component rule
// needs the cart (checkout still applies it). The rate is the store's own
// row, else the global one; none (or 0) gives RateBps 0.
func (r *ShelfTaxResolver) ForProduct(ctx context.Context, p *catalog.Product, storeID, country string) (ShelfTax, error) {
	if p == nil {
		base, _, err := r.settings(ctx, storeID)
		return base, err
	}
	all, err := r.ForProducts(ctx, []*catalog.Product{p}, storeID, country)
	if err != nil {
		return ShelfTax{}, err
	}
	return all[p.ID], nil
}

// ForProducts resolves the shelf VAT of many products (listing cards,
// PR-1913h) with one settings read and one rate read per tax class. The
// result is keyed by product id; nil products are skipped.
func (r *ShelfTaxResolver) ForProducts(ctx context.Context, products []*catalog.Product, storeID, country string) (map[string]ShelfTax, error) {
	out := make(map[string]ShelfTax, len(products))
	base, defaultClass, err := r.settings(ctx, storeID)
	if err != nil {
		return nil, err
	}
	rates := map[string]int{}
	for _, p := range products {
		if p == nil {
			continue
		}
		shelf := base
		if r != nil && r.rates != nil && country != "" {
			class := p.TaxClass // the product's own class first (PR-1913e)
			if class == "" {
				class = catalog.TaxClassCode(p.Type)
				if class == tax.TaxClassStandard {
					class = defaultClass
				}
			}
			bps, ok := rates[class]
			if !ok {
				if bps, err = r.rateFor(ctx, country, class, storeID); err != nil {
					return nil, err
				}
				rates[class] = bps
			}
			shelf.RateBps = bps
		}
		out[p.ID] = shelf
	}
	return out, nil
}

// Settings is the store's tax settings without a rate: whether entered
// prices include VAT and the display switches (cart summary, PR-1913i).
func (r *ShelfTaxResolver) Settings(ctx context.Context, storeID string) (ShelfTax, error) {
	out, _, err := r.settings(ctx, storeID)
	return out, err
}

// settings reads the store's tax settings: included, display switches and
// the default class. A nil resolver gives the defaults.
func (r *ShelfTaxResolver) settings(ctx context.Context, storeID string) (ShelfTax, string, error) {
	out := ShelfTax{Display: tax.DefaultDisplaySettings()}
	if r == nil {
		return out, tax.TaxClassStandard, nil
	}
	var err error
	if out.Included, err = tax.PricesIncludeTax(ctx, r.cfg, storeID); err != nil {
		return ShelfTax{}, "", err
	}
	if out.Display, err = tax.DisplaySettingsFor(ctx, r.cfg, storeID); err != nil {
		return ShelfTax{}, "", err
	}
	class, err := tax.DefaultClass(ctx, r.cfg, storeID)
	if err != nil {
		return ShelfTax{}, "", err
	}
	return out, class, nil
}

// rateFor is the store's own rate row, else the global one; none gives 0.
func (r *ShelfTaxResolver) rateFor(ctx context.Context, country, class, storeID string) (int, error) {
	rate, err := r.rates.FindByCountryClassAndStore(ctx, country, class, storeID)
	if err != nil {
		return 0, fmt.Errorf("shelf tax: %w", err)
	}
	if rate == nil && storeID != "" {
		if rate, err = r.rates.FindByCountryClassAndStore(ctx, country, class, ""); err != nil {
			return 0, fmt.Errorf("shelf tax: %w", err)
		}
	}
	if rate == nil {
		return 0, nil
	}
	return rate.Rate, nil
}
