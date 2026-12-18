package storefront

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/akarso/shopanda/internal/domain/translation"
	"html/template"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	platformAuth "github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/requestctx"
	"github.com/akarso/shopanda/pkg/storefrontsession"
)

var storefrontMiniCartTemplate = template.Must(template.New("storefront-mini-cart").Parse(`
<section class="mini-cart-panel" aria-label="{{ .Words.Panel }}">
    <div class="mini-cart-panel__header">
        <strong>{{ .Words.Cart }}</strong>
        <a href="{{ .CartURL }}">{{ .Words.ViewCart }}</a>
    </div>
    {{ if .Items }}
    <ul class="mini-cart-panel__items">
        {{ range .Items }}
        <li>
            <div>
                <strong>{{ .ProductName }}</strong>
                {{ if .VariantName }}<span>{{ .VariantName }}</span>{{ end }}
            </div>
            <div>
                <span>{{ .Quantity }} x {{ .UnitPriceText }}</span>
            </div>
        </li>
        {{ end }}
    </ul>
    <div class="mini-cart-panel__footer">
        <span>{{ .Words.Items }}</span>
        <strong>{{ .Summary.SubtotalText }}</strong>
    </div>
    {{ else }}
    <p class="muted-note">{{ .EmptyMessage }}</p>
    {{ end }}
</section>`))

// StorefrontCartFormData provides the first available add-to-cart action from the PDP.
type StorefrontCartFormData struct {
	Action          string
	VariantID       string
	ProductID       string
	Quantity        int
	RedirectTo      string
	ExtensionFields []StorefrontCartExtensionField
	Options         []StorefrontConfigurableOption
	Combinations    []StorefrontConfigurableCombination
	PriceText       string
	// HasSellPrice is set when at least one bound variant has a price.
	// SellPriceMin and SellPriceMax are minor units of SellPriceCurrency.
	HasSellPrice       bool
	SellPriceMin       int64
	SellPriceMax       int64
	SellPriceCurrency  string
	SellPriceVariantID string
	// Unavailable means the product has options and nothing is bound to them,
	// the option rows could not be loaded, or no bound variant has a usable
	// price. The page shows that state and does not render Add to cart.
	Unavailable bool
	// HideCatalogPrice drops the composition offer and price indication so a
	// failed bound-price load cannot leave the first variant's amount.
	HideCatalogPrice bool
	// boundPrices is the request-currency amount of each priced binding.
	// It is not rendered. The 30-day line uses it.
	boundPrices []boundVariantPrice
}

type boundVariantPrice struct {
	VariantID string
	Amount    int64
}

// StorefrontConfigurableCombination is one bound set of option values.
// Value is posted as the combination field. It uses option=value parts
// joined by |, sorted by option code.
type StorefrontConfigurableCombination struct {
	Value string
	Label string
}

// StorefrontConfigurableOption is one select on a configurable product page.
type StorefrontConfigurableOption struct {
	Code   string
	Label  string
	Values []StorefrontConfigurableOptionValue
}

// StorefrontConfigurableOptionValue is one choice in a configurable select.
type StorefrontConfigurableOptionValue struct {
	Code  string
	Label string
}

type StorefrontCartExtensionField struct {
	Code     string
	FormName string
	Label    string
	Type     string
	Required bool
	// Options are the enum values, kept for themes written before PR-1957.
	Options []string
	// Choices pair each enum value with its label in the request language
	// (else the default label, else the value).
	Choices []StorefrontCartExtensionChoice
}

// StorefrontCartExtensionChoice is one enum option of a cart form field.
type StorefrontCartExtensionChoice struct {
	Value string
	Label string
}

type StorefrontCartItem struct {
	ProductName   string
	ProductSlug   string
	VariantName   string
	VariantSKU    string
	VariantID     string
	Quantity      int
	UnitPriceText string
	LineTotalText string
	Extensions    []StorefrontCartExtensionDisplay
	// Backorder is set when the line is above stock on hand and the rest
	// is sold on backorder (PR-1982).
	Backorder bool
	productID string       // cross-sell lookup (PR-1980)
	unitPrice shared.Money // entered unit price, for the gross display (PR-1913i)
}

type StorefrontCartExtensionDisplay struct {
	Label string
	Value string
}

type StorefrontCartSummary struct {
	ItemCount     int
	TotalQuantity int
	SubtotalText  string
	// Tax breakdown (PR-1913i), set when a Settings → Tax display switch is
	// on: products' Net, VAT per rate and their gross total, with the
	// discount when one applies. Shipping is not included.
	ShowTaxBreakdown bool
	DiscountText     string
	NetText          string
	TaxRows          []StorefrontTaxRow
	TotalText        string
	// subtotal stays the entered amount: shipping limits use it.
	subtotal shared.Money
	cart     *cart.Cart
}

// StorefrontTaxRow is one VAT line of the cart summary ("VAT 23%").
type StorefrontTaxRow struct {
	Label      string
	AmountText string
}

type StorefrontCartPageData struct {
	Layout       StorefrontLayoutData
	Theme        interface{}
	Items        []StorefrontCartItem
	Summary      StorefrontCartSummary
	EmptyMessage string
	ClaimNotice  string
	CrossSells   []StorefrontProductCard // empty hides the block (PR-1980)
}

type storefrontMiniCartData struct {
	CartURL      string
	Items        []StorefrontCartItem
	Summary      StorefrontCartSummary
	EmptyMessage string
	Words        storefrontMiniCartWords
}

