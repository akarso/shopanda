package storefront_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontAccount_LoginCard(t *testing.T) {
	body := renderAccount(t, "account_login", storefront.StorefrontAccountLoginPageData{
		CSRFToken: "tok", RedirectTo: "/checkout/address", Email: "ada@example.com",
		ErrorMessage: "Email or password is incorrect.",
	})
	for _, needle := range []string{
		`class="account-shell account-shell--gate"`,
		"<h1>Sign in</h1>",
		"<title>Sign in",
		`name="csrf_token" value="tok"`,
		`name="email"`,
		`name="password"`,
		`role="alert"`,
		"Email or password is incorrect.",
		`href="/account/register?redirect_to=%2Fcheckout%2Faddress"`,
		">Create an account</a>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("login missing %q", needle)
		}
	}
	if strings.Contains(body, `class="eyebrow"`) || strings.Contains(body, `class="chip"`) {
		t.Fatal("login still uses an eyebrow or a chip")
	}
}

func TestStorefrontAccount_RegisterCard(t *testing.T) {
	body := renderAccount(t, "account_register", storefront.StorefrontAccountRegisterPageData{CSRFToken: "tok"})
	for _, needle := range []string{
		"<h1>Create account</h1>",
		`name="first_name"`,
		`name="password" type="password" autocomplete="new-password" minlength="8"`,
		`href="/account/login"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("register missing %q", needle)
		}
	}
}

func TestStorefrontAccount_OrdersNav(t *testing.T) {
	nav := accountNav("orders")
	body := renderAccount(t, "account_orders", storefront.StorefrontAccountOrdersPageData{
		AccountNav: nav,
		Orders: []storefront.StorefrontAccountOrderRow{{
			ID: "ord-1", DateText: "4 Dec 2026", TotalText: "PLN 49.99", Status: "paid", URL: "/account/orders/ord-1",
		}},
	})
	for _, needle := range []string{
		`class="account-shell account-shell--app"`,
		`aria-label="Account sections"`,
		`href="/account/orders" aria-current="page"`,
		`href="/account/returns"`,
		`href="/account/orders/ord-1"`,
		"PLN 49.99",
		"<h1>Orders</h1>",
		"<title>Orders",
		`role="columnheader">Order</span>`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("orders missing %q", needle)
		}
	}
	if strings.Contains(body, `class="chip`) {
		t.Fatal("section nav is still chips")
	}
	empty := renderAccount(t, "account_orders", storefront.StorefrontAccountOrdersPageData{
		AccountNav: accountNav("orders"), EmptyMessage: "You have not placed any orders yet.",
	})
	if !strings.Contains(empty, "You have not placed any orders yet.") {
		t.Fatalf("empty orders:\n%s", empty)
	}
}

func TestStorefrontAccount_ProfileHidesReturns(t *testing.T) {
	body := renderAccount(t, "account_profile", storefront.StorefrontAccountProfilePageData{
		AccountNav: accountNav("profile"), CSRFToken: "tok",
		Email: "ada@example.com", FirstName: "Ada", LastName: "Lovelace",
	})
	if !strings.Contains(body, `href="/account/profile" aria-current="page"`) || !strings.Contains(body, "ada@example.com") || !strings.Contains(body, `name="first_name" value="Ada"`) || !strings.Contains(body, `href="/account/security">Manage password and sign-in</a>`) {
		t.Fatalf("profile:\n%s", body)
	}
	if strings.Contains(body, `href="/account/returns"`) {
		t.Fatal("returns link shows outside orders and returns")
	}
}

