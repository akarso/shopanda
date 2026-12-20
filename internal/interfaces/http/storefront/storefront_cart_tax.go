package storefront

import (
	"net/http"

	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// withCartTax shows cart and checkout lines gross and adds the Net / VAT
// per rate / products total rows (PR-1913i). The rates come from checkout's
// pricing preview for country: the shipping country once the shopper gave
// one, else the store's. Line prices become gross in both modes; the rows
// are added when any Settings → Tax display switch is on. Without checkout,
// the shelf tax resolver or a store, or when the preview fails (logged),
// the lines stay as entered. Summary.subtotal is not changed: shipping
// limits read it.
func (h *StorefrontHandler) withCartTax(r *http.Request, items []StorefrontCartItem, summary *StorefrontCartSummary, country string) {
	if h == nil || h.checkout == nil || h.shelfTax == nil || summary == nil || summary.cart == nil || len(summary.cart.Items) == 0 {
		return
	}
	ctx := r.Context()
	st := store.FromContext(ctx)
	if st == nil {
		return
	}
	if country == "" {
		country = st.Country
	}
	if country == "" {
		return
	}
	err := func() error {
		preview, err := h.previewCheckoutPricing(r, summary.cart, country)
		if err != nil || preview == nil {
			return err
		}
		settings, err := h.shelfTax.Settings(ctx, st.ID)
		if err != nil {
			return err
		}
		return h.applyCartTax(r, items, summary, preview, settings.Display)
	}()
	if err != nil && h.log != nil {
		logger.WithContext(h.log, ctx).Warn("storefront.cart_tax_failed", map[string]interface{}{"error": err.Error(), "country": country})
	}
}

// applyCartTax works on copies and writes items and summary only when every
// amount converted, so a failure leaves the entered display.
func (h *StorefrontHandler) applyCartTax(r *http.Request, items []StorefrontCartItem, summary *StorefrontCartSummary, preview *checkoutApp.PricingPreview, display tax.DisplaySettings) error {
	ctx := r.Context()
	money := storefrontLocale(ctx)
	text := func(m shared.Money) string { return formatStorefrontMoney(money, m.Amount(), m.Currency()) }
	currency := summary.cart.Currency

	lines := make([]StorefrontCartItem, len(items))
	copy(lines, items)
	subtotal, err := shared.Zero(currency)
	if err != nil {
		return err
	}
	for i := range lines {
		rate := preview.LineRates[lines[i].VariantID]
		unit, err := cartGross(lines[i].unitPrice, rate, preview.TaxIncluded)
		if err != nil {
			return err
		}
		entered, err := lines[i].unitPrice.MulChecked(int64(lines[i].Quantity))
		if err != nil {
			return err
		}
		line, err := cartGross(entered, rate, preview.TaxIncluded)
		if err != nil {
			return err
		}
		if subtotal, err = subtotal.AddChecked(line); err != nil {
			return err
		}
		lines[i].UnitPriceText, lines[i].LineTotalText = text(unit), text(line)
	}
	out := *summary
	out.SubtotalText = text(subtotal)
	if display.NetPrice || display.TaxAmount || display.TaxRate {
		if err := h.cartTaxRows(r, &out, subtotal, preview); err != nil {
			return err
		}
	}
	copy(items, lines)
	*summary = out
	return nil
}

// cartTaxRows fills the breakdown: the preview's total for the products,
// its VAT per rate and Net = total − VAT, so the rows add up. A discount
// row shows when the preview has discounts.
func (h *StorefrontHandler) cartTaxRows(r *http.Request, summary *StorefrontCartSummary, subtotal shared.Money, preview *checkoutApp.PricingPreview) error {
	ctx := r.Context()
	money := storefrontLocale(ctx)
	text := func(m shared.Money) string { return formatStorefrontMoney(money, m.Amount(), m.Currency()) }
	total := preview.GrandTotal
	net := total
	rows := make([]StorefrontTaxRow, 0, len(preview.TaxByRate))
	for _, rt := range preview.TaxByRate {
		var err error
		if net, err = net.Sub(rt.Amount); err != nil {
			return err
		}
		label := h.T(ctx, "VAT")
		if rt.RateBps > 0 {
			label = h.T(ctx, "VAT {rate}%", "rate", money.Percent(rt.RateBps))
		}
		rows = append(rows, StorefrontTaxRow{Label: label, AmountText: text(rt.Amount)})
	}
	summary.DiscountText = ""
	if preview.DiscountsTotal.IsPositive() {
		discount, err := subtotal.Sub(total)
		if err != nil {
			return err
		}
		if discount.IsPositive() {
			summary.DiscountText = formatStorefrontMoney(money, -discount.Amount(), discount.Currency())
		}
	}
	summary.ShowTaxBreakdown = true
	summary.NetText = text(net)
	summary.TaxRows = rows
	summary.TotalText = text(total)
	return nil
}

// cartGross is amount as the shopper pays it at rateBps.
func cartGross(amount shared.Money, rateBps int, included bool) (shared.Money, error) {
	if rateBps <= 0 {
		return amount, nil
	}
	split, err := tax.Shelf(amount, rateBps, included)
	if err != nil {
		return shared.Money{}, err
	}
	return split.Gross, nil
}

// renderCheckout renders a checkout step with its lines and summary in the
// tax display (withCartTax, PR-1913i) for the address country.
func (h *StorefrontHandler) renderCheckout(w http.ResponseWriter, r *http.Request, name string, page StorefrontCheckoutPageData) {
	h.renderCheckoutStatus(w, r, name, page, http.StatusOK)
}

func (h *StorefrontHandler) renderCheckoutStatus(w http.ResponseWriter, r *http.Request, name string, page StorefrontCheckoutPageData, status int) {
	items := make([]StorefrontCartItem, len(page.Items))
	copy(items, page.Items)
	page.Items = items
	h.withCartTax(r, page.Items, &page.Summary, page.Address.Country)
	h.renderPageStatus(w, r, name, page, status)
}
