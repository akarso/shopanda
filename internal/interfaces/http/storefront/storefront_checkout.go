package storefront

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type StorefrontCheckoutProgressStep struct {
	Label    string
	URL      string
	Current  bool
	Complete bool
}

type StorefrontCheckoutOption struct {
	Value    string
	Label    string
	Selected bool
}

type StorefrontCheckoutAddress struct {
	FirstName string
	LastName  string
	Street    string
	City      string
	Postcode  string
	Country   string
}

type StorefrontCheckoutRate struct {
	Method   string
	Label    string
	CostText string
	cost     shared.Money
	Selected bool
}

type StorefrontCheckoutPayment struct {
	Method       string
	Label        string
	IsManual     bool
	IsStripe     bool
	Instructions []string
	Selected     bool
}

type StorefrontCheckoutConfirmation struct {
	OrderID      string
	Status       string
	TotalText    string
	Notice       string
	ViewOrderURL string // empty for guest orders, which have no account order page
	ContinueURL  string
	GuestEmail   string // set for guest orders; confirmation is sent here
	// Items carry VariantID + public order_item extensions (same shape as
	// account order detail / confirmation email lines). Empty when the order
	// cannot be loaded.
	Items               []StorefrontAccountOrderItem
	PaymentInstructions []string
}

type StorefrontCheckoutPageData struct {
	Layout               StorefrontLayoutData
	Theme                theme.Theme
	Progress             []StorefrontCheckoutProgressStep
	Items                []StorefrontCartItem
	Summary              StorefrontCartSummary
	Address              StorefrontCheckoutAddress
	ContactEmail         string
	Countries            []StorefrontCheckoutOption
	Rates                []StorefrontCheckoutRate
	SelectedRate         *StorefrontCheckoutRate
	Payment              StorefrontCheckoutPayment
	PaymentMethods       []StorefrontCheckoutPayment
	NoPaymentRequired    bool
	Confirmation         *StorefrontCheckoutConfirmation
	CSRFToken            string
	ErrorMessage         string
	StripePending        bool
	StripeMisconfigured  bool
	StripeDisabled       bool
	StripeClientSecret   string
	StripePublishableKey string
	StripeReturnURL      string
	AllowStripeCSP       bool
	NeedsShipping        bool
	PrimaryAction        string
	SecondaryURL         string
	SecondaryLabel       string
}

type storefrontCheckoutResumeState struct {
	Step           string
	Address        StorefrontCheckoutAddress
	ShippingMethod string
	PaymentMethod  string
}

const storefrontCheckoutResumeQueryParam = "checkout_resume"

func (h *StorefrontHandler) CheckoutAddress() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = withCheckoutPreview(r)
		if !h.hasTemplate(r.Context(), "checkout_address") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		currentCart, err := h.requireCheckoutCart(r)
		if err != nil {
			http.Redirect(w, r, "/cart", http.StatusSeeOther)
			return
		}
		page, err := h.buildCheckoutPageData(w, r, currentCart, "address")
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		customerID := storefrontCustomerID(r)
		if customerID != "" && h.checkoutVerifiedEmailGateEnabled() {
			if !h.requireStorefrontVerifiedEmail(w, r, customerID, h.checkoutVerificationRedirectTarget(r, customerID)) {
				return
			}
		}
		if customerID != "" {
			if h.renderCheckoutResume(w, r, currentCart, customerID, page) {
				return
			}
			h.prefillCheckoutFromDefaultAddress(r, customerID, &page)
		}
		if page.NeedsShipping {
			page.PrimaryAction = "/checkout/shipping"
		} else {
			page.PrimaryAction = "/checkout/payment"
		}
		page.SecondaryURL = "/cart"
		page.SecondaryLabel = h.T(r.Context(), "Back to cart")
		h.renderCheckout(w, r, "checkout_address", page)
	}
}

func (h *StorefrontHandler) CheckoutShipping() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = withCheckoutPreview(r)
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/checkout/address", http.StatusSeeOther)
			return
		}
		if !h.hasTemplate(r.Context(), "checkout_shipping") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		currentCart, page, ok := h.checkoutAddressPageFromPost(w, r)
		if !ok {
			return
		}
		if !page.NeedsShipping {
			page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "payment", false)
			if !h.loadCheckoutPaymentMethods(w, r, currentCart, &page) {
				return
			}
			if len(page.PaymentMethods) == 1 {
				page.Payment = page.PaymentMethods[0]
			}
			page.PrimaryAction = "/checkout/confirm"
			page.SecondaryURL = "/checkout/address"
			page.SecondaryLabel = h.T(r.Context(), "Start over")
			h.renderCheckout(w, r, "checkout_payment", page)
			return
		}
		rates, err := h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
		if err != nil {
			h.renderCheckoutRatesError(w, r, page, err)
			return
		}
		page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "shipping", true)
		page.Rates = rates
		page.SelectedRate = storefrontFindCheckoutRate(rates, strings.TrimSpace(r.FormValue("shipping_method")))
		page.PrimaryAction = "/checkout/payment"
		page.SecondaryURL = "/checkout/address"
		page.SecondaryLabel = h.T(r.Context(), "Edit address")
		h.renderCheckout(w, r, "checkout_shipping", page)
	}
}

func (h *StorefrontHandler) CheckoutPayment() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = withCheckoutPreview(r)
		if r.Method == http.MethodGet {
			http.Redirect(w, r, "/checkout/address", http.StatusSeeOther)
			return
		}
		if !h.hasTemplate(r.Context(), "checkout_payment") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		currentCart, page, ok := h.checkoutAddressPageFromPost(w, r)
		if !ok {
			return
		}
		needsShipping := page.NeedsShipping
		var rates []StorefrontCheckoutRate
		var selected *StorefrontCheckoutRate
		if needsShipping {
			var err error
			rates, err = h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
			if err != nil {
				h.renderCheckoutRatesError(w, r, page, err)
				return
			}
			selected = storefrontFindCheckoutRate(rates, strings.TrimSpace(r.FormValue("shipping_method")))
			if selected == nil {
				page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "shipping", true)
				page.Rates = rates
				page.ErrorMessage = h.T(r.Context(), "Select a shipping method to continue.")
				page.PrimaryAction = "/checkout/payment"
				page.SecondaryURL = "/checkout/address"
				page.SecondaryLabel = h.T(r.Context(), "Edit address")
				h.renderCheckoutStatus(w, r, "checkout_shipping", page, http.StatusUnprocessableEntity)
				return
			}
		}
		page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "payment", needsShipping)
		page.Rates = rates
		page.SelectedRate = selected
		if !h.loadCheckoutPaymentMethods(w, r, currentCart, &page) {
			return
		}
		if len(page.PaymentMethods) == 1 {
			page.Payment = page.PaymentMethods[0]
		}
		page.PrimaryAction = "/checkout/confirm"
		page.SecondaryURL = "/checkout/address"
		page.SecondaryLabel = h.T(r.Context(), "Start over")
		h.renderCheckout(w, r, "checkout_payment", page)
	}
}

