package cart_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// listingPromotionRepo returns its active promotions from ListActive so the
// real promotion pricing steps can run.
type listingPromotionRepo struct{ promos []promotion.Promotion }

func (r *listingPromotionRepo) FindByID(_ context.Context, promoID string) (*promotion.Promotion, error) {
	for i := range r.promos {
		if r.promos[i].ID == promoID {
			return &r.promos[i], nil
		}
	}
	return nil, nil
}
func (r *listingPromotionRepo) ListActive(_ context.Context, typ promotion.PromotionType) ([]promotion.Promotion, error) {
	var out []promotion.Promotion
	for _, p := range r.promos {
		if p.Type == typ && p.Active {
			out = append(out, p)
		}
	}
	return out, nil
}
func (r *listingPromotionRepo) List(_ context.Context, _, _ int) ([]promotion.Promotion, error) {
	return r.promos, nil
}
func (r *listingPromotionRepo) Save(_ context.Context, _ *promotion.Promotion) error { return nil }
func (r *listingPromotionRepo) Delete(_ context.Context, _ string) error             { return nil }

// adjustmentProbe records the cart-level adjustments after promotions ran.
type adjustmentProbe struct{ adjustments []pricing.Adjustment }

func (p *adjustmentProbe) Name() string { return "adjustment_probe" }
func (p *adjustmentProbe) Apply(_ context.Context, pctx *pricing.PricingContext) error {
	p.adjustments = append([]pricing.Adjustment(nil), pctx.Adjustments...)
	return nil
}

type couponFixture struct {
	svc     *cartApp.Service
	carts   *stubCartRepo
	probe   *adjustmentProbe
	promoID string
}

func newCouponFixture(t *testing.T, typ promotion.PromotionType, couponBound bool) couponFixture {
	t.Helper()
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 2000)

	now := time.Now()
	promoID := id.New()
	cond := map[string]interface{}{"type": "min_cart_total", "value": 1, "currency": "EUR"}
	if typ == promotion.TypeCatalog {
		cond = map[string]interface{}{"type": "always"}
	}
	condJSON, _ := json.Marshal(cond)
	actJSON, _ := json.Marshal(map[string]interface{}{"type": "percentage", "percentage": 10})
	promos := &listingPromotionRepo{promos: []promotion.Promotion{{
		ID: promoID, Name: "Save 10", Type: typ, Active: true, CouponBound: couponBound,
		Conditions: condJSON, Actions: actJSON, CreatedAt: now, UpdatedAt: now,
	}}}
	coupons := &stubCouponRepo{coupons: map[string]*promotion.Coupon{
		"SAVE10": {ID: id.New(), Code: "SAVE10", PromotionID: promoID, Active: true},
	}}
	probe := &adjustmentProbe{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		appPricing.NewCatalogPromotionStep(promos, coupons, nil),
		appPricing.NewCartPromotionStep(promos, coupons, nil),
		probe,
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, promos, coupons, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil)
	return couponFixture{svc: svc, carts: carts, probe: probe, promoID: promoID}
}

func TestService_ApplyCoupon_CartPromotionAppliesCartDiscount(t *testing.T) {
	f := newCouponFixture(t, promotion.TypeCart, true)
	ctx := context.Background()
	c, err := f.svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := f.svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	if len(f.probe.adjustments) != 0 {
		t.Fatalf("cart discount before coupon: %+v", f.probe.adjustments)
	}

	got, err := f.svc.ApplyCoupon(ctx, c.ID, "cust-1", "SAVE10")
	if err != nil {
		t.Fatalf("ApplyCoupon: %v", err)
	}
	if got.CouponCode != "SAVE10" {
		t.Fatalf("CouponCode = %q, want SAVE10", got.CouponCode)
	}
	if len(f.probe.adjustments) != 1 {
		t.Fatalf("cart adjustments = %+v, want one cart discount", f.probe.adjustments)
	}
	adj := f.probe.adjustments[0]
	if adj.Type != pricing.AdjustmentDiscount || adj.Code != "promo."+f.promoID || adj.Amount.Amount() != 200 {
		t.Fatalf("cart adjustment = %+v, want discount promo.%s of 200", adj, f.promoID)
	}
}

func TestService_ApplyCoupon_CaseInsensitiveAndTrimmed(t *testing.T) {
	f := newCouponFixture(t, promotion.TypeCatalog, true)
	ctx := context.Background()
	c, err := f.svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := f.svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}

	got, err := f.svc.ApplyCoupon(ctx, c.ID, "cust-1", "  save10 ")
	if err != nil {
		t.Fatalf("ApplyCoupon: %v", err)
	}
	if got.CouponCode != "SAVE10" {
		t.Fatalf("CouponCode = %q, want the stored code SAVE10", got.CouponCode)
	}
}

func TestService_ApplyCoupon_BlankCodeRefused(t *testing.T) {
	f := newCouponFixture(t, promotion.TypeCart, true)
	ctx := context.Background()
	c, err := f.svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := f.svc.ApplyCoupon(ctx, c.ID, "cust-1", "   "); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("ApplyCoupon(blank) error = %v, want validation", err)
	}
}

func TestService_ApplyCoupon_NotCouponBoundRefused(t *testing.T) {
	f := newCouponFixture(t, promotion.TypeCart, false)
	ctx := context.Background()
	c, err := f.svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := f.svc.ApplyCoupon(ctx, c.ID, "cust-1", "SAVE10"); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("ApplyCoupon error = %v, want validation (promotion not coupon-bound)", err)
	}
}

func TestService_ClaimGuestCart_CarriesCartPromotionCoupon(t *testing.T) {
	f := newCouponFixture(t, promotion.TypeCart, true)
	ctx := context.Background()
	if _, err := f.svc.CreateCart(ctx, "cust-1", "EUR"); err != nil {
		t.Fatalf("CreateCart customer: %v", err)
	}
	guest, err := f.svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := f.svc.AddItem(ctx, guest.ID, "", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}
	if _, err := f.svc.ApplyCoupon(ctx, guest.ID, "", "save10"); err != nil {
		t.Fatalf("ApplyCoupon guest: %v", err)
	}

	if _, err := f.svc.ClaimGuestCart(ctx, guest.ID, "cust-1"); err != nil {
		t.Fatalf("ClaimGuestCart: %v", err)
	}
	merged, err := f.svc.GetActiveCartByCustomer(ctx, "cust-1")
	if err != nil {
		t.Fatalf("GetActiveCartByCustomer: %v", err)
	}
	if merged.CouponCode != "SAVE10" {
		t.Fatalf("CouponCode = %q, want SAVE10", merged.CouponCode)
	}
}
