package pricing

import (
	"context"
	"fmt"

	domain "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// RateTableCalculator applies per-item tax using country/class rate tables.
// This is the core default tax.Calculator implementation.
//
// Required Meta keys on PricingContext when tax calculation is enabled:
//
//	"tax_country" (string): ISO 3166-1 alpha-2 country code
//	"tax_mode"    (string): "exclusive" or "inclusive"
//
// Optional Meta keys:
//
//	"store_id"    (string): store scope for rate lookup (empty = global)
//	"tax_classes" (map[string]string): variant ID → tax class (e.g. "standard", "digital")
//
// When both tax meta keys are absent, Calculate is a no-op. When one key is
// present without the other, Calculate returns an error.
//
// Missing / unusable rates: class "digital" fails closed via
// tax.MissingRateFailsClosed when the row is nil or Rate == 0 — never
// silently 0% VAT (use class "zero" for intentional zero). Other classes
// (including default "standard") may still skip when no row exists or
// Rate == 0 (legacy).
type RateTableCalculator struct {
	rates        tax.RateRepository
	defaultClass string
}

// NewRateTableTaxCalculator returns the core default tax calculator.
func NewRateTableTaxCalculator(rates tax.RateRepository, defaultClass string) *RateTableCalculator {
	return &RateTableCalculator{rates: rates, defaultClass: defaultClass}
}

// Calculate applies tax for every item in the pricing context, on each
// item's NetTotal (after line discounts and its CartDiscount share).
func (c *RateTableCalculator) Calculate(ctx context.Context, pctx *domain.PricingContext) error {
	_, hasCountry := pctx.Meta["tax_country"]
	_, hasMode := pctx.Meta["tax_mode"]
	if !hasCountry && !hasMode {
		return nil
	}

	country, err := metaString(pctx.Meta, "tax_country")
	if err != nil {
		return fmt.Errorf("tax calculator: %w", err)
	}
	modeStr, err := metaString(pctx.Meta, "tax_mode")
	if err != nil {
		return fmt.Errorf("tax calculator: %w", err)
	}
	mode := tax.TaxMode(modeStr)
	if !mode.IsValid() {
		return fmt.Errorf("tax calculator: invalid tax_mode: %q", modeStr)
	}

	storeID, err := optionalMetaString(pctx.Meta, "store_id")
	if err != nil {
		return fmt.Errorf("tax calculator: %w", err)
	}

	classes, err := coerceTaxClasses(pctx.Meta["tax_classes"])
	if err != nil {
		return fmt.Errorf("tax calculator: %w", err)
	}

	for i := range pctx.Items {
		item := &pctx.Items[i]

		class := c.defaultClass
		if classes != nil {
			if cls, ok := classes[item.VariantID]; ok {
				class = cls
			}
		}

		rate, err := c.rates.FindByCountryClassAndStore(ctx, country, class, storeID)
		if err != nil {
			return fmt.Errorf("tax calculator: variant %s: %w", item.VariantID, err)
		}
		if rate == nil && storeID != "" {
			rate, err = c.rates.FindByCountryClassAndStore(ctx, country, class, "")
			if err != nil {
				return fmt.Errorf("tax calculator: variant %s (fallback): %w", item.VariantID, err)
			}
		}
		if tax.MissingRateFailsClosed(class, rate) {
			if rate == nil {
				return apperror.Validation(fmt.Sprintf(
					"tax calculator: no %q rate for country %q (variant %s) — refusing 0%% VAT",
					class, country, item.VariantID,
				))
			}
			return apperror.Validation(fmt.Sprintf(
				"tax calculator: %q rate for country %q is 0 bps (variant %s) — refusing 0%% VAT; use class %q for intentional zero",
				class, country, item.VariantID, tax.TaxClassZero,
			))
		}
		if rate == nil || rate.Rate == 0 {
			continue
		}

		// Tax base is the line after its own discounts and its share of
		// cart discounts (D6). Inclusive mode still removes the tax from
		// Total, so Total + included tax stays the shelf price.
		base, err := item.NetTotal()
		if err != nil {
			return fmt.Errorf("tax calculator: variant %s: net total: %w", item.VariantID, err)
		}
		taxAmount, err := tax.Calculate(base, *rate, mode)
		if err != nil {
			return fmt.Errorf("tax calculator: variant %s: %w", item.VariantID, err)
		}

		adj, err := domain.NewAdjustment(domain.AdjustmentTax, "tax."+rate.Country+"."+rate.Class, taxAmount)
		if err != nil {
			return fmt.Errorf("tax calculator: variant %s: adjustment: %w", item.VariantID, err)
		}
		adj.Description = fmt.Sprintf("VAT %.2f%% (%s)", rate.Percentage(), rate.Country)
		// Shipping VAT follows the order's main rate (D7); checkout reads it here.
		adj.Meta[domain.AdjustmentMetaRateBps] = rate.Rate

		if mode == tax.ModeInclusive {
			adj.Included = true
			reduced, err := item.Total.Sub(taxAmount)
			if err != nil {
				return fmt.Errorf("tax calculator: variant %s: %w", item.VariantID, err)
			}
			item.Total = reduced
		}

		item.Adjustments = append(item.Adjustments, adj)
	}

	return nil
}

// metaString extracts a required string value from the meta map.
func metaString(meta map[string]interface{}, key string) (string, error) {
	v, ok := meta[key]
	if !ok {
		return "", fmt.Errorf("missing required meta key %q", key)
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("meta key %q must be a string, got %T", key, v)
	}
	return s, nil
}

// optionalMetaString extracts an optional string from the meta map.
func optionalMetaString(meta map[string]interface{}, key string) (string, error) {
	v, ok := meta[key]
	if !ok {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("meta key %q must be a string, got %T", key, v)
	}
	return s, nil
}