func (h *StorefrontHandler) CheckoutConfirm() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = withCheckoutPreview(r)
		if r.Method == http.MethodGet {
			h.serveCheckoutConfirmGet(w, r)
			return
		}
		if !h.hasTemplate(r.Context(), "checkout_confirm") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		currentCart, page, ok := h.checkoutAddressPageFromPost(w, r)
		if !ok {
			return
		}
		needsShipping := page.NeedsShipping
		shippingMethod := ""
		if needsShipping {
			shippingMethod = strings.TrimSpace(r.FormValue("shipping_method"))
			if shippingMethod == "" {
				rates, err := h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
				if err != nil && storefrontCheckoutErrorStatus(err) >= 500 {
					h.renderCheckoutRatesError(w, r, page, err)
					return
				}
				if len(rates) != 1 {
					message := h.T(r.Context(), "Select a shipping method to continue.")
					if err != nil {
						message = h.storefrontCheckoutErrorMessage(r.Context(), err)
					}
					h.renderShippingChoices(w, r, page, rates, message, http.StatusUnprocessableEntity)
					return
				}
				shippingMethod = rates[0].Method
			}
		}
		page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "payment", needsShipping)
		if !h.loadCheckoutPaymentMethods(w, r, currentCart, &page) {
			return
		}
		paymentMethod := strings.TrimSpace(r.FormValue("payment_method"))
		selectedPayment := storefrontFindCheckoutPayment(page.PaymentMethods, paymentMethod)
		if selectedPayment == nil {
			if paymentMethod == "" && len(page.PaymentMethods) == 1 {
				selectedPayment = &page.PaymentMethods[0]
				paymentMethod = selectedPayment.Method
			}
		}
		if selectedPayment == nil && !page.NoPaymentRequired {
			h.renderConfirmPaymentError(w, r, page, currentCart, shippingMethod, apperror.Validation("Select a valid payment method to continue."))
			return
		}
		if selectedPayment != nil {
			page.Payment = *selectedPayment
		}
		if h.checkout == nil {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		customerID := storefrontCustomerID(r)
		cctx, err := h.checkout.StartCheckout(r.Context(), currentCart.ID, customerID, checkoutApp.Input{
			Address: checkoutApp.Address{
				FirstName: page.Address.FirstName,
				LastName:  page.Address.LastName,
				Street:    page.Address.Street,
				City:      page.Address.City,
				Postcode:  page.Address.Postcode,
				Country:   page.Address.Country,
			},
			ContactEmail:   page.ContactEmail,
			ShippingMethod: shippingMethod,
			PaymentMethod:  paymentMethod,
		})
		if err != nil {
			r = withCheckoutPreview(r)
			if checkoutmethod.IsShippingSelectionError(err) {
				if cctx != nil && cctx.Cart != nil {
					currentCart = cctx.Cart
				}
				h.renderShippingSelectionError(w, r, page, currentCart, err)
				return
			}
			if cctx != nil && cctx.Cart != nil {
				currentCart = cctx.Cart
			}
			h.renderConfirmPaymentError(w, r, page, currentCart, shippingMethod, err)
			return
		}
		paymentMethod = cctx.Input.PaymentMethod
		skipped, _ := cctx.Meta["payment_skipped"].(bool)
		if skipped {
			paymentMethod = ""
		}
		scope := checkoutmethod.QueryFromContext(r.Context(), "", currentCart.Currency, nil)
		flash := storefrontConfirmFlash{
			PaymentMethod:  payment.PaymentMethod(paymentMethod),
			PaymentSkipped: skipped,
			StoreID:        scope.StoreID,
			StoreCurrency:  scope.StoreCurrency,
			OrderID:        cctx.Order.ID,
			Status:         string(cctx.Order.Status()),
			TotalText:      storefrontCheckoutDisplayTotal(storefrontLocale(r.Context()), cctx),
			Notice:         storefrontCheckoutConfirmationNotice(h.text(r.Context()), payment.PaymentMethod(paymentMethod)),
			ContinueURL:    "/products",
			NeedsShipping:  needsShipping,
			StripePending:  !skipped && paymentMethod == string(payment.MethodStripe),
		}
		if customerID == "" {
			flash.GuestEmail = cctx.Order.ContactEmail
		} else {
			flash.ViewOrderURL = "/account/orders/" + cctx.Order.ID
		}
		if flash.StripePending {
			if cs, ok := cctx.GetMeta("client_secret"); ok {
				if s, ok := cs.(string); ok {
					flash.StripeClientSecret = strings.TrimSpace(s)
				}
			}
		}
		if err := h.setConfirmFlash(w, r, flash); err != nil {
			h.log.Error("storefront.checkout.confirm_flash_failed", err, map[string]interface{}{
				"order_id": flash.OrderID,
			})
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/checkout/confirm", http.StatusSeeOther)
	}
}

// CheckoutPaymentReturn handles Stripe redirect returns after SCA / 3DS.
// It never places an order and does not trust redirect_status for paid/unpaid
// claims — webhook ownership stays with Stripe; copy stays neutral.
func (h *StorefrontHandler) CheckoutPaymentReturn() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if !h.hasTemplate(r.Context(), "checkout_confirm") {
			http.Error(w, "Not Found", http.StatusNotFound)
			return
		}
		orderID := strings.TrimSpace(r.URL.Query().Get("order_id"))
		page := h.emptyCheckoutConfirmPage(w, r)
		page.Confirmation = &StorefrontCheckoutConfirmation{
			OrderID:     orderID,
			ContinueURL: "/products",
			Notice:      h.T(r.Context(), "Checking payment status. You will receive a confirmation email when the payment is recorded."),
		}
		// Prefer HMAC confirm flash for this order (guest SCA just finished).
		// Otherwise only the owning logged-in customer may see lines / View Order.
		flash, flashOK := h.readConfirmFlash(r)
		customerID := storefrontCustomerID(r)
		if flashOK && orderID != "" && strings.TrimSpace(flash.OrderID) == orderID {
			h.attachCheckoutConfirmItems(r.Context(), page.Confirmation)
			safeView := "/account/orders/" + orderID
			if strings.TrimSpace(flash.ViewOrderURL) == safeView {
				page.Confirmation.ViewOrderURL = safeView
			} else {
				h.setConfirmViewOrderURLIfOwner(r.Context(), page.Confirmation, customerID)
			}
		} else if customerID != "" && orderID != "" {
			h.attachCheckoutConfirmItemsForCustomer(r.Context(), page.Confirmation, customerID)
			// Link when ownership matches, even if line rendering failed.
			h.setConfirmViewOrderURLIfOwner(r.Context(), page.Confirmation, customerID)
		}
		// Drop leftover confirm flash (PI secret / PII) after the redirect return.
		h.clearConfirmFlash(w, r)
		h.renderCheckoutSensitive(w, r, "checkout_confirm", page, http.StatusOK)
	}
}

