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
	out := ShelfTax{Display: tax.DefaultDisplaySettings()}
	if r == nil {
		return out, nil
	}
	var err error
	if out.Included, err = tax.PricesIncludeTax(ctx, r.cfg, storeID); err != nil {
		return ShelfTax{}, err
	}
	if out.Display, err = tax.DisplaySettingsFor(ctx, r.cfg, storeID); err != nil {
		return ShelfTax{}, err
	}
	if r.rates == nil || p == nil || country == "" {
		return out, nil
	}
	class := catalog.TaxClassCode(p.Type)
	if class == tax.TaxClassStandard {
		if class, err = tax.DefaultClass(ctx, r.cfg, storeID); err != nil {
			return ShelfTax{}, err
		}
	}
	rate, err := r.rates.FindByCountryClassAndStore(ctx, country, class, storeID)
	if err != nil {
		return ShelfTax{}, fmt.Errorf("shelf tax: %w", err)
	}
	if rate == nil && storeID != "" {
		if rate, err = r.rates.FindByCountryClassAndStore(ctx, country, class, ""); err != nil {
			return ShelfTax{}, fmt.Errorf("shelf tax: %w", err)
		}
	}
	if rate != nil {
		out.RateBps = rate.Rate
	}
	return out, nil
}
