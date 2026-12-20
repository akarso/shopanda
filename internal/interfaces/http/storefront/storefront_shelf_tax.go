package storefront

import (
	"context"
	"net/http"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/application/composition"
	pricingApp "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
)

// shelfTaxResolver finds a product's VAT for the storefront (PR-1913d).
type shelfTaxResolver interface {
	ForProduct(ctx context.Context, p *catalog.Product, storeID, country string) (pricingApp.ShelfTax, error)
	ForProducts(ctx context.Context, products []*catalog.Product, storeID, country string) (map[string]pricingApp.ShelfTax, error)
	Settings(ctx context.Context, storeID string) (pricingApp.ShelfTax, error)
}

// WithShelfTax shows product page prices gross with a VAT note (PR-1913d).
// Without it prices show as entered and no note.
func (h *StorefrontHandler) WithShelfTax(resolver shelfTaxResolver) *StorefrontHandler {
	h.shelfTax = resolver
	return h
}

// StorefrontPriceTaxDetails is the VAT note under a product price, from the
// Settings → Tax display switches. Themes lay the fields out; empty fields
// are not shown.
type StorefrontPriceTaxDetails struct {
	TaxRateText   string // "incl. 23% VAT" (Show tax rate, default on); "incl. 23% VAT (23,00 zł)" with Show tax amount on too
	PriceNetText  string // "100,00 zł net" (Show net price)
	TaxAmountText string // "VAT 23,00 zł" (Show tax amount with Show tax rate off)
}

// productShelfTax resolves the PDP product's VAT for the request store and
// its country (the destination is not known on a product page; checkout
// taxes by the shipping country). Errors are logged and the page shows
// prices as entered. The page carries TaxDisplayTag, also on a fallback,
// so a tax settings save purges it.
func (h *StorefrontHandler) productShelfTax(r *http.Request, product *catalog.Product) (pricingApp.ShelfTax, bool) {
	if h == nil || h.shelfTax == nil || product == nil {
		return pricingApp.ShelfTax{}, false
	}
	cacheapp.AddPageTags(r.Context(), cacheapp.TaxDisplayTag())
	st := store.FromContext(r.Context())
	if st == nil {
		return pricingApp.ShelfTax{}, false
	}
	shelf, err := h.shelfTax.ForProduct(r.Context(), product, st.ID, st.Country)
	if err != nil {
		if h.log != nil {
			h.log.Error("storefront.shelf_tax_failed", err, map[string]interface{}{"product_id": product.ID})
		}
		return pricingApp.ShelfTax{}, false
	}
	return shelf, true
}

// shelfGross is an entered amount as the shopper pays it: unchanged when
// entered prices include VAT, plus VAT when they do not.
func shelfGross(amount int64, currency string, shelf pricingApp.ShelfTax) (int64, bool) {
	if shelf.Included || shelf.RateBps <= 0 {
		return amount, true
	}
	m, err := shared.NewMoney(amount, currency)
	if err != nil {
		return amount, false
	}
	out, err := tax.Shelf(m, shelf.RateBps, false)
	if err != nil {
		return amount, false
	}
	return out.Gross.Amount(), true
}