const storefrontConfirmFlashCookie = "shopanda_checkout_placed"

type storefrontConfirmFlash struct {
	OrderID            string                `json:"order_id"`
	Status             string                `json:"status"`
	TotalText          string                `json:"total_text"`
	Notice             string                `json:"notice"`
	GuestEmail         string                `json:"guest_email,omitempty"`
	ViewOrderURL       string                `json:"view_order_url,omitempty"`
	ContinueURL        string                `json:"continue_url"`
	NeedsShipping      bool                  `json:"needs_shipping"`
	StripePending      bool                  `json:"stripe_pending"`
	StripeClientSecret string                `json:"stripe_client_secret,omitempty"`
	PaymentMethod      payment.PaymentMethod `json:"payment_method,omitempty"`
	PaymentSkipped     bool                  `json:"payment_skipped,omitempty"`
	StoreID            string                `json:"store_id,omitempty"`
	StoreCurrency      string                `json:"store_currency,omitempty"`
	ExpiresAt          int64                 `json:"exp"`
}

func (h *StorefrontHandler) setConfirmFlash(w http.ResponseWriter, r *http.Request, flash storefrontConfirmFlash) error {
	if len(h.checkoutFlashSecret) == 0 {
		return fmt.Errorf("checkout flash secret is not configured")
	}
	// Always refresh exp with MaxAge so remint does not leave a long-lived
	// cookie that fails closed on an older payload exp.
	flash.ExpiresAt = time.Now().UTC().Add(15 * time.Minute).Unix()
	raw, err := json.Marshal(flash)
	if err != nil {
		return err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, h.checkoutFlashSecret)
	_, _ = mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	http.SetCookie(w, &http.Cookie{
		Name:     storefrontConfirmFlashCookie,
		Value:    payload + "." + sig,
		Path:     "/checkout",
		MaxAge:   int((15 * time.Minute).Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   httpshared.IsRequestSecure(r, h.trustedProxies),
	})
	return nil
}

func (h *StorefrontHandler) readConfirmFlash(r *http.Request) (storefrontConfirmFlash, bool) {
	if len(h.checkoutFlashSecret) == 0 {
		return storefrontConfirmFlash{}, false
	}
	c, err := r.Cookie(storefrontConfirmFlashCookie)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return storefrontConfirmFlash{}, false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	if len(parts) != 2 {
		return storefrontConfirmFlash{}, false
	}
	mac := hmac.New(sha256.New, h.checkoutFlashSecret)
	_, _ = mac.Write([]byte(parts[0]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(parts[1]), []byte(expected)) {
		return storefrontConfirmFlash{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return storefrontConfirmFlash{}, false
	}
	var flash storefrontConfirmFlash
	if err := json.Unmarshal(raw, &flash); err != nil {
		return storefrontConfirmFlash{}, false
	}
	if strings.TrimSpace(flash.OrderID) == "" {
		return storefrontConfirmFlash{}, false
	}
	if flash.ExpiresAt > 0 && time.Now().UTC().Unix() > flash.ExpiresAt {
		return storefrontConfirmFlash{}, false
	}
	return flash, true
}

func (h *StorefrontHandler) clearConfirmFlash(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     storefrontConfirmFlashCookie,
		Value:    "",
		Path:     "/checkout",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   httpshared.IsRequestSecure(r, h.trustedProxies),
	})
}

func (h *StorefrontHandler) emptyCheckoutConfirmPage(w http.ResponseWriter, r *http.Request) StorefrontCheckoutPageData {
	return StorefrontCheckoutPageData{
		Layout:         h.layoutDataBestEffort(w, r),
		Theme:          h.themeMeta(r.Context()),
		Progress:       storefrontCheckoutProgress(h.text(r.Context()), "confirm", false),
		CSRFToken:      httpshared.CSRFToken(r),
		SecondaryURL:   "/products",
		SecondaryLabel: h.T(r.Context(), "Continue Shopping"),
	}
}

func (h *StorefrontHandler) serveCheckoutConfirmGet(w http.ResponseWriter, r *http.Request) {
	if !h.hasTemplate(r.Context(), "checkout_confirm") {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	flash, ok := h.readConfirmFlash(r)
	if !ok {
		http.Redirect(w, r, "/checkout/address", http.StatusSeeOther)
		return
	}
	page := h.emptyCheckoutConfirmPage(w, r)
	page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "confirm", flash.NeedsShipping)
	page.Confirmation = &StorefrontCheckoutConfirmation{
		OrderID:      flash.OrderID,
		Status:       flash.Status,
		TotalText:    flash.TotalText,
		Notice:       flash.Notice,
		ViewOrderURL: flash.ViewOrderURL,
		ContinueURL:  flash.ContinueURL,
		GuestEmail:   flash.GuestEmail,
	}
	h.attachCheckoutConfirmItems(r.Context(), page.Confirmation)
	if !flash.PaymentSkipped && flash.PaymentMethod == payment.MethodManual && h.paymentAvailability != nil {
		settings, _, err := h.paymentAvailability.PaymentSettings(r.Context(), checkoutmethod.Query{StoreID: flash.StoreID, StoreCurrency: flash.StoreCurrency}, payment.MethodManual)
		if err != nil {
			logger.WithContext(h.log, r.Context()).Error("storefront.checkout.manual_instructions_failed", err, map[string]interface{}{"order_id": flash.OrderID})
		} else {
			page.Confirmation.PaymentInstructions = checkoutmethod.ManualInstructions(settings.Fields)
		}
	}
	page.StripePending = flash.StripePending
	if flash.StripePending {
		if h.applyStripeConfirmFields(r.Context(), &page, flash) {
			// Remint so refresh can retry card entry; keep HMAC + Secure + fresh exp.
			if err := h.setConfirmFlash(w, r, flash); err != nil {
				h.log.Error("storefront.checkout.confirm_flash_remint_failed", err, map[string]interface{}{
					"order_id": flash.OrderID,
				})
				h.clearConfirmFlash(w, r)
			}
		} else {
			// Misconfig: do not keep client_secret in the jar.
			h.clearConfirmFlash(w, r)
		}
	} else {
		h.clearConfirmFlash(w, r)
	}
	h.renderCheckoutSensitive(w, r, "checkout_confirm", page, http.StatusOK)
}

// attachCheckoutConfirmItems loads public line rows for the HMAC-gated
// /checkout/confirm page. Lookup failures leave Items empty so confirmation
// still renders.
func (h *StorefrontHandler) attachCheckoutConfirmItems(ctx context.Context, conf *StorefrontCheckoutConfirmation) {
	h.attachCheckoutConfirmItemsChecked(ctx, conf, "")
}

// attachCheckoutConfirmItemsForCustomer loads lines only when the order's
// CustomerID matches. Used by unsigned Stripe return_url — never for guests
// or strangers who only know the order id.
func (h *StorefrontHandler) attachCheckoutConfirmItemsForCustomer(ctx context.Context, conf *StorefrontCheckoutConfirmation, customerID string) {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return
	}
	h.attachCheckoutConfirmItemsChecked(ctx, conf, customerID)
}