// storefrontMiniCartWords is the mini cart's text in the request language
// (PR-2235; the fragment template is Go, not theme, so it has no t).
type storefrontMiniCartWords struct {
	Panel, Cart, ViewCart, Items string
}

func (h *StorefrontHandler) Cart() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.hasTemplate(r.Context(), "cart") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		page, err := h.buildCartPageResponse(w, r)
		if err != nil {
			h.logStorefrontCartError("storefront.cart.page.build_failed", err, r, nil)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		page.CrossSells = h.crossSellCards(r, page.Items)
		h.renderPage(w, r, "cart", page)
	}
}

func (h *StorefrontHandler) CartCountFragment() http.HandlerFunc {
	return withFragmentCacheControl(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(h.cartLabelBestEffort(r, h.T(r.Context(), "Cart ({count})", "count", 0))))
	})
}

func (h *StorefrontHandler) MiniCartFragment() http.HandlerFunc {
	return withFragmentCacheControl(func(w http.ResponseWriter, r *http.Request) {
		page, err := h.buildCartPageResponse(nil, r)
		if err != nil {
			h.log.Error("storefront.mini_cart.build_failed", err, map[string]interface{}{"path": r.URL.Path})
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		var buf bytes.Buffer
		if err := storefrontMiniCartTemplate.Execute(&buf, storefrontMiniCartData{
			CartURL:      page.Layout.CartURL,
			Items:        page.Items,
			Summary:      page.Summary,
			EmptyMessage: page.EmptyMessage,
			Words: storefrontMiniCartWords{
				Panel:    h.T(r.Context(), "Mini cart"),
				Cart:     h.T(r.Context(), "Cart"),
				ViewCart: h.T(r.Context(), "View cart"),
				Items:    h.Tn(r.Context(), "{count} item", page.Summary.TotalQuantity),
			},
		}); err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(buf.Bytes())
	})
}

func (h *StorefrontHandler) AddToCart() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		variantID, status, errText := h.variantIDForAdd(r)
		if errText != "" {
			http.Error(w, errText, status)
			return
		}
		quantity := 1
		if raw := strings.TrimSpace(r.FormValue("quantity")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed <= 0 {
				http.Error(w, "quantity must be a positive integer", http.StatusBadRequest)
				return
			}
			quantity = parsed
		}
		currentCart, err := h.ensureCartForRequest(w, r)
		if err != nil {
			h.logStorefrontCartError("storefront.cart.add.ensure_failed", err, r, map[string]interface{}{
				"variant_id": variantID,
				"quantity":   quantity,
			})
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		r = withRequestAssignment(r, assignmentContextFromRequest(r))
		customerID := storefrontCustomerID(r)
		if _, err := h.addLineToStorefrontCart(r, currentCart, customerID, variantID, quantity, h.storefrontExtensionInputsFromForm(r)); err != nil {
			status := http.StatusInternalServerError
			if apperror.Is(err, apperror.CodeValidation) {
				status = http.StatusUnprocessableEntity
			}
			if status == http.StatusInternalServerError {
				h.logStorefrontCartError("storefront.cart.add.failed", err, r, map[string]interface{}{
					"cart_id":     currentCart.ID,
					"customer_id": customerID,
					"variant_id":  variantID,
					"quantity":    quantity,
				})
			}
			http.Error(w, h.storefrontCartCustomerMessage(r.Context(), err, status), status)
			return
		}
		h.writeCartMutationResponse(w, r, strings.TrimSpace(r.FormValue("redirect_to")), false, false)
	}
}

func (h *StorefrontHandler) UpdateCart() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		currentCart, err := h.currentCart(r)
		if err != nil {
			h.logStorefrontCartError("storefront.cart.update.load_failed", err, r, nil)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if currentCart == nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		variantID := strings.TrimSpace(r.FormValue("variant_id"))
		quantity, err := strconv.Atoi(strings.TrimSpace(r.FormValue("quantity")))
		if variantID == "" || err != nil || quantity <= 0 {
			http.Error(w, "invalid cart update", http.StatusBadRequest)
			return
		}
		if _, err := h.carts.UpdateItemQuantity(r.Context(), currentCart.ID, storefrontCustomerID(r), variantID, quantity); err != nil {
			status := http.StatusInternalServerError
			if apperror.Is(err, apperror.CodeValidation) {
				status = http.StatusUnprocessableEntity
			}
			if apperror.Is(err, apperror.CodeNotFound) {
				status = http.StatusNotFound
			}
			if status == http.StatusInternalServerError {
				h.logStorefrontCartError("storefront.cart.update.failed", err, r, map[string]interface{}{
					"cart_id":     currentCart.ID,
					"customer_id": storefrontCustomerID(r),
					"variant_id":  variantID,
					"quantity":    quantity,
				})
			}
			http.Error(w, h.storefrontCartCustomerMessage(r.Context(), err, status), status)
			return
		}
		h.writeCartMutationResponse(w, r, "/cart", true, true)
	}
}