// applyShelfGross turns the PDP's entered prices into gross for a store
// whose entered prices exclude VAT, so the price, the Omnibus 30-day line
// and JSON-LD name what checkout charges. A store with VAT inside its
// prices, or no rate, is unchanged.
func applyShelfGross(money locale.Formatter, form *StorefrontCartFormData, ctx *composition.ProductContext, shelf pricingApp.ShelfTax) {
	if shelf.Included || shelf.RateBps <= 0 || ctx == nil {
		return
	}
	gross := func(amount int64, currency string) int64 {
		g, _ := shelfGross(amount, currency, shelf)
		return g
	}
	rangeText := ""
	if form != nil && form.HasSellPrice {
		cur := form.SellPriceCurrency
		form.SellPriceMin = gross(form.SellPriceMin, cur)
		form.SellPriceMax = gross(form.SellPriceMax, cur)
		if form.SellPriceMin == form.SellPriceMax {
			if form.PriceText != "" {
				form.PriceText = formatStorefrontMoney(money, form.SellPriceMin, cur)
			}
		} else {
			rangeText = storefrontPriceRangeText(money, form.SellPriceMin, form.SellPriceMax, cur)
			if form.PriceText != "" {
				form.PriceText = rangeText
			}
		}
	}
	if offer, ok := composition.OfferFromMeta(ctx.Meta); ok && offer.Amount != nil {
		cur := offer.Currency
		if cur == "" {
			cur = ctx.Currency
		}
		g := gross(*offer.Amount, cur)
		offer.Amount = &g
		ctx.Meta[composition.MetaOffer] = offer
	}
	for i := range ctx.Blocks {
		data := ctx.Blocks[i].Data
		if data == nil {
			continue
		}
		switch ctx.Blocks[i].Type {
		case "price_indication":
			cur, _ := data["currency"].(string)
			for _, key := range []string{"current_price", "lowest_30d_price"} {
				if raw, ok := data[key].(string); ok {
					data[key] = grossMajor(raw, cur, gross)
				}
			}
			if _, ok := data["sell_price"].(string); ok && rangeText != "" {
				data["sell_price"] = rangeText
			}
		case "jsonld":
			raw, _ := data["jsonld"].(map[string]interface{})
			offers, _ := raw["offers"].(map[string]interface{})
			if offers == nil {
				continue
			}
			cur, _ := offers["priceCurrency"].(string)
			if price, ok := offers["price"].(string); ok {
				offers["price"] = grossMajor(price, cur, gross)
			}
		}
	}
}

// grossMajor converts a machine major-unit string ("12.99"); an unparsable
// value is returned unchanged.
func grossMajor(raw, currency string, gross func(int64, string) int64) string {
	minor, _, ok := parseStorefrontMajorUnits(raw, locale.Exponent(currency))
	if !ok {
		return raw
	}
	return locale.MajorUnits(gross(minor, currency), currency)
}

// productTaxDetails builds the VAT note for the PDP price. A price range
// gets the rate only; one price also gets its net and VAT when switched on.
func (h *StorefrontHandler) productTaxDetails(r *http.Request, form *StorefrontCartFormData, ctx *composition.ProductContext, shelf pricingApp.ShelfTax, ok bool) StorefrontPriceTaxDetails {
	if !ok || shelf.RateBps <= 0 {
		return StorefrontPriceTaxDetails{}
	}
	if form != nil && form.HideCatalogPrice {
		return StorefrontPriceTaxDetails{}
	}
	money := storefrontLocale(r.Context())
	var out StorefrontPriceTaxDetails
	if shelf.Display.TaxRate {
		out.TaxRateText = h.T(r.Context(), "incl. {rate}% VAT", "rate", money.Percent(shelf.RateBps))
	}
	amount, currency, single := productSingleGross(form, ctx)
	if !single {
		return out
	}
	m, err := shared.NewMoney(amount, currency)
	if err != nil {
		return out
	}
	split, err := tax.Shelf(m, shelf.RateBps, true) // amount is already gross
	if err != nil {
		return out
	}
	if shelf.Display.NetPrice {
		out.PriceNetText = h.T(r.Context(), "{amount} net", "amount", money.Money(split.Net))
	}
	if shelf.Display.TaxAmount {
		vat := money.Money(split.VAT)
		if shelf.Display.TaxRate {
			// One phrase, not "incl. 23% VAT VAT 23,00 zł" (PR-2150).
			out.TaxRateText = h.T(r.Context(), "incl. {rate}% VAT ({amount})", "rate", money.Percent(shelf.RateBps), "amount", vat)
		} else {
			out.TaxAmountText = h.T(r.Context(), "VAT {amount}", "amount", vat)
		}
	}
	return out
}