func (h *StorefrontHandler) attachCheckoutConfirmItemsChecked(ctx context.Context, conf *StorefrontCheckoutConfirmation, requireCustomerID string) {
	if h == nil || conf == nil || h.orders == nil {
		return
	}
	orderID := strings.TrimSpace(conf.OrderID)
	if orderID == "" {
		return
	}
	o, err := h.orders.FindByID(ctx, orderID)
	if err != nil || o == nil {
		if err != nil && h.log != nil {
			h.log.Error("storefront.checkout.confirm_order_lookup_failed", err, map[string]interface{}{
				"order_id": orderID,
			})
		}
		return
	}
	if requireCustomerID != "" && strings.TrimSpace(o.CustomerID) != requireCustomerID {
		return
	}
	items, err := h.storefrontOrderLineItems(ctx, o)
	if err != nil {
		// storefrontOrderLineItems fail-softs extension errors; this path is
		// for unexpected core line failures — keep confirmation without items.
		if h.log != nil {
			h.log.Error("storefront.checkout.confirm_line_items_failed", err, map[string]interface{}{
				"order_id": orderID,
			})
		}
		return
	}
	h.fillConfirmProductNames(ctx, orderID, items)
	conf.Items = items
}

// fillConfirmProductNames sets the live catalog title on confirmation lines.
// Account and returns keep the snapshot name. A missing row leaves ProductName
// empty so the template falls back to that snapshot. The title can disagree
// with the invoice after a catalog rename; the order line itself is unchanged.
func (h *StorefrontHandler) fillConfirmProductNames(ctx context.Context, orderID string, items []StorefrontAccountOrderItem) {
	if h == nil || h.variants == nil || h.repo == nil || len(items) == 0 {
		return
	}
	ids := make([]string, len(items))
	for i := range items {
		ids[i] = items[i].VariantID
	}
	variants, err := catalog.LookupVariants(ctx, h.variants, ids)
	if err != nil {
		if h.log != nil {
			h.log.Error("storefront.checkout.confirm_product_titles_failed", err, map[string]interface{}{
				"order_id": orderID,
			})
		}
		return
	}
	productIDs := make([]string, 0, len(variants))
	for _, variant := range variants {
		if variant != nil && variant.ProductID != "" {
			productIDs = append(productIDs, variant.ProductID)
		}
	}
	products, err := catalog.LookupProducts(ctx, h.repo, productIDs)
	if err != nil {
		if h.log != nil {
			h.log.Error("storefront.checkout.confirm_product_titles_failed", err, map[string]interface{}{
				"order_id": orderID,
			})
		}
		return
	}
	for i := range items {
		variant := variants[items[i].VariantID]
		if variant == nil {
			continue
		}
		product := products[variant.ProductID]
		if product == nil || product.Name == "" {
			continue
		}
		items[i].ProductName = product.Name
	}
}

// setConfirmViewOrderURLIfOwner sets ViewOrderURL only when the order belongs
// to customerID (flash path without a pre-filled ViewOrderURL).
func (h *StorefrontHandler) setConfirmViewOrderURLIfOwner(ctx context.Context, conf *StorefrontCheckoutConfirmation, customerID string) {
	if h == nil || conf == nil || h.orders == nil {
		return
	}
	customerID = strings.TrimSpace(customerID)
	orderID := strings.TrimSpace(conf.OrderID)
	if customerID == "" || orderID == "" {
		return
	}
	o, err := h.orders.FindByID(ctx, orderID)
	if err != nil || o == nil {
		return
	}
	if strings.TrimSpace(o.CustomerID) != customerID {
		return
	}
	conf.ViewOrderURL = "/account/orders/" + orderID
}

// applyStripeConfirmFields returns true when Stripe.js can be mounted.
func (h *StorefrontHandler) applyStripeConfirmFields(ctx context.Context, page *StorefrontCheckoutPageData, flash storefrontConfirmFlash) bool {
	orderID := flash.OrderID
	pk := h.stripePublishableKey
	schema, registered := h.payments.Schema(payment.MethodStripe)
	disabled := registered && !schema.DefaultEnabled
	if h.paymentAvailability != nil {
		settings, found, err := h.paymentAvailability.PaymentSettings(ctx, checkoutmethod.Query{StoreID: flash.StoreID, StoreCurrency: flash.StoreCurrency}, payment.MethodStripe)
		if err != nil {
			logger.WithContext(h.log, ctx).Error("storefront.checkout.stripe_settings_failed", err, map[string]interface{}{"order_id": orderID})
			page.StripeMisconfigured = true
			return false
		}
		disabled = !found || !settings.Enabled
		pk, _ = settings.Fields["publishable_key"].(string)
	}
	if disabled {
		page.StripeDisabled = true
		page.StripeMisconfigured = true
		logger.WithContext(h.log, ctx).Warn("storefront.checkout.stripe_checkout_disabled", map[string]interface{}{"order_id": orderID})
		return false
	}
	pk = strings.TrimSpace(pk)
	if provider, ok := h.payments.Get(payment.MethodStripe); ok && pk != "" {
		if !checkoutmethod.PublishableKeyMatchesMode(provider, pk) {
			logger.WithContext(h.log, ctx).Warn("storefront.checkout.stripe_key_mode_mismatch", map[string]interface{}{"order_id": orderID})
			page.StripeMisconfigured = true
			return false
		}
	}
	secret := strings.TrimSpace(flash.StripeClientSecret)
	base := strings.TrimSpace(h.publicBaseURL)
	if pk == "" || secret == "" || base == "" {
		page.StripeMisconfigured = true
		page.StripeClientSecret = ""
		page.StripePublishableKey = ""
		page.AllowStripeCSP = false
		h.log.Warn("storefront.checkout.stripe_confirm_unavailable", map[string]interface{}{
			"order_id":                orderID,
			"missing_publishable":     pk == "",
			"missing_client_secret":   secret == "",
			"missing_public_base_url": base == "",
		})
		return false
	}
	page.StripePublishableKey = pk
	page.StripeClientSecret = secret
	page.AllowStripeCSP = true
	ret := base + "/checkout/payment/return"
	if orderID != "" {
		ret += "?order_id=" + url.QueryEscape(orderID)
	}
	page.StripeReturnURL = ret
	return true
}

func (h *StorefrontHandler) renderCheckoutSensitive(w http.ResponseWriter, r *http.Request, name string, data StorefrontCheckoutPageData, status int) {
	w.Header().Set("Cache-Control", "private, no-store")
	h.renderCheckoutStatus(w, r, name, data, status)
}