func (h *StorefrontHandler) RemoveCartItem() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid form body", http.StatusBadRequest)
			return
		}
		currentCart, err := h.currentCart(r)
		if err != nil {
			h.logStorefrontCartError("storefront.cart.remove.load_failed", err, r, nil)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		if currentCart == nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		variantID := strings.TrimSpace(r.FormValue("variant_id"))
		if variantID == "" {
			http.Error(w, "variant_id is required", http.StatusBadRequest)
			return
		}
		if _, err := h.carts.RemoveItem(r.Context(), currentCart.ID, storefrontCustomerID(r), variantID); err != nil {
			status := http.StatusInternalServerError
			if apperror.Is(err, apperror.CodeValidation) {
				status = http.StatusUnprocessableEntity
			}
			if apperror.Is(err, apperror.CodeNotFound) {
				status = http.StatusNotFound
			}
			if status == http.StatusInternalServerError {
				h.logStorefrontCartError("storefront.cart.remove.failed", err, r, map[string]interface{}{
					"cart_id":     currentCart.ID,
					"customer_id": storefrontCustomerID(r),
					"variant_id":  variantID,
				})
			}
			http.Error(w, h.storefrontCartCustomerMessage(r.Context(), err, status), status)
			return
		}
		h.writeCartMutationResponse(w, r, "/cart", true, true)
	}
}

func (h *StorefrontHandler) writeCartMutationResponse(w http.ResponseWriter, r *http.Request, fallbackRedirect string, renderCartPage bool, emitCartUpdated bool) {
	if emitCartUpdated {
		w.Header().Set("HX-Trigger", "cart-updated")
	}
	if storefrontIsHTMX(r) && renderCartPage {
		page, err := h.buildCartPageResponse(w, r)
		if err != nil {
			h.logStorefrontCartError("storefront.cart.mutation_response.build_failed", err, r, nil)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		page.CrossSells = h.crossSellCards(r, page.Items)
		h.renderPage(w, r, "cart", page)
		return
	}
	if storefrontIsHTMX(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	redirectTo := strings.TrimSpace(r.FormValue("redirect_to"))
	if redirectTo == "" {
		redirectTo = fallbackRedirect
	}
	redirectTo = storefrontSafeRedirectPath(redirectTo, fallbackRedirect)
	http.Redirect(w, r, redirectTo, http.StatusSeeOther)
}

func (h *StorefrontHandler) buildCartPageResponse(w http.ResponseWriter, r *http.Request) (StorefrontCartPageData, error) {
	layout := h.layoutDataBestEffort(w, r)
	currentCart, err := h.currentCart(r)
	if err != nil {
		return StorefrontCartPageData{}, err
	}
	page, err := h.buildCartPageData(r, layout, currentCart)
	if err != nil {
		return StorefrontCartPageData{}, err
	}
	page.ClaimNotice = layout.ClaimNotice
	// Cart page, mini cart and cart updates: store country (PR-1913i).
	h.withCartTax(r, page.Items, &page.Summary, "")
	return page, nil
}

func (h *StorefrontHandler) buildCartPageData(r *http.Request, layout StorefrontLayoutData, currentCart *cart.Cart) (StorefrontCartPageData, error) {
	money := storefrontLocale(r.Context())
	page := StorefrontCartPageData{
		Layout:       layout,
		Theme:        h.themeMeta(r.Context()),
		EmptyMessage: h.T(r.Context(), "Your cart is empty."),
	}
	if currentCart == nil || len(currentCart.Items) == 0 {
		page.Summary.SubtotalText = formatStorefrontMoney(money, 0, storefrontCurrency(r))
		return page, nil
	}
	items := make([]StorefrontCartItem, 0, len(currentCart.Items))
	subtotal := shared.MustZero(currentCart.Currency)
	for _, item := range currentCart.Items {
		lineTotal, err := item.UnitPrice.MulChecked(int64(item.Quantity))
		if err != nil {
			return StorefrontCartPageData{}, err
		}
		subtotal, err = subtotal.AddChecked(lineTotal)
		if err != nil {
			return StorefrontCartPageData{}, err
		}
		cartItem, err := h.storefrontCartItem(r, currentCart.ID, item, lineTotal)
		if err != nil {
			return StorefrontCartPageData{}, err
		}
		items = append(items, cartItem)
	}
	page.Items = items
	page.Summary = StorefrontCartSummary{
		ItemCount:     len(currentCart.Items),
		TotalQuantity: currentCart.TotalQuantity(),
		SubtotalText:  formatStorefrontMoney(money, subtotal.Amount(), subtotal.Currency()),
		subtotal:      subtotal,
		cart:          currentCart,
	}
	return page, nil
}

func (h *StorefrontHandler) storefrontCartItem(r *http.Request, cartID string, item cart.Item, lineTotal shared.Money) (StorefrontCartItem, error) {
	money := storefrontLocale(r.Context())
	view := StorefrontCartItem{
		ProductName:   item.VariantID,
		VariantID:     item.VariantID,
		Quantity:      item.Quantity,
		UnitPriceText: formatStorefrontMoney(money, item.UnitPrice.Amount(), item.UnitPrice.Currency()),
		LineTotalText: formatStorefrontMoney(money, lineTotal.Amount(), lineTotal.Currency()),
		unitPrice:     item.UnitPrice,
	}
	if h.extensions != nil {
		extensions, err := cartItemExtensions(r.Context(), h.extensions, cartID, item.VariantID)
		if err != nil {
			return StorefrontCartItem{}, err
		}
		view.Extensions = storefrontExtensionDisplays(h.text(r.Context()), extensions)
	}
	if h.variants == nil {
		return view, nil
	}
	variant, err := h.variants.FindByID(r.Context(), item.VariantID)
	if err != nil {
		return StorefrontCartItem{}, err
	}
	if variant == nil {
		return view, nil
	}
	view.VariantName = variant.Name
	view.VariantSKU = variant.SKU
	view.productID = variant.ProductID
	if h.repo == nil {
		return view, nil
	}
	product, err := h.repo.FindByID(r.Context(), variant.ProductID)
	if err != nil {
		return StorefrontCartItem{}, err
	}
	if product == nil {
		return view, nil
	}
	view.ProductName = product.Name
	view.ProductSlug = product.Slug
	view.Backorder = h.cartLineOnBackorder(r.Context(), product.ID, item.VariantID, item.Quantity)
	return view, nil
}

func (h *StorefrontHandler) resolveCartForm(r *http.Request, productID string) *StorefrontCartFormData {
	if h.variants == nil || h.carts == nil || productID == "" {
		return nil
	}
	variants, err := h.variants.ListByProductID(r.Context(), productID, 0, 1)
	if err != nil {
		h.log.Warn("storefront.cart.variants_load_failed", map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": productID,
			"error":      err.Error(),
		})
		return nil
	}
	if len(variants) == 0 {
		return nil
	}
	return &StorefrontCartFormData{
		Action:          "/cart/add",
		VariantID:       variants[0].ID,
		Quantity:        1,
		RedirectTo:      r.URL.Path,
		ExtensionFields: h.storefrontCartExtensionFields(translation.LanguageFromContext(r.Context())),
	}
}

func (h *StorefrontHandler) cartFormForProduct(r *http.Request, product *catalog.Product) *StorefrontCartFormData {
	if product == nil {
		return nil
	}
	form := h.resolveCartForm(r, product.ID)
	if form == nil || product.Type != catalog.TypeConfigurable {
		return form
	}
	if h.configurableOptions == nil || h.configurableBindings == nil {
		h.log.Warn("storefront.cart.configurable_unwired", map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": product.ID,
		})
		form.VariantID = ""
		form.Unavailable = true
		return form
	}
	options, err := h.configurableOptions.ListByProductID(r.Context(), product.ID)
	if err != nil {
		h.log.Warn("storefront.cart.configurable_options_failed", map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": product.ID,
			"error":      err.Error(),
		})
		form.VariantID = ""
		form.Unavailable = true
		return form
	}
	if len(options) == 0 {
		return form
	}
	form.ProductID = product.ID
	form.VariantID = ""
	bindings, err := h.configurableBindings.List(r.Context(), product.ID)
	if err != nil {
		h.log.Warn("storefront.cart.configurable_bindings_failed", map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": product.ID,
			"error":      err.Error(),
		})
		form.Unavailable = true
		return form
	}
	if len(bindings) == 0 {
		form.Unavailable = true
		return form
	}
	priced, hideCatalogPrice := h.prepareConfigurablePrices(r, form, bindings)
	if hideCatalogPrice {
		form.Options = nil
		form.Combinations = nil
		form.VariantID = ""
		form.Unavailable = true
		form.HideCatalogPrice = true
		return form
	}
	if !fillConfigurableChoices(form, options, priced) {
		form.Options = nil
		form.Combinations = nil
		form.Unavailable = true
		return form
	}
	return form
}