func TestStorefrontAccount_AddressesForm(t *testing.T) {
	body := renderAccount(t, "account_addresses", storefront.StorefrontAccountAddressesPageData{
		AccountNav: accountNav("addresses"), CSRFToken: "tok",
		FormAction: "/account/addresses", FormTitle: "Add address", SubmitLabel: "Save address",
		EmptyMessage: "You have no saved addresses.",
		Countries:    []storefront.StorefrontCheckoutOption{{Value: "PL", Label: "Poland"}},
		Addresses: []storefront.StorefrontAccountAddressRow{{
			ID: "addr-1", Recipient: "Ada Lovelace", Lines: []string{"1 Road"}, EditURL: "/account/addresses/addr-1",
		}},
	})
	for _, needle := range []string{
		`id="address-addr-1"`,
		`href="/account/addresses/addr-1"`,
		`action="/account/addresses/addr-1/delete"`,
		`name="street"`,
		`name="country"`,
		"Poland",
		`name="is_default"`,
		">Save address</button>",
		"<h2>Add address</h2>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("addresses missing %q", needle)
		}
	}
}

func TestStorefrontAccount_OrderDetailReference(t *testing.T) {
	body := renderAccount(t, "account_order_detail", storefront.StorefrontAccountOrderDetailPageData{
		AccountNav: accountNav("orders"), OrderID: "ord-1", DateText: "4 Dec 2026", Status: "paid",
		TotalText: "PLN 64.99", BackURL: "/account/orders", ReturnsURL: "/account/returns",
		Items: []storefront.StorefrontAccountOrderItem{{
			Name: "Black", SKU: "MOUSE-BLK", Quantity: 1, LineTotalText: "PLN 49.99",
		}},
	})
	if !strings.Contains(body, "<h1>Order</h1>") || !strings.Contains(body, "<title>Order") || !strings.Contains(body, "Reference ord-1") || !strings.Contains(body, "<strong>Black</strong>") || !strings.Contains(body, "MOUSE-BLK · Qty 1") {
		t.Fatalf("order detail:\n%s", body)
	}
}

func TestStorefrontAccount_ReturnsRow(t *testing.T) {
	body := renderAccount(t, "account_returns", storefront.StorefrontAccountReturnsPageData{
		AccountNav: accountNav("returns"), CSRFToken: "tok",
		Returns: []storefront.StorefrontAccountReturnRow{{
			ID: "ret-1", OrderID: "ord-1", DateText: "4 Dec 2026", Status: "requested",
			URL: "/account/orders/ord-1", CanCancel: true,
		}},
	})
	for _, needle := range []string{
		`href="/account/returns" aria-current="page"`,
		`action="/account/returns/ret-1/cancel"`,
		`class="account-quiet-button">Cancel</button>`,
		`role="columnheader">Return</span>`,
		`role="columnheader">Action</span>`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("returns missing %q\n%s", needle, body)
		}
	}
	css := readDefaultCSS(t)
	narrow := cssMediaBody(t, css, "@media (max-width: 900px)")
	head := cssRuleBody(t, narrow, ".account-orders-table__head")
	for _, decl := range []string{"position: absolute", "clip: rect(0, 0, 0, 0)", "width: 1px", "overflow: hidden"} {
		if !strings.Contains(head, decl) {
			t.Fatalf("narrow header missing %q\n%s", decl, head)
		}
	}
	if strings.Contains(head, "display: none") || strings.Contains(head, "display:none") {
		t.Fatalf("narrow header removes itself:\n%s", head)
	}
	sr := cssRuleBody(t, cssWithoutMedia(css), ".sr-only")
	if normalizeCSSDecls(head) != normalizeCSSDecls(sr) {
		t.Fatalf("narrow header\n%s\nsr-only\n%s", head, sr)
	}
	nav := cssRuleBody(t, narrow, ".account-nav a")
	if !strings.Contains(nav, "min-height: 2.75rem") {
		t.Fatalf("narrow nav:\n%s", nav)
	}
	desktop := cssRuleBody(t, cssWithoutMedia(css), ".account-nav a")
	if strings.Contains(desktop, "min-height") {
		t.Fatalf("desktop nav is tall:\n%s", desktop)
	}
}