func (h *StorefrontHandler) checkoutAddressPageFromPost(w http.ResponseWriter, r *http.Request) (*cart.Cart, StorefrontCheckoutPageData, bool) {
	currentCart, err := h.requireCheckoutCart(r)
	if err != nil {
		http.Redirect(w, r, "/cart", http.StatusSeeOther)
		return nil, StorefrontCheckoutPageData{}, false
	}
	page, err := h.buildCheckoutPageData(w, r, currentCart, "address")
	if err != nil {
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return nil, StorefrontCheckoutPageData{}, false
	}
	customerID := storefrontCustomerID(r)
	if customerID != "" && h.checkoutVerifiedEmailGateEnabled() {
		if !h.requireStorefrontVerifiedEmail(w, r, customerID, h.checkoutVerificationRedirectTarget(r, customerID)) {
			return nil, StorefrontCheckoutPageData{}, false
		}
	}
	page.Address = storefrontCheckoutAddressFromRequest(r)
	page.ContactEmail = storefrontCheckoutContactEmailFromRequest(r)
	page.Countries = h.checkoutCountryOptions(r.Context(), page.Address.Country)
	if err := page.Address.Validate(); err != nil {
		page.ErrorMessage = err.Error()
		page.SecondaryURL = "/cart"
		page.SecondaryLabel = h.T(r.Context(), "Back to cart")
		h.renderCheckoutStatus(w, r, "checkout_address", page, http.StatusUnprocessableEntity)
		return nil, StorefrontCheckoutPageData{}, false
	}
	if message := h.unsoldCountryMessage(r.Context(), page.Address.Country); message != "" {
		page.ErrorMessage = message
		page.SecondaryURL = "/cart"
		page.SecondaryLabel = h.T(r.Context(), "Back to cart")
		h.renderCheckoutStatus(w, r, "checkout_address", page, http.StatusUnprocessableEntity)
		return nil, StorefrontCheckoutPageData{}, false
	}
	if strings.TrimSpace(customerID) == "" {
		if err := storefrontCheckoutContactEmailValidate(page.ContactEmail); err != nil {
			page.ErrorMessage = err.Error()
			page.SecondaryURL = "/cart"
			page.SecondaryLabel = h.T(r.Context(), "Back to cart")
			h.renderCheckoutStatus(w, r, "checkout_address", page, http.StatusUnprocessableEntity)
			return nil, StorefrontCheckoutPageData{}, false
		}
	}
	return currentCart, page, true
}

// prefillCheckoutFromDefaultAddress best-effort populates the checkout address
// form from the authenticated customer's saved default address. It never blocks
// checkout: any lookup failure leaves the form empty for manual entry.
func (h *StorefrontHandler) prefillCheckoutFromDefaultAddress(r *http.Request, customerID string, page *StorefrontCheckoutPageData) {
	if h.addresses == nil {
		return
	}
	addr, err := h.addresses.FindDefault(r.Context(), customerID)
	if err != nil || addr == nil {
		return
	}
	firstName, lastName := storefrontSplitRecipient(addr.Recipient)
	page.Address = StorefrontCheckoutAddress{
		FirstName: firstName,
		LastName:  lastName,
		Street:    addr.Street,
		City:      addr.City,
		Postcode:  addr.Postcode,
		Country:   addr.Country,
	}
	page.Countries = h.checkoutCountryOptions(r.Context(), addr.Country)
	if strings.TrimSpace(page.ContactEmail) == "" && h.auth != nil {
		if profile, err := h.auth.Me(r.Context(), customerID); err == nil && profile != nil {
			page.ContactEmail = profile.Email
		}
	}
}

func storefrontSplitRecipient(recipient string) (string, string) {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return "", ""
	}
	parts := strings.SplitN(recipient, " ", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
}

func (h *StorefrontHandler) checkoutVerifiedEmailGateEnabled() bool {
	return h.auth != nil && h.security != nil && strings.TrimSpace(h.security.storeBaseURL) != ""
}

func storefrontCheckoutResumeStep(step string) string {
	switch strings.TrimSpace(step) {
	case "shipping":
		return "shipping"
	case "payment":
		return "payment"
	default:
		return "address"
	}
}

func storefrontCheckoutResumeStateFromRequest(r *http.Request) (storefrontCheckoutResumeState, bool) {
	if r == nil {
		return storefrontCheckoutResumeState{}, false
	}
	state := storefrontCheckoutResumeState{
		Address:        storefrontCheckoutAddressFromRequest(r),
		ShippingMethod: strings.TrimSpace(r.FormValue("shipping_method")),
		PaymentMethod:  strings.TrimSpace(r.FormValue("payment_method")),
	}
	switch r.URL.Path {
	case "/checkout/shipping":
		state.Step = "shipping"
	case "/checkout/payment", "/checkout/confirm":
		state.Step = "payment"
	default:
		return storefrontCheckoutResumeState{}, false
	}
	return state, true
}

func (h *StorefrontHandler) checkoutVerificationRedirectTarget(r *http.Request, customerID string) string {
	if strings.TrimSpace(customerID) == "" || h.security == nil {
		return "/checkout/address"
	}
	state, ok := storefrontCheckoutResumeStateFromRequest(r)
	if !ok {
		return "/checkout/address"
	}
	token, err := h.security.checkoutResumeToken(customerID, state, time.Now().UTC())
	if err != nil {
		h.log.Error("storefront.checkout.resume_token_failed", err, map[string]interface{}{
			"customer_id": customerID,
			"path":        r.URL.Path,
		})
		return "/checkout/address"
	}
	query := url.Values{}
	query.Set(storefrontCheckoutResumeQueryParam, token)
	return "/checkout/address?" + query.Encode()
}

