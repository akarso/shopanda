package storefront_test

import (
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/theme"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

// PR-1927: plugin pricing fees on order JSON, checkout JSON and the account
// order page.

func newFeeOrder(t *testing.T, customerID string) order.Order {
	t.Helper()
	item, err := order.NewItem("v1", "SKU-1", "Item", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("o1", customerID, "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := o.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := o.SetFees(shared.MustNewMoney(300, "EUR")); err != nil {
		t.Fatalf("SetFees: %v", err)
	}
	if err := o.SetTaxSnapshot("PL", shared.MustNewMoney(575, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	return o
}

func TestToOrderResponse_FeeTotals(t *testing.T) {
	o := newFeeOrder(t, "cust-1")
	if err := o.ApplyStoreCredit(shared.MustNewMoney(100, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}
	resp, err := storefront.ToOrderResponse(context.Background(), nil, &o)
	if err != nil {
		t.Fatalf("ToOrderResponse: %v", err)
	}
	raw, _ := json.Marshal(resp)
	var got map[string]interface{}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := map[string]float64{
		"total_amount":    2000,
		"shipping_amount": 500,
		"fee_amount":      300,
		"tax_amount":      575,
		"grand_total":     3375,
		"payable_amount":  3275,
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v (json %s)", k, got[k], v, raw)
		}
	}
}

// feeStep is a pricing step adding a cart-level fee, as a plugin step does.
type feeStep struct{ amount int64 }

func (s feeStep) Name() string { return "test_fee" }

func (s feeStep) Apply(_ context.Context, pctx *pricing.PricingContext) error {
	adj, err := pricing.NewAdjustment(pricing.AdjustmentFee, "plugin.handling", shared.MustNewMoney(s.amount, pctx.Currency))
	if err != nil {
		return err
	}
	pctx.Adjustments = append(pctx.Adjustments, adj)
	return nil
}

func TestCheckoutHandler_StartCheckout_FeeInTotals(t *testing.T) {
	carts, variants, prices, _, mux := checkoutBuildWithPricing(nil, true, feeStep{amount: 300})
	cartID := seedCheckoutCart(carts, variants, prices) // 2 × 1500

	body := `{"cart_id":"` + cartID + `","address":` + checkoutAddressJSON() + `}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/checkout", strings.NewReader(body))
	req = testhelper.CustomerRequest(req, "cust-1")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	o := parseCheckoutBody(t, rec)["data"].(map[string]interface{})["order"].(map[string]interface{})
	want := map[string]float64{
		"total_amount":   3000,
		"fee_amount":     300,
		"grand_total":    3300,
		"payable_amount": 3300,
	}
	for k, v := range want {
		if o[k] != v {
			t.Errorf("%s = %v, want %v (order %v)", k, o[k], v, o)
		}
	}
}

func TestStorefrontHandler_AccountOrderDetail_TotalIncludesFee(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	authSvc, _ := newStorefrontAuthService(t)
	out, err := authSvc.Register(context.Background(), appAuth.RegisterInput{Email: "ada@example.com", Password: "password123", FirstName: "Ada", LastName: "Lovelace"})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	o := newFeeOrder(t, out.CustomerID)
	orders.byID[o.ID] = &o
	orders.byCustomer[out.CustomerID] = []order.Order{o}

	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithAccount(authSvc, orders, &storefrontAccountDeleterStub{})
	id, err := identity.NewIdentity(out.CustomerID, identity.RoleCustomer)
	if err != nil {
		t.Fatalf("NewIdentity: %v", err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/account/orders/o1", nil)
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	// 2000 + 500 + 300 + 575 = 3375.
	if body := rec.Body.String(); !strings.Contains(body, "€33.75") {
		t.Fatalf("account order total must include the fee (€33.75): %s", body)
	}
}

func TestAccountOrderDetailTemplate_ShowsFees(t *testing.T) {
	root := findRepoRoot(t)
	rel := "themes/default/templates/account_order_detail.html"
	raw, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	src := `{{ define "_account_nav.html" }}{{ end }}` + "\n" + string(raw) + "\n{{ template \"content\" . }}\n"
	tmpl, err := template.New(filepath.Base(rel)).Funcs(theme.SourceTextFuncs()).Parse(src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	render := func(fees string) string {
		var buf strings.Builder
		if err := tmpl.ExecuteTemplate(&buf, "content", map[string]interface{}{
			"OrderID":    "ord-1",
			"TotalText":  "EUR 33.75",
			"FeesText":   fees,
			"AccountNav": map[string]string{},
		}); err != nil {
			t.Fatalf("execute: %v", err)
		}
		return buf.String()
	}
	if out := render("EUR 3.00"); !strings.Contains(out, "<span>Fees</span>") || !strings.Contains(out, "EUR 3.00") {
		t.Fatalf("fees row missing: %s", out)
	}
	if out := render(""); strings.Contains(out, "<span>Fees</span>") {
		t.Fatalf("no fees row expected without fees: %s", out)
	}
}
