package storefront_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontCart_LineAndSummary(t *testing.T) {
	body := renderCartPage(t, storefront.StorefrontCartPageData{
		Items: []storefront.StorefrontCartItem{{
			ProductName:   "Wireless Mouse",
			ProductSlug:   "wireless-mouse",
			VariantName:   "Black",
			VariantSKU:    "MOUSE-BLK",
			VariantID:     "v1",
			Quantity:      2,
			UnitPriceText: "PLN 49.99",
			LineTotalText: "PLN 99.98",
		}},
		Summary: storefront.StorefrontCartSummary{ItemCount: 1, TotalQuantity: 2, SubtotalText: "PLN 99.98"},
	})
	for _, needle := range []string{
		"<h1>Shopping Cart</h1>",
		`href="/products/wireless-mouse"`,
		"Wireless Mouse",
		"Black",
		"MOUSE-BLK",
		`name="quantity" type="number" min="1" step="1"`,
		`hx-post="/cart/update"`,
		`hx-post="/cart/remove"`,
		"PLN 99.98",
		`href="/checkout/address"`,
		">Checkout</a>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("cart missing %q", needle)
		}
	}
	for _, gone := range []string{"Basket", "Distinct items", "ready for checkout", "Nothing to show"} {
		if strings.Contains(body, gone) {
			t.Fatalf("cart still has %q", gone)
		}
	}
}

func TestStorefrontCart_Empty(t *testing.T) {
	body := renderCartPage(t, storefront.StorefrontCartPageData{EmptyMessage: "Your cart is empty."})
	if !strings.Contains(body, "Your cart is empty.") || strings.Contains(body, `href="/checkout/address"`) || strings.Contains(body, "cart-page--filled") {
		t.Fatalf("empty cart:\n%s", body)
	}
}

func TestStorefrontCheckout_AddressError(t *testing.T) {
	body := renderCheckout(t, "checkout_address", storefront.StorefrontCheckoutPageData{
		CSRFToken:     "tok",
		PrimaryAction: "/checkout/shipping",
		ErrorMessage:  "Street is required.",
		ContactEmail:  "ada@example.com",
		Address:       storefront.StorefrontCheckoutAddress{FirstName: "Ada", LastName: "Lovelace"},
		Progress: []storefront.StorefrontCheckoutProgressStep{
			{Label: "Address", Current: true},
			{Label: "Shipping"},
			{Label: "Payment"},
			{Label: "Confirm"},
		},
		Summary: storefront.StorefrontCartSummary{SubtotalText: "PLN 49.99", TotalQuantity: 1},
	})
	for _, needle := range []string{
		"<h1>Address</h1>",
		`aria-current="step"`,
		"Address",
		`role="alert"`,
		"Street is required.",
		`name="csrf_token" value="tok"`,
		`name="contact_email"`,
		`name="street"`,
		"PLN 49.99",
		"<h2>Order summary</h2>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("address missing %q", needle)
		}
	}
	if strings.Contains(body, "Confirm who this order is for") {
		t.Fatal("address still has the checkout intro")
	}
	summary := strings.Index(body, "Order summary")
	street := strings.Index(body, `name="street"`)
	if summary < 0 || street < 0 || summary < street {
		t.Fatal("summary is not after the address form")
	}
}

func TestStorefrontCheckout_ShippingHidesMethodCode(t *testing.T) {
	body := renderCheckout(t, "checkout_shipping", storefront.StorefrontCheckoutPageData{
		CSRFToken:    "tok",
		ContactEmail: "ada@example.com",
		Address:      storefront.StorefrontCheckoutAddress{FirstName: "Ada", LastName: "Lovelace", Street: "1 Road", City: "Krakow", Postcode: "30-001", Country: "PL"},
		Progress: []storefront.StorefrontCheckoutProgressStep{
			{Label: "Address", Complete: true},
			{Label: "Shipping", Current: true},
			{Label: "Payment"},
			{Label: "Confirm"},
		},
		Rates: []storefront.StorefrontCheckoutRate{{
			Method: "FLAT_RATE", Label: "Flat rate", CostText: "PLN 15.00", Selected: true,
		}},
		Summary: storefront.StorefrontCartSummary{SubtotalText: "PLN 49.99"},
	})
	if !strings.Contains(body, `value="FLAT_RATE"`) || !strings.Contains(body, "Flat rate") || !strings.Contains(body, "PLN 15.00") {
		t.Fatalf("shipping rate:\n%s", body)
	}
	if strings.Contains(body, ">FLAT_RATE<") || strings.Contains(body, "<small>") {
		t.Fatal("shipping method code is visible")
	}
}

func TestStorefrontCheckout_PaymentCopy(t *testing.T) {
	body := renderCheckout(t, "checkout_payment", storefront.StorefrontCheckoutPageData{
		CSRFToken: "tok",
		Payment: storefront.StorefrontCheckoutPayment{
			Method:       "manual",
			Label:        "Manual payment",
			Instructions: []string{"Place the order. The confirmation page has the bank transfer details."},
		},
		Progress: []storefront.StorefrontCheckoutProgressStep{
			{Label: "Address", Complete: true},
			{Label: "Shipping", Complete: true},
			{Label: "Payment", Current: true},
			{Label: "Confirm"},
		},
		SelectedRate: &storefront.StorefrontCheckoutRate{Label: "Flat rate", CostText: "PLN 15.00"},
		Summary:      storefront.StorefrontCartSummary{SubtotalText: "PLN 49.99"},
	})
	if strings.Contains(body, "server-rendered") || strings.Contains(body, "client-side") || strings.Contains(body, "orchestration") {
		t.Fatalf("payment copy:\n%s", body)
	}
	if !strings.Contains(body, "bank transfer details") || !strings.Contains(body, `name="payment_method" value="manual"`) {
		t.Fatalf("payment form:\n%s", body)
	}
}

func TestStorefrontCheckout_ConfirmLineTitle(t *testing.T) {
	body := renderCheckout(t, "checkout_confirm", storefront.StorefrontCheckoutPageData{
		Confirmation: &storefront.StorefrontCheckoutConfirmation{
			OrderID:   "11111111-2222-3333-4444-555555555555",
			TotalText: "PLN 64.99",
			Notice:    "Your order has been placed and manual payment instructions are ready.",
			Items: []storefront.StorefrontAccountOrderItem{{
				ProductName:   "Wireless Mouse",
				Name:          "Black",
				SKU:           "MOUSE-BLK",
				Quantity:      1,
				LineTotalText: "PLN 49.99",
			}},
			ContinueURL: "/products",
		},
	})
	if !strings.Contains(body, "<h1>Order Placed</h1>") || !strings.Contains(body, "PLN 64.99") {
		t.Fatalf("confirm heading:\n%s", body)
	}
	total := strings.Index(body, `class="checkout-confirmation__total"`)
	title := strings.Index(body, "<strong>Wireless Mouse</strong>")
	variant := strings.Index(body, "Black · Qty 1")
	ref := strings.Index(body, "Reference 11111111-2222-3333-4444-555555555555")
	if total < 0 || ref < total || title < 0 || variant < title {
		t.Fatalf("confirm line:\n%s", body)
	}
	if strings.Contains(body, "Order #11111111") || strings.Contains(body, "MOUSE-BLK") {
		t.Fatal("confirm still leads with the order id or the SKU")
	}
}

func renderCartPage(t *testing.T, page storefront.StorefrontCartPageData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := loadDefaultTheme(t).Render(&buf, "cart", page); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func renderCheckout(t *testing.T, name string, page storefront.StorefrontCheckoutPageData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := loadDefaultTheme(t).Render(&buf, name, page); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