func (h *StorefrontHandler) renderCheckoutResume(w http.ResponseWriter, r *http.Request, currentCart *cart.Cart, customerID string, page StorefrontCheckoutPageData) bool {
	if h.security == nil || strings.TrimSpace(customerID) == "" {
		return false
	}
	token := strings.TrimSpace(r.URL.Query().Get(storefrontCheckoutResumeQueryParam))
	if token == "" {
		return false
	}
	state, ok := h.security.verifyCheckoutResumeToken(token, customerID)
	if !ok {
		return false
	}
	page.Address = state.Address
	page.Countries = h.checkoutCountryOptions(r.Context(), page.Address.Country)
	if err := page.Address.Validate(); err != nil {
		return false
	}
	if !h.sellToCountryAllowed(r.Context(), page.Address.Country) {
		return false
	}
	needsShipping := page.NeedsShipping
	var rates []StorefrontCheckoutRate
	if needsShipping {
		var err error
		rates, err = h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
		if err != nil {
			if storefrontCheckoutErrorStatus(err) >= 500 {
				h.renderCheckoutRatesError(w, r, page, err)
				return true
			}
			return false
		}
	}
	switch storefrontCheckoutResumeStep(state.Step) {
	case "shipping":
		if !needsShipping {
			page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "payment", false)
			if !h.loadCheckoutPaymentMethods(w, r, currentCart, &page) {
				return true
			}
			if len(page.PaymentMethods) == 1 {
				page.Payment = page.PaymentMethods[0]
			}
			page.PrimaryAction = "/checkout/confirm"
			page.SecondaryURL = "/checkout/address"
			page.SecondaryLabel = h.T(r.Context(), "Start over")
			h.renderCheckout(w, r, "checkout_payment", page)
			return true
		}
		page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "shipping", true)
		page.Rates = rates
		page.SelectedRate = storefrontFindCheckoutRate(rates, state.ShippingMethod)
		page.PrimaryAction = "/checkout/payment"
		page.SecondaryURL = "/checkout/address"
		page.SecondaryLabel = h.T(r.Context(), "Edit address")
		h.renderCheckout(w, r, "checkout_shipping", page)
		return true
	case "payment":
		var selectedRate *StorefrontCheckoutRate
		if needsShipping {
			selectedRate = storefrontFindCheckoutRate(rates, state.ShippingMethod)
			if selectedRate == nil {
				return false
			}
		}
		page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "payment", needsShipping)
		page.Rates = rates
		page.SelectedRate = selectedRate
		if !h.loadCheckoutPaymentMethods(w, r, currentCart, &page) {
			return true
		}
		selectedPayment := storefrontFindCheckoutPayment(page.PaymentMethods, strings.TrimSpace(state.PaymentMethod))
		if selectedPayment == nil {
			if len(page.PaymentMethods) == 1 {
				selectedPayment = &page.PaymentMethods[0]
			}
		}
		if selectedPayment == nil && !page.NoPaymentRequired {
			return false
		}
		if selectedPayment != nil {
			page.Payment = *selectedPayment
		}
		page.PrimaryAction = "/checkout/confirm"
		page.SecondaryURL = "/checkout/address"
		page.SecondaryLabel = h.T(r.Context(), "Start over")
		h.renderCheckout(w, r, "checkout_payment", page)
		return true
	default:
		return false
	}
}

func (h *StorefrontHandler) buildCheckoutPageData(w http.ResponseWriter, r *http.Request, currentCart *cart.Cart, step string) (StorefrontCheckoutPageData, error) {
	layout := h.layoutDataBestEffort(w, r)
	cartPage, err := h.buildCartPageData(r, layout, currentCart)
	if err != nil {
		return StorefrontCheckoutPageData{}, err
	}
	needsShipping := h.cartRequiresPhysicalShipping(r.Context(), currentCart)
	primary := "/checkout/shipping"
	if !needsShipping {
		primary = "/checkout/payment"
	}
	return StorefrontCheckoutPageData{
		Layout:         layout,
		Theme:          h.themeMeta(r.Context()),
		Progress:       storefrontCheckoutProgress(h.text(r.Context()), step, needsShipping),
		Items:          cartPage.Items,
		Summary:        cartPage.Summary,
		Countries:      h.checkoutCountryOptions(r.Context(), ""),
		CSRFToken:      httpshared.CSRFToken(r),
		NeedsShipping:  needsShipping,
		PrimaryAction:  primary,
		SecondaryURL:   "/cart",
		SecondaryLabel: h.T(r.Context(), "Back to cart"),
	}, nil
}

func (h *StorefrontHandler) requireCheckoutCart(r *http.Request) (*cart.Cart, error) {
	currentCart, err := h.currentCart(r)
	if err != nil {
		return nil, err
	}
	if currentCart == nil || len(currentCart.Items) == 0 {
		return nil, fmt.Errorf("checkout cart is empty")
	}
	return currentCart, nil
}

// cartRequiresPhysicalShipping delegates to checkout.CartRequiresPhysicalShipping
// so storefront UX and SelectShippingStep share one fail-closed rule (PR-1050).
func (h *StorefrontHandler) cartRequiresPhysicalShipping(ctx context.Context, currentCart *cart.Cart) bool {
	needs, err := checkoutApp.CartRequiresPhysicalShipping(ctx, currentCart, h.repo, h.variants, nil, nil)
	if err != nil {
		return true
	}
	return needs
}

func (h *StorefrontHandler) renderCheckoutRatesError(w http.ResponseWriter, r *http.Request, page StorefrontCheckoutPageData, err error) {
	status := storefrontCheckoutErrorStatus(err)
	if status >= 500 {
		logger.WithContext(h.log, r.Context()).Error("storefront.checkout.shipping_rates_failed", err, nil)
	}
	page.ErrorMessage = h.storefrontCheckoutErrorMessage(r.Context(), err)
	h.renderCheckoutStatus(w, r, "checkout_address", page, status)
}

func (h *StorefrontHandler) renderConfirmPaymentError(w http.ResponseWriter, r *http.Request, page StorefrontCheckoutPageData, currentCart *cart.Cart, shippingMethod string, checkoutErr error) {
	if page.NeedsShipping {
		rates, err := h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
		if err != nil && storefrontCheckoutErrorStatus(err) >= 500 {
			h.renderCheckoutRatesError(w, r, page, err)
			return
		}
		selected := storefrontFindCheckoutRate(rates, shippingMethod)
		if selected == nil {
			message := h.storefrontCheckoutErrorMessage(r.Context(), checkoutErr)
			detail := h.T(r.Context(), "The selected shipping method is unavailable. Choose another method.")
			if err != nil {
				detail = h.storefrontCheckoutErrorMessage(r.Context(), err)
			}
			if message != detail {
				message += " " + detail
			}
			h.renderShippingChoices(w, r, page, rates, message, storefrontCheckoutErrorStatus(checkoutErr))
			return
		}
		page.Rates = rates
		page.SelectedRate = selected
	}
	page.ErrorMessage = h.storefrontCheckoutErrorMessage(r.Context(), checkoutErr)
	page.PrimaryAction = "/checkout/confirm"
	page.SecondaryURL = "/checkout/address"
	page.SecondaryLabel = h.T(r.Context(), "Start over")
	h.renderCheckoutStatus(w, r, "checkout_payment", page, storefrontCheckoutErrorStatus(checkoutErr))
}

func (h *StorefrontHandler) renderShippingSelectionError(w http.ResponseWriter, r *http.Request, page StorefrontCheckoutPageData, currentCart *cart.Cart, selectionErr error) {
	rates, err := h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
	if err != nil && storefrontCheckoutErrorStatus(err) >= 500 {
		h.renderCheckoutRatesError(w, r, page, err)
		return
	}
	h.renderShippingChoices(w, r, page, rates, h.storefrontCheckoutErrorMessage(r.Context(), selectionErr), http.StatusUnprocessableEntity)
}

func (h *StorefrontHandler) renderShippingChoices(w http.ResponseWriter, r *http.Request, page StorefrontCheckoutPageData, rates []StorefrontCheckoutRate, message string, status int) {
	page.Progress = storefrontCheckoutProgress(h.text(r.Context()), "shipping", true)
	page.Rates = rates
	page.SelectedRate = nil
	page.ErrorMessage = message
	page.PrimaryAction = "/checkout/payment"
	page.SecondaryURL = "/checkout/address"
	page.SecondaryLabel = h.T(r.Context(), "Edit address")
	h.renderCheckoutStatus(w, r, "checkout_shipping", page, status)
}