func TestStorefrontAccount_SecurityAndPreferences(t *testing.T) {
	security := renderAccount(t, "account_security", storefront.StorefrontAccountSecurityPageData{
		AccountNav: accountNav("security"), CSRFToken: "tok", Email: "ada@example.com",
	})
	for _, needle := range []string{
		`action="/account/security/password"`,
		`name="current_password"`,
		`action="/account/security/email"`,
		`name="confirm_delete"`,
		`action="/account/logout"`,
		`href="/account/security" aria-current="page"`,
	} {
		if !strings.Contains(security, needle) {
			t.Fatalf("security missing %q", needle)
		}
	}
	prefs := renderAccount(t, "account_preferences", storefront.StorefrontAccountPreferencesPageData{
		AccountNav: accountNav("preferences"), CSRFToken: "tok", Marketing: true,
	})
	if !strings.Contains(prefs, `name="marketing" value="1"`) || !strings.Contains(prefs, "checked") {
		t.Fatalf("preferences:\n%s", prefs)
	}
	verify := renderAccount(t, "account_security_verify", storefront.StorefrontAccountSecurityVerifyPageData{
		CSRFToken: "tok", Email: "ada@example.com", RedirectTo: "/account/security",
	})
	if !strings.Contains(verify, `name="action" value="email_link"`) || !strings.Contains(verify, `class="account-shell account-shell--gate"`) {
		t.Fatalf("security verify:\n%s", verify)
	}
	email := renderAccount(t, "account_verify_email", storefront.StorefrontAccountEmailVerificationPageData{
		ContinueURL: "/account/login", SuccessMessage: "Email verified.",
	})
	if !strings.Contains(email, `href="/account/login"`) || !strings.Contains(email, "Email verified.") || !strings.Contains(email, `class="account-shell account-shell--gate"`) || !strings.Contains(email, "<title>Verify your email") {
		t.Fatalf("verify email:\n%s", email)
	}
	claim := renderAccount(t, "account_orders_claim", storefront.StorefrontAccountOrdersClaimPageData{
		CSRFToken: "tok", ClaimToken: "claim-tok", Email: "ada@example.com",
		Orders: []storefront.StorefrontAccountOrderRow{{ID: "ord-1", DateText: "4 Dec", TotalText: "PLN 10.00", Status: "paid"}},
	})
	if !strings.Contains(claim, `name="claim_token" value="claim-tok"`) || !strings.Contains(claim, "account-panel--wide") {
		t.Fatalf("claim:\n%s", claim)
	}
}

func accountNav(current string) storefront.StorefrontAccountNavData {
	return storefront.StorefrontAccountNavData{
		OrdersURL: "/account/orders", ReturnsURL: "/account/returns", ProfileURL: "/account/profile",
		AddressesURL: "/account/addresses", PreferencesURL: "/account/preferences", SecurityURL: "/account/security",
		Current: current,
	}
}

func renderAccount(t *testing.T, name string, page any) string {
	t.Helper()
	var buf bytes.Buffer
	if err := loadDefaultTheme(t).Render(&buf, "en", name, page); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// PR-1996: the orders page offers to attach guest orders with a CSRF form.
func TestStorefrontAccount_OrdersGuestNotice(t *testing.T) {
	body := renderAccount(t, "account_orders", storefront.StorefrontAccountOrdersPageData{
		AccountNav:      accountNav("orders"),
		GuestOrderCount: 3,
		CSRFToken:       "tok",
	})
	for _, needle := range []string{
		`action="/account/orders/attach-guest" method="post"`,
		`name="csrf_token" value="tok"`,
		"3 orders were placed as a guest with your email address.",
		"Attach them to my account",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("orders page missing %q", needle)
		}
	}
	none := renderAccount(t, "account_orders", storefront.StorefrontAccountOrdersPageData{AccountNav: accountNav("orders")})
	if strings.Contains(none, "attach-guest") {
		t.Fatal("guest notice shown with no guest orders")
	}
}