// fillConfigurableChoices offers one select per option when the product has
// a single option, and one list of complete combinations when it has more.
// A false result means no binding is a complete set for the current options.
func fillConfigurableChoices(form *StorefrontCartFormData, options []catalog.ConfigurableOption, bindings []catalog.ConfigurableVariantBinding) bool {
	if len(options) > 1 {
		form.Combinations = configurableCombinations(options, bindings)
		return len(form.Combinations) > 0
	}
	allowed := map[string]struct{}{}
	for _, binding := range bindings {
		for _, sel := range binding.Selections {
			if sel.OptionCode == options[0].Code {
				allowed[sel.ValueCode] = struct{}{}
			}
		}
	}
	row := StorefrontConfigurableOption{Code: options[0].Code, Label: options[0].Label}
	for _, value := range options[0].Values {
		if _, ok := allowed[value.Code]; !ok {
			continue
		}
		row.Values = append(row.Values, StorefrontConfigurableOptionValue{Code: value.Code, Label: value.Label})
	}
	if len(row.Values) == 0 {
		return false
	}
	form.Options = []StorefrontConfigurableOption{row}
	return true
}

func configurableCombinations(options []catalog.ConfigurableOption, bindings []catalog.ConfigurableVariantBinding) []StorefrontConfigurableCombination {
	out := make([]StorefrontConfigurableCombination, 0, len(bindings))
	seen := map[string]struct{}{}
	for _, binding := range bindings {
		if err := catalog.ValidateBindingSelections(options, binding.Selections); err != nil {
			continue
		}
		value, err := combinationFormValue(binding.Selections)
		if err != nil {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, StorefrontConfigurableCombination{
			Value: value,
			Label: combinationLabel(options, binding.Selections),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

func combinationFormValue(selections []catalog.ConfigurableSelection) (string, error) {
	key, err := catalog.CombinationKey(selections)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(key, "\n", "|"), nil
}

func combinationLabel(options []catalog.ConfigurableOption, selections []catalog.ConfigurableSelection) string {
	chosen := make(map[string]string, len(selections))
	for _, sel := range selections {
		chosen[sel.OptionCode] = sel.ValueCode
	}
	labels := make([]string, 0, len(options))
	for _, option := range options {
		code := chosen[option.Code]
		label := code
		for _, value := range option.Values {
			if value.Code == code && value.Label != "" {
				label = value.Label
				break
			}
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, " / ")
}

// prepareConfigurablePrices keeps bindings whose variant has a price in the
// request currency. A missing price lister, a lookup error, or no priced
// variant returns hideCatalogPrice so the page does not keep the first
// variant's amount.
func (h *StorefrontHandler) prepareConfigurablePrices(r *http.Request, form *StorefrontCartFormData, bindings []catalog.ConfigurableVariantBinding) ([]catalog.ConfigurableVariantBinding, bool) {
	money := storefrontLocale(r.Context())
	if h.configurablePrices == nil {
		return nil, true
	}
	ids := make([]string, 0, len(bindings))
	seen := map[string]struct{}{}
	for _, binding := range bindings {
		if binding.VariantID == "" {
			continue
		}
		if _, ok := seen[binding.VariantID]; ok {
			continue
		}
		seen[binding.VariantID] = struct{}{}
		ids = append(ids, binding.VariantID)
	}
	if len(ids) == 0 {
		return nil, true
	}
	storeID := ""
	if s := store.FromContext(r.Context()); s != nil {
		storeID = s.ID
	}
	prices, err := h.configurablePrices.FindByVariantsCurrencyAndStore(r.Context(), ids, storefrontCurrency(r), storeID)
	if err != nil {
		h.log.Warn("storefront.cart.configurable_prices_failed", map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": form.ProductID,
			"error":      err.Error(),
		})
		return nil, true
	}
	priced := make([]catalog.ConfigurableVariantBinding, 0, len(bindings))
	var minAmount, maxAmount int64
	var currency, minVariant string
	found := false
	for _, binding := range bindings {
		price := prices[binding.VariantID]
		if price == nil {
			continue
		}
		priced = append(priced, binding)
		amount := price.Amount.Amount()
		form.boundPrices = append(form.boundPrices, boundVariantPrice{VariantID: binding.VariantID, Amount: amount})
		if !found || amount < minAmount {
			minAmount = amount
			minVariant = binding.VariantID
			currency = price.Amount.Currency()
		}
		if !found || amount > maxAmount {
			maxAmount = amount
		}
		found = true
	}
	if !found {
		return nil, true
	}
	form.HasSellPrice = true
	form.SellPriceMin = minAmount
	form.SellPriceMax = maxAmount
	form.SellPriceCurrency = currency
	form.SellPriceVariantID = minVariant
	if minAmount == maxAmount {
		form.PriceText = formatStorefrontMoney(money, minAmount, currency)
		return priced, false
	}
	form.PriceText = storefrontPriceRangeText(money, minAmount, maxAmount, currency)
	return priced, false
}

// storefrontPriceRangeText is a configurable product's price range.
func storefrontPriceRangeText(money locale.Formatter, minAmount, maxAmount int64, currency string) string {
	return "From " + formatStorefrontMoney(money, minAmount, currency) + " to " + formatStorefrontMoney(money, maxAmount, currency)
}

// configurableVariantHasSellPrice reports whether variantID has a price in
// the request currency. A missing lister is an internal wiring error.
func (h *StorefrontHandler) configurableVariantHasSellPrice(r *http.Request, variantID string) (bool, error) {
	if h.configurablePrices == nil {
		return false, apperror.Internal("configurable prices are not configured")
	}
	if strings.TrimSpace(variantID) == "" {
		return false, nil
	}
	storeID := ""
	if s := store.FromContext(r.Context()); s != nil {
		storeID = s.ID
	}
	prices, err := h.configurablePrices.FindByVariantsCurrencyAndStore(r.Context(), []string{variantID}, storefrontCurrency(r), storeID)
	if err != nil {
		return false, err
	}
	return prices[variantID] != nil, nil
}

func (h *StorefrontHandler) storefrontCartExtensionFields(lang string) []StorefrontCartExtensionField {
	if h.extensions == nil {
		return nil
	}
	fields := extensionapp.PublicFieldsForScope(h.extensions.Registry(), domainext.TargetCartItem)
	out := make([]StorefrontCartExtensionField, 0, len(fields))
	for _, field := range fields {
		// A plugin-only field is public for display, but this form is an
		// untrusted write. Submitting it fails the whole add.
		if field.Access.PluginOnlyWrite {
			continue
		}
		out = append(out, StorefrontCartExtensionField{
			Code:     field.Code,
			FormName: storefrontExtensionFormName(field.Code),
			Label:    field.Label,
			Type:     string(field.Type),
			Required: field.Validation.Required,
			Options:  field.Validation.Options,
			Choices:  storefrontExtensionChoices(field.Validation, lang),
		})
	}
	return out
}

func storefrontExtensionChoices(v domainext.Validation, lang string) []StorefrontCartExtensionChoice {
	if len(v.Options) == 0 {
		return nil
	}
	out := make([]StorefrontCartExtensionChoice, len(v.Options))
	for i, value := range v.Options {
		out[i] = StorefrontCartExtensionChoice{Value: value, Label: v.OptionText(value, lang)}
	}
	return out
}

const storefrontExtensionFormPrefix = "ext__"

func storefrontExtensionFormName(code string) string {
	return storefrontExtensionFormPrefix + strings.ReplaceAll(code, ".", "-")
}

func storefrontExtensionCodeFromFormName(name string) (string, bool) {
	if !strings.HasPrefix(name, storefrontExtensionFormPrefix) {
		return "", false
	}
	code := strings.TrimPrefix(name, storefrontExtensionFormPrefix)
	return strings.ReplaceAll(code, "-", "."), true
}

func (h *StorefrontHandler) storefrontExtensionInputsFromForm(r *http.Request) []domainext.ValueInput {
	if r == nil {
		return nil
	}
	out := make([]domainext.ValueInput, 0)
	for key, values := range r.Form {
		code, ok := storefrontExtensionCodeFromFormName(key)
		if !ok || len(values) == 0 {
			continue
		}
		raw := values[len(values)-1]
		value := interface{}(raw)
		if h.extensions != nil {
			if field, ok := h.extensions.Registry().Get(code); ok {
				if field.Access.PluginOnlyWrite {
					continue
				}
				if field.Type == domainext.FieldTypeBool {
					parsed, err := strconv.ParseBool(raw)
					if err != nil {
						continue
					}
					value = parsed
				}
			}
		}
		out = append(out, domainext.ValueInput{FieldCode: code, Value: value})
	}
	return out
}

func cartExtensionActor(customerID string) string {
	if strings.TrimSpace(customerID) != "" {
		return customerID
	}
	return "guest"
}

func storefrontExtensionDisplays(tx storefrontText, items []cartItemExtensionResponse) []StorefrontCartExtensionDisplay {
	if len(items) == 0 {
		return nil
	}
	out := make([]StorefrontCartExtensionDisplay, 0, len(items))
	for _, item := range items {
		label := item.Label
		if label == "" {
			label = item.FieldCode
		}
		value := formatStorefrontExtensionValue(tx, item.Value)
		if item.ValueLabel != "" {
			value = item.ValueLabel
		}
		out = append(out, StorefrontCartExtensionDisplay{
			Label: label,
			Value: value,
		})
	}
	return out
}

func formatStorefrontExtensionValue(tx storefrontText, value interface{}) string {
	if value == nil {
		return ""
	}
	switch v := value.(type) {
	case bool:
		if v {
			return tx.T("Yes")
		}
		return "No"
	default:
		return fmt.Sprint(v)
	}
}

func (h *StorefrontHandler) cartLabelBestEffort(r *http.Request, fallback string) string {
	if h.carts == nil {
		return fallback
	}
	currentCart, err := h.currentCart(r)
	if err != nil {
		h.log.Warn("storefront.cart.load_failed", map[string]interface{}{
			"path":  r.URL.Path,
			"error": err.Error(),
		})
		return fallback
	}
	if currentCart == nil {
		return h.T(r.Context(), "Cart ({count})", "count", 0)
	}
	return h.T(r.Context(), "Cart ({count})", "count", currentCart.TotalQuantity())
}

func (h *StorefrontHandler) currentCart(r *http.Request) (*cart.Cart, error) {
	if h.carts == nil {
		return nil, nil
	}
	customerID := storefrontCustomerID(r)
	if customerID != "" {
		currentCart, err := h.carts.GetActiveCartByCustomer(r.Context(), customerID)
		if apperror.Is(err, apperror.CodeNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return currentCart, nil
	}
	cartID, ok := storefrontsession.CartIDFromRequest(r)
	if !ok {
		return nil, nil
	}
	currentCart, err := h.carts.GetCart(r.Context(), cartID, storefrontCustomerID(r))
	if apperror.Is(err, apperror.CodeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if currentCart != nil && currentCart.CustomerID != "" {
		return nil, nil
	}
	// A guest cart closed by checkout is not reused: callers that need a
	// cart create a new one (and rewrite the cookie).
	if currentCart != nil && !currentCart.IsActive() {
		return nil, nil
	}
	return currentCart, nil
}

func (h *StorefrontHandler) ensureCartForRequest(w http.ResponseWriter, r *http.Request) (*cart.Cart, error) {
	currentCart, _, err := h.loadOrCreateStorefrontCart(r, w, true)
	return currentCart, err
}

func (h *StorefrontHandler) loadOrCreateStorefrontCart(r *http.Request, w http.ResponseWriter, setGuestCookie bool) (*cart.Cart, bool, error) {
	if h.carts == nil {
		return nil, false, fmt.Errorf("storefront cart service is not configured")
	}
	if existing, err := h.currentCart(r); err != nil {
		return nil, false, err
	} else if existing != nil {
		return existing, false, nil
	}
	created, err := h.carts.CreateCart(r.Context(), storefrontCustomerID(r), storefrontCurrency(r))
	if err != nil {
		return nil, false, err
	}
	if setGuestCookie && storefrontCustomerID(r) == "" {
		h.storefrontSetCartCookie(w, r, created.ID)
	}
	return created, true, nil
}

func storefrontCurrency(r *http.Request) string {
	if s := store.FromContext(r.Context()); s != nil && s.Currency != "" {
		return s.Currency
	}
	return "EUR"
}

func storefrontCustomerID(r *http.Request) string {
	return platformAuth.StorefrontActorID(platformAuth.IdentityFrom(r.Context()))
}

func (h *StorefrontHandler) storefrontSetCartCookie(w http.ResponseWriter, r *http.Request, cartID string) {
	storefrontsession.SetCartCookieSecure(w, cartID, httpshared.IsRequestSecure(r, h.trustedProxies))
}

func (h *StorefrontHandler) storefrontClearCartCookie(w http.ResponseWriter, r *http.Request) {
	storefrontsession.ClearCartCookieSecure(w, httpshared.IsRequestSecure(r, h.trustedProxies))
}

const storefrontClaimDroppedCookie = "shopanda_claim_dropped"

func storefrontHasClaimNotice(r *http.Request) bool {
	cookie, err := r.Cookie(storefrontClaimDroppedCookie)
	return err == nil && strings.TrimSpace(cookie.Value) != ""
}

func (h *StorefrontHandler) setClaimDroppedCookie(w http.ResponseWriter, r *http.Request, names []string) {
	if len(names) == 0 {
		return
	}
	kept := append([]string(nil), names...)
	var payload string
	for len(kept) > 0 {
		encoded, err := json.Marshal(kept)
		if err != nil {
			return
		}
		escaped := url.QueryEscape(string(encoded))
		if len(escaped) <= 800 {
			payload = escaped
			break
		}
		kept = kept[:len(kept)-1]
	}
	if payload == "" {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     storefrontClaimDroppedCookie,
		Value:    payload,
		Path:     "/",
		MaxAge:   600,
		HttpOnly: true,
		Secure:   httpshared.IsRequestSecure(r, h.trustedProxies),
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *StorefrontHandler) takeClaimNotice(w http.ResponseWriter, r *http.Request) string {
	cookie, err := r.Cookie(storefrontClaimDroppedCookie)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     storefrontClaimDroppedCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   httpshared.IsRequestSecure(r, h.trustedProxies),
		SameSite: http.SameSiteLaxMode,
	})
	raw := cookie.Value
	if unescaped, err := url.QueryUnescape(cookie.Value); err == nil {
		raw = unescaped
	}
	var names []string
	if err := json.Unmarshal([]byte(raw), &names); err != nil {
		names = []string{strings.TrimSpace(raw)}
	}
	kept := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name != "" {
			kept = append(kept, name)
		}
	}
	if len(kept) == 0 {
		return ""
	}
	return "Some items from your guest cart were not kept: " + strings.Join(kept, ", ") + "."
}

const configurableFormPrefix = "config_"

func configurableSelectionsForAdd(r *http.Request) ([]catalog.ConfigurableSelection, error) {
	if raw := strings.TrimSpace(r.FormValue("combination")); raw != "" {
		return selectionsFromCombinationField(raw)
	}
	return configurableSelectionsFromForm(r), nil
}

func selectionsFromCombinationField(raw string) ([]catalog.ConfigurableSelection, error) {
	parts := strings.Split(raw, "|")
	out := make([]catalog.ConfigurableSelection, 0, len(parts))
	for _, part := range parts {
		code, value, ok := strings.Cut(part, "=")
		if !ok || strings.TrimSpace(code) == "" || strings.TrimSpace(value) == "" {
			return nil, apperror.Validation("choose each option")
		}
		out = append(out, catalog.ConfigurableSelection{OptionCode: code, ValueCode: value})
	}
	return out, nil
}

func configurableSelectionsFromForm(r *http.Request) []catalog.ConfigurableSelection {
	if r == nil {
		return nil
	}
	out := make([]catalog.ConfigurableSelection, 0)
	for key, values := range r.Form {
		if !strings.HasPrefix(key, configurableFormPrefix) {
			continue
		}
		raw := ""
		if len(values) > 0 {
			raw = values[len(values)-1]
		}
		out = append(out, catalog.ConfigurableSelection{
			OptionCode: strings.TrimPrefix(key, configurableFormPrefix),
			ValueCode:  raw,
		})
	}
	return out
}

func (h *StorefrontHandler) variantIDForAdd(r *http.Request) (string, int, string) {
	if variantID, status, errText, handled := h.variantIDFromConfigurableSelection(r); handled {
		return variantID, status, errText
	}
	variantID := strings.TrimSpace(r.FormValue("variant_id"))
	if variantID == "" {
		return "", http.StatusBadRequest, "variant_id is required"
	}
	if err := h.rejectUnselectedConfigurable(r, variantID); err != nil {
		status := http.StatusInternalServerError
		if apperror.Is(err, apperror.CodeValidation) {
			status = http.StatusUnprocessableEntity
		}
		return "", status, h.storefrontCartCustomerMessage(r.Context(), err, status)
	}
	return variantID, 0, ""
}

// variantIDFromConfigurableSelection resolves option codes only when the
// posted product_id is a configurable product that has options. Any config_*
// fields on another post are ignored and the caller uses variant_id.
func (h *StorefrontHandler) variantIDFromConfigurableSelection(r *http.Request) (string, int, string, bool) {
	productID := strings.TrimSpace(r.FormValue("product_id"))
	if productID == "" || h.configurableOptions == nil || h.repo == nil {
		return "", 0, "", false
	}
	product, err := h.repo.FindByID(r.Context(), productID)
	if err != nil {
		h.log.Error("storefront.cart.configurable_product_failed", err, map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": productID,
		})
		return "", http.StatusInternalServerError, h.storefrontCartCustomerMessage(r.Context(), err, http.StatusInternalServerError), true
	}
	if product == nil || product.Type != catalog.TypeConfigurable {
		return "", 0, "", false
	}
	options, err := h.configurableOptions.ListByProductID(r.Context(), product.ID)
	if err != nil {
		h.log.Error("storefront.cart.configurable_options_failed", err, map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": product.ID,
		})
		return "", http.StatusInternalServerError, h.storefrontCartCustomerMessage(r.Context(), err, http.StatusInternalServerError), true
	}
	if len(options) == 0 {
		return "", 0, "", false
	}
	if h.configurableBindings == nil {
		return "", http.StatusInternalServerError, h.storefrontCartCustomerMessage(r.Context(), apperror.Internal("configurable bindings are not configured"), http.StatusInternalServerError), true
	}
	selections, selErr := configurableSelectionsForAdd(r)
	if selErr != nil {
		return "", http.StatusUnprocessableEntity, "choose each option", true
	}
	variantID, err := h.configurableBindings.Resolve(r.Context(), product.ID, selections)
	if err != nil {
		status := http.StatusInternalServerError
		if apperror.Is(err, apperror.CodeValidation) {
			status = http.StatusUnprocessableEntity
		}
		if apperror.Is(err, apperror.CodeNotFound) {
			status = http.StatusNotFound
		}
		return "", status, h.storefrontCartCustomerMessage(r.Context(), err, status), true
	}
	posted := strings.TrimSpace(r.FormValue("variant_id"))
	if posted != "" && posted != variantID {
		return "", http.StatusUnprocessableEntity, "variant does not match the selected options", true
	}
	hasPrice, priceErr := h.configurableVariantHasSellPrice(r, variantID)
	if priceErr != nil {
		h.log.Error("storefront.cart.configurable_price_failed", priceErr, map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": product.ID,
			"variant_id": variantID,
		})
		return "", http.StatusInternalServerError, h.storefrontCartCustomerMessage(r.Context(), priceErr, http.StatusInternalServerError), true
	}
	if !hasPrice {
		return "", http.StatusUnprocessableEntity, "that combination is not available", true
	}
	return variantID, 0, "", true
}

func (h *StorefrontHandler) rejectUnselectedConfigurable(r *http.Request, variantID string) error {
	if h.variants == nil || h.repo == nil {
		if h.configurableOptions != nil {
			return h.unwiredConfigurable(r, missingConfigurableDependency(h.variants == nil, h.repo == nil))
		}
		return nil
	}
	variant, err := h.variants.FindByID(r.Context(), variantID)
	if err != nil {
		h.log.Error("storefront.cart.configurable_variant_failed", err, map[string]interface{}{
			"path":       r.URL.Path,
			"variant_id": variantID,
		})
		return err
	}
	if variant == nil {
		return nil
	}
	product, err := h.repo.FindByID(r.Context(), variant.ProductID)
	if err != nil {
		h.log.Error("storefront.cart.configurable_product_failed", err, map[string]interface{}{
			"path":       r.URL.Path,
			"product_id": variant.ProductID,
		})
		return err
	}
	if product == nil {
		return apperror.Internal("product not found for variant")
	}
	if product.Type != catalog.TypeConfigurable {
		return nil
	}
	if h.configurableOptions == nil {
		return h.unwiredConfigurable(r, "configurable options are not configured")
	}
	options, err := h.configurableOptions.ListByProductID(r.Context(), product.ID)
	if err != nil {
		return err
	}
	if len(options) > 0 {
		return apperror.Validation("choose each option")
	}
	return nil
}

func missingConfigurableDependency(noVariants, noProducts bool) string {
	switch {
	case noVariants && noProducts:
		return "configurable variants and products are not configured"
	case noVariants:
		return "configurable variants are not configured"
	default:
		return "configurable products are not configured"
	}
}

func (h *StorefrontHandler) unwiredConfigurable(r *http.Request, message string) error {
	err := apperror.Internal(message)
	path := ""
	if r != nil && r.URL != nil {
		path = r.URL.Path
	}
	h.log.Error("storefront.cart.configurable_unwired", err, map[string]interface{}{
		"path": path,
	})
	return err
}

func (h *StorefrontHandler) addLineToStorefrontCart(r *http.Request, currentCart *cart.Cart, customerID, variantID string, quantity int, exts []domainext.ValueInput) (*cart.Cart, error) {
	return h.carts.AddItem(r.Context(), currentCart.ID, customerID, variantID, quantity, cartApp.AddItemOptions{
		Extensions: exts,
		UpdatedBy:  cartExtensionActor(customerID),
	})
}

func storefrontIsHTMX(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("HX-Request")), "true")
}