// productSingleGross is the one gross price the PDP shows, if it shows one
// (not a range).
func productSingleGross(form *StorefrontCartFormData, ctx *composition.ProductContext) (int64, string, bool) {
	if form != nil && form.HasSellPrice {
		if form.SellPriceMin != form.SellPriceMax {
			return 0, "", false
		}
		return form.SellPriceMin, form.SellPriceCurrency, true
	}
	if ctx == nil {
		return 0, "", false
	}
	offer, ok := composition.OfferFromMeta(ctx.Meta)
	if !ok || offer.Amount == nil {
		return 0, "", false
	}
	cur := offer.Currency
	if cur == "" {
		cur = ctx.Currency
	}
	return *offer.Amount, cur, true
}

// withCardShelfTax shows product cards (listing, search, recommendations)
// like the product page (PR-1913h): the price and Omnibus amount gross for a
// store whose entered prices exclude VAT, and "incl. 23% VAT" when "Show
// tax rate" is on. Net price and VAT amount stay on the product page. One
// settings read and one rate read per tax class per call. Errors are logged
// and the cards keep their entered prices.
func (h *StorefrontHandler) withCardShelfTax(ctx context.Context, cards []StorefrontProductCard, products []*catalog.Product) []StorefrontProductCard {
	if h == nil || h.shelfTax == nil || len(cards) == 0 {
		return cards
	}
	st := store.FromContext(ctx)
	if st == nil {
		return cards
	}
	cacheapp.AddPageTags(ctx, cacheapp.TaxDisplayTag())
	shelves, err := h.shelfTax.ForProducts(ctx, products, st.ID, st.Country)
	if err != nil {
		if h.log != nil {
			h.log.Error("storefront.shelf_tax_failed", err, map[string]interface{}{"cards": len(cards)})
		}
		return cards
	}
	money := storefrontLocale(ctx)
	for i := range cards {
		card := &cards[i]
		shelf, ok := shelves[card.productID]
		if !ok || shelf.RateBps <= 0 || card.PriceText == "" {
			continue
		}
		if !shelf.Included {
			if g, ok := shelfGross(card.priceAmount, card.priceCurrency, shelf); ok {
				card.priceAmount = g
				card.PriceText = formatStorefrontMoney(money, g, card.priceCurrency)
			}
			if card.OmnibusLowest30d != "" {
				card.OmnibusLowest30d = grossMajor(card.OmnibusLowest30d, card.OmnibusCurrency, func(amount int64, currency string) int64 {
					g, _ := shelfGross(amount, currency, shelf)
					return g
				})
				card.OmnibusText = omnibusText(money, card.OmnibusLowest30d, card.OmnibusCurrency)
			}
		}
		if shelf.Display.TaxRate {
			card.TaxRateText = h.T(ctx, "incl. {rate}% VAT", "rate", money.Percent(shelf.RateBps))
		}
	}
	return cards
}

// withCatalogTaxClasses gives listing products (built from search hits,
// which do not carry it) their own tax class from the catalog, in one
// lookup (PR-1913e), so a card's rate matches the product page. Without
// the resolver it returns products unchanged; a lookup error is logged and
// returns nil, so the cards keep their entered prices.
func (h *StorefrontHandler) withCatalogTaxClasses(ctx context.Context, products []*catalog.Product) []*catalog.Product {
	if h == nil || h.shelfTax == nil || h.repo == nil || len(products) == 0 {
		return products
	}
	ids := make([]string, 0, len(products))
	for _, p := range products {
		if p != nil {
			ids = append(ids, p.ID)
		}
	}
	found, err := catalog.LookupProducts(ctx, h.repo, ids)
	if err != nil {
		if h.log != nil {
			h.log.Error("storefront.shelf_tax_failed", err, map[string]interface{}{"products": len(ids)})
		}
		return nil
	}
	out := make([]*catalog.Product, 0, len(products))
	for _, p := range products {
		if p == nil {
			continue
		}
		cp := *p
		if full := found[p.ID]; full != nil {
			cp.TaxClass = full.TaxClass
		}
		out = append(out, &cp)
	}
	return out
}
