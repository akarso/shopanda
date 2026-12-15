package storefront

import (
	"context"
	"sort"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/translation"
)

// storefrontCheckoutCountries is the address list used when no shipping-zone
// repository is wired (tests and a storefront built without a database).
var storefrontCheckoutCountries = []string{"DE", "FR", "IT", "NL", "ES", "US"}

func (h *StorefrontHandler) checkoutCountryOptions(ctx context.Context, selected string) []StorefrontCheckoutOption {
	selected = storefrontNormalizeCountry(selected)
	lang := translation.LanguageFromContext(ctx)
	codes := storefrontCheckoutCountries
	if h != nil && h.shippingZones != nil {
		codes = h.sellToCodes(ctx)
	}
	options := make([]StorefrontCheckoutOption, 0, len(codes))
	for _, code := range codes {
		options = append(options, StorefrontCheckoutOption{
			Value:    code,
			Label:    storefrontCountryName(lang, code),
			Selected: code == selected,
		})
	}
	if h == nil || h.shippingZones == nil {
		return options // the fallback list keeps its order
	}
	sort.Slice(options, func(i, j int) bool {
		if options[i].Label == options[j].Label {
			return options[i].Value < options[j].Value
		}
		return options[i].Label < options[j].Label
	})
	return options
}

func (h *StorefrontHandler) sellToCodes(ctx context.Context) []string {
	if h == nil || h.shippingZones == nil {
		return append([]string(nil), storefrontCheckoutCountries...)
	}
	zones, err := checkoutmethod.LoadZones(ctx, h.shippingZones)
	if err != nil {
		if h.log != nil {
			h.log.Error("storefront.sell_to.zones_failed", err, nil)
		}
		return nil
	}
	return shipping.ActiveCountryCodes(zones)
}

// sellToCountryAllowed reports whether the shopper may use this country.
// Without a zone repository any ISO code is allowed, matching checkout before
// zones drove the list. With a repository, only active-zone countries pass.
func (h *StorefrontHandler) sellToCountryAllowed(ctx context.Context, code string) bool {
	normalized := storefrontNormalizeCountry(code)
	if normalized == "" {
		return false
	}
	if h == nil || h.shippingZones == nil {
		return true
	}
	for _, candidate := range h.sellToCodes(ctx) {
		if candidate == normalized {
			return true
		}
	}
	return false
}

func (h *StorefrontHandler) unsoldCountryMessage(ctx context.Context, code string) string {
	if h.sellToCountryAllowed(ctx, code) {
		return ""
	}
	if h.shippingZones != nil && len(h.sellToCodes(ctx)) == 0 {
		return h.T(ctx, "This shop is not selling to any country yet.")
	}
	return h.T(ctx, "Choose a country this shop sells to.")
}

func storefrontNormalizeCountry(code string) string {
	normalized, err := order.ValidateDestinationCountry(code)
	if err != nil {
		return ""
	}
	return normalized
}

// storefrontCountryName is the country's name in lang (CLDR, PR-2235),
// English when lang has no names.
func storefrontCountryName(lang, code string) string {
	code = storefrontNormalizeCountry(code)
	if code == "" {
		return ""
	}
	region, err := language.ParseRegion(code)
	if err != nil || !region.IsCountry() {
		return code
	}
	name := ""
	if tag, err := language.Parse(lang); err == nil {
		name = display.Regions(tag).Name(region)
	}
	if name == "" {
		name = display.English.Regions().Name(region)
	}
	if name == "" || name == code {
		return code
	}
	return name
}

func storefrontCountryLabel(lang, code string) string {
	code = strings.TrimSpace(code)
	if name := storefrontCountryName(lang, code); name != "" {
		return name
	}
	return code
}