func (h *StorefrontHandler) checkoutRates(r *http.Request, currentCart *cart.Cart, country string, subtotal shared.Money) ([]StorefrontCheckoutRate, error) {
	money := storefrontLocale(r.Context())
	const unavailable = "No shipping method is available for this cart right now."
	if h.shippingAvailability == nil {
		return nil, apperror.Validation(unavailable)
	}
	ctx := r.Context()
	preview, err := h.previewCheckoutPricing(r, currentCart, country)
	if err != nil {
		return nil, err
	}
	if preview == nil {
		h.shippingPreviewWarn.Do(func() {
			logger.WithContext(h.log, ctx).Warn("storefront.checkout.shipping_pricing_preview_unwired", nil)
		})
	} else {
		subtotal = preview.DiscountedSubtotal
	}
	query := checkoutmethod.QueryFromContext(ctx, country, currentCart.Currency, &subtotal)
	options, err := h.shippingAvailability.Shipping(ctx, query)
	if err != nil {
		return nil, err
	}
	quoteReq := shipping.QuoteRequest{CartID: currentCart.ID, Currency: currentCart.Currency, ItemCount: currentCart.TotalQuantity()}
	weight := catalogapp.CartWeight(ctx, currentCart, h.repo, h.variants, nil, nil)
	quoteReq.WeightGrams, quoteReq.WeightKnown = weight.Grams, !weight.Unknown
	rates := make([]StorefrontCheckoutRate, 0, len(options))
	for _, option := range options {
		rate, err := h.shippingAvailability.Quote(ctx, query, option, quoteReq)
		if err != nil {
			continue
		}
		rates = append(rates, StorefrontCheckoutRate{
			Method:   string(option.Code),
			Label:    rate.Label,
			CostText: formatStorefrontMoney(money, rate.Cost.Amount(), rate.Cost.Currency()),
			cost:     rate.Cost,
		})
	}
	if len(rates) == 0 {
		return nil, apperror.Validation(unavailable)
	}
	if len(rates) == 1 {
		rates[0].Selected = true
	}
	return rates, nil
}

func storefrontCheckoutAddressFromRequest(r *http.Request) StorefrontCheckoutAddress {
	return StorefrontCheckoutAddress{
		FirstName: strings.TrimSpace(r.FormValue("first_name")),
		LastName:  strings.TrimSpace(r.FormValue("last_name")),
		Street:    strings.TrimSpace(r.FormValue("street")),
		City:      strings.TrimSpace(r.FormValue("city")),
		Postcode:  strings.TrimSpace(r.FormValue("postcode")),
		Country:   strings.TrimSpace(r.FormValue("country")),
	}
}

func storefrontCheckoutContactEmailFromRequest(r *http.Request) string {
	return strings.ToLower(strings.TrimSpace(r.FormValue("contact_email")))
}

func storefrontCheckoutContactEmailValidate(email string) error {
	if email == "" {
		return fmt.Errorf("Contact email is required.")
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return fmt.Errorf("Contact email is invalid.")
	}
	return nil
}

func (a StorefrontCheckoutAddress) Validate() error {
	switch {
	case a.FirstName == "":
		return fmt.Errorf("First name is required.")
	case a.LastName == "":
		return fmt.Errorf("Last name is required.")
	case a.Street == "":
		return fmt.Errorf("Street is required.")
	case a.City == "":
		return fmt.Errorf("City is required.")
	case a.Postcode == "":
		return fmt.Errorf("Postcode is required.")
	case a.Country == "":
		return fmt.Errorf("Country is required.")
	default:
		return nil
	}
}

func storefrontCheckoutProgress(tx storefrontText, step string, needsShipping bool) []StorefrontCheckoutProgressStep {
	steps := []StorefrontCheckoutProgressStep{
		{Label: tx.T("Address"), URL: "/checkout/address"},
	}
	stepNames := []string{"address"}
	if needsShipping {
		steps = append(steps, StorefrontCheckoutProgressStep{Label: tx.T("Shipping"), URL: "/checkout/shipping"})
		stepNames = append(stepNames, "shipping")
	}
	steps = append(steps,
		StorefrontCheckoutProgressStep{Label: tx.T("Payment"), URL: "/checkout/payment"},
		StorefrontCheckoutProgressStep{Label: tx.T("Confirm"), URL: "/checkout/confirm"},
	)
	stepNames = append(stepNames, "payment", "confirm")
	// Digital carts skip shipping; treat a stale "shipping" step as payment.
	if !needsShipping && step == "shipping" {
		step = "payment"
	}
	current := 0
	for i, candidate := range stepNames {
		if candidate == step {
			current = i
			break
		}
	}
	for i := range steps {
		steps[i].Current = i == current
		steps[i].Complete = i < current
	}
	return steps
}

func storefrontFindCheckoutRate(rates []StorefrontCheckoutRate, method string) *StorefrontCheckoutRate {
	if len(rates) == 0 {
		return nil
	}
	for i := range rates {
		rates[i].Selected = rates[i].Method == method || (method == "" && i == 0)
		if rates[i].Selected {
			return &rates[i]
		}
	}
	return nil
}

type checkoutPreviewKey struct{}

type checkoutPricingSnapshot struct {
	cart    *cart.Cart
	country string
	pricing *checkoutApp.PricingPreview
	err     error
}

func withCheckoutPreview(r *http.Request) *http.Request {
	ctx := checkoutmethod.WithZoneSnapshot(r.Context())
	return r.WithContext(context.WithValue(ctx, checkoutPreviewKey{}, &checkoutPricingSnapshot{}))
}

func (h *StorefrontHandler) previewCheckoutPricing(r *http.Request, currentCart *cart.Cart, country string) (*checkoutApp.PricingPreview, error) {
	ctx := r.Context()
	snapshot, ok := ctx.Value(checkoutPreviewKey{}).(*checkoutPricingSnapshot)
	if !ok {
		return h.checkout.PreviewCheckoutPricing(ctx, currentCart, country)
	}
	if snapshot.cart != currentCart || snapshot.country != country {
		snapshot.cart, snapshot.country = currentCart, country
		snapshot.pricing, snapshot.err = h.checkout.PreviewCheckoutPricing(ctx, currentCart, country)
	}
	return snapshot.pricing, snapshot.err
}