func storefrontSafeRedirectPath(raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	fallback = strings.TrimSpace(fallback)
	if storefrontIsSafeLocalRedirect(raw) {
		return raw
	}
	if storefrontIsSafeLocalRedirect(fallback) {
		return fallback
	}
	return "/cart"
}

// storefrontCartCustomerMessage is the shopper-facing cart mutation text.
// HTTP 500 and above use the same generic line as checkout. Lower statuses
// keep customerErrorText (validation, not found).
func (h *StorefrontHandler) storefrontCartCustomerMessage(ctx context.Context, err error, status int) string {
	if status >= http.StatusInternalServerError {
		return h.T(ctx, "Sorry, something went wrong. Please try again later.")
	}
	return h.customerErrorText(ctx, err)
}

func (h *StorefrontHandler) logStorefrontCartError(event string, err error, r *http.Request, ctx map[string]interface{}) {
	if ctx == nil {
		ctx = map[string]interface{}{}
	}
	ctx["method"] = r.Method
	ctx["path"] = r.URL.Path
	if requestID := requestctx.RequestID(r.Context()); requestID != "" {
		ctx["request_id"] = requestID
	}
	h.log.Error(event, err, ctx)
}

func storefrontIsSafeLocalRedirect(raw string) bool {
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return u.Scheme == "" && u.Host == ""
}