func (h *StorefrontHandler) paymentRequiredForShipping(r *http.Request, currentCart *cart.Cart, page *StorefrontCheckoutPageData) (bool, error) {
	if !page.NeedsShipping {
		return false, nil
	}
	if page.SelectedRate == nil {
		rates, err := h.checkoutRates(r, currentCart, page.Address.Country, page.Summary.subtotal)
		if err != nil {
			return false, err
		}
		page.Rates = rates
		method := strings.TrimSpace(r.FormValue("shipping_method"))
		page.SelectedRate = storefrontFindCheckoutRate(rates, method)
		if page.SelectedRate == nil && len(rates) == 1 && method == "" {
			page.SelectedRate = &rates[0]
		}
	}
	return page.SelectedRate == nil || !page.SelectedRate.cost.IsZero(), nil
}

func (h *StorefrontHandler) loadCheckoutPaymentMethods(w http.ResponseWriter, r *http.Request, currentCart *cart.Cart, page *StorefrontCheckoutPageData) bool {
	if h.paymentAvailability == nil {
		page.PaymentMethods = storefrontCheckoutPaymentMethods(h.text(r.Context()), h.payments)
		return true
	}
	ctx := r.Context()
	preview, err := h.previewCheckoutPricing(r, currentCart, page.Address.Country)
	var total *shared.Money
	if preview != nil {
		if preview.GrandTotal.IsZero() {
			required, err := h.paymentRequiredForShipping(r, currentCart, page)
			if err != nil {
				h.renderCheckoutRatesError(w, r, *page, err)
				return false
			}
			if !required {
				page.NoPaymentRequired = true
				return true
			}
		}
		total = &preview.DiscountedSubtotal
	}
	var options []checkoutmethod.PaymentOption
	if err == nil {
		options, err = h.paymentAvailability.Payment(ctx, checkoutmethod.QueryFromContext(ctx, page.Address.Country, currentCart.Currency, total))
	}
	if err != nil {
		status := storefrontCheckoutErrorStatus(err)
		if status >= 500 {
			logger.WithContext(h.log, ctx).Error("storefront.checkout.payment_methods_failed", err, nil)
		}
		page.ErrorMessage = h.storefrontCheckoutErrorMessage(r.Context(), err)
		h.renderCheckoutStatus(w, r, "checkout_address", *page, status)
		return false
	}
	page.PaymentMethods = make([]StorefrontCheckoutPayment, 0, len(options))
	for _, option := range options {
		view := storefrontCheckoutPaymentView(h.text(r.Context()), option.Provider)
		view.Label = option.Title
		if option.Code == payment.MethodManual {
			view.Instructions = option.Instructions()
		}
		view.Selected = len(options) == 1
		page.PaymentMethods = append(page.PaymentMethods, view)
	}
	if len(page.PaymentMethods) == 1 {
		page.Payment = page.PaymentMethods[0]
	}
	if len(options) == 0 {
		page.ErrorMessage = h.T(r.Context(), "No payment method is available for this cart right now.")
		if page.NeedsShipping && page.SelectedRate == nil {
			h.renderConfirmPaymentError(w, r, *page, currentCart, strings.TrimSpace(r.FormValue("shipping_method")), apperror.Validation(page.ErrorMessage))
			return false
		}
		h.renderCheckoutStatus(w, r, "checkout_payment", *page, http.StatusUnprocessableEntity)
		return false
	}
	return true
}

func storefrontCheckoutPaymentMethods(tx storefrontText, registry *payment.ProviderRegistry) []StorefrontCheckoutPayment {
	if registry == nil || registry.Len() == 0 {
		return []StorefrontCheckoutPayment{storefrontCheckoutPaymentView(tx, nil)}
	}
	methods := registry.EnabledMethods()
	views := make([]StorefrontCheckoutPayment, 0, len(methods))
	for i, method := range methods {
		provider, ok := registry.Get(method)
		if !ok {
			continue
		}
		view := storefrontCheckoutPaymentView(tx, provider)
		view.Selected = i == 0 && len(methods) == 1
		views = append(views, view)
	}
	if len(views) == 0 {
		return []StorefrontCheckoutPayment{storefrontCheckoutPaymentView(tx, nil)}
	}
	return views
}

func storefrontFindCheckoutPayment(methods []StorefrontCheckoutPayment, method string) *StorefrontCheckoutPayment {
	if len(methods) == 0 {
		return nil
	}
	method = strings.TrimSpace(method)
	if method == "" {
		return nil
	}
	for i := range methods {
		methods[i].Selected = methods[i].Method == method
		if methods[i].Selected {
			return &methods[i]
		}
	}
	return nil
}

func storefrontCheckoutPaymentView(tx storefrontText, provider payment.Provider) StorefrontCheckoutPayment {
	view := StorefrontCheckoutPayment{Method: "manual", Label: tx.T("Manual payment")}
	if provider == nil {
		view.IsManual = true
		view.Instructions = []string{
			tx.T("Place the order. The confirmation page has the bank transfer details."),
		}
		return view
	}
	view.Method = string(provider.Method())
	switch provider.Method() {
	case payment.MethodStripe:
		view.Label = "Stripe"
		view.IsStripe = true
		view.Instructions = []string{
			tx.T("Place the order, then enter your card on the next page."),
		}
	case payment.MethodManual:
		view.IsManual = true
		view.Instructions = []string{
			tx.T("Place the order. The confirmation page has the bank transfer details."),
		}
	default:
		view.Label = view.Method
	}
	return view
}

func storefrontCheckoutConfirmationNotice(tx storefrontText, method payment.PaymentMethod) string {
	if method == payment.MethodStripe {
		return tx.T("Your order is created and Stripe payment confirmation is still required.")
	}
	if method == payment.MethodManual {
		return tx.T("Your order has been placed and manual payment instructions are ready.")
	}
	return tx.T("Your order has been placed.")
}

// storefrontCheckoutDisplayTotal is the total shown where the shopper pays:
// the amount charged (goods + shipping + tax − store credit, PR-1913).
func storefrontCheckoutDisplayTotal(money locale.Formatter, cctx *checkoutApp.Context) string {
	if cctx == nil || cctx.Order == nil {
		return ""
	}
	payable, err := cctx.Order.PayableAmount()
	if err != nil {
		return ""
	}
	return formatStorefrontMoney(money, payable.Amount(), payable.Currency())
}

func (h *StorefrontHandler) storefrontCheckoutErrorMessage(ctx context.Context, err error) string {
	if err == nil {
		return ""
	}
	// Mask only true 500s; deliberate unavailable (503) keeps Message.
	if storefrontCheckoutErrorStatus(err) == http.StatusInternalServerError {
		return h.T(ctx, "Sorry, something went wrong. Please try again later.")
	}
	return h.customerErrorText(ctx, err)
}

func storefrontCheckoutErrorStatus(err error) int {
	switch {
	case apperror.Is(err, apperror.CodeValidation):
		return http.StatusUnprocessableEntity
	case apperror.Is(err, apperror.CodeNotFound):
		return http.StatusNotFound
	case apperror.Is(err, apperror.CodeForbidden):
		return http.StatusForbidden
	case apperror.Is(err, apperror.CodeConflict):
		return http.StatusConflict
	case apperror.Is(err, apperror.CodeUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
