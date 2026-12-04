package checkout_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/id"
)

// metaProbeStep records the pricing meta it sees.
type metaProbeStep struct {
	meta map[string]interface{}
}

func (s *metaProbeStep) Name() string { return "meta_probe" }
func (s *metaProbeStep) Apply(_ context.Context, pctx *pricing.PricingContext) error {
	s.meta = make(map[string]interface{}, len(pctx.Meta))
	for k, v := range pctx.Meta {
		s.meta[k] = v
	}
	return nil
}

type couponPromotionRepo struct{ promos []promotion.Promotion }

func (r *couponPromotionRepo) FindByID(_ context.Context, id string) (*promotion.Promotion, error) {
	for i := range r.promos {
		if r.promos[i].ID == id {
			return &r.promos[i], nil
		}
	}
	return nil, nil
}
func (r *couponPromotionRepo) ListActive(_ context.Context, typ promotion.PromotionType) ([]promotion.Promotion, error) {
	var out []promotion.Promotion
	for _, p := range r.promos {
		if p.Type == typ && p.Active {
			out = append(out, p)
		}
	}
	return out, nil
}
func (r *couponPromotionRepo) List(_ context.Context, _, _ int) ([]promotion.Promotion, error) {
	return r.promos, nil
}
func (r *couponPromotionRepo) Save(_ context.Context, _ *promotion.Promotion) error { return nil }
func (r *couponPromotionRepo) Delete(_ context.Context, _ string) error             { return nil }

type couponCodeRepo struct{ coupons []promotion.Coupon }

func (r *couponCodeRepo) FindByCode(_ context.Context, code string) (*promotion.Coupon, error) {
	for i := range r.coupons {
		if r.coupons[i].Code == code {
			return &r.coupons[i], nil
		}
	}
	return nil, nil
}
func (r *couponCodeRepo) FindByID(_ context.Context, id string) (*promotion.Coupon, error) {
	for i := range r.coupons {
		if r.coupons[i].ID == id {
			return &r.coupons[i], nil
		}
	}
	return nil, nil
}
func (r *couponCodeRepo) ListByPromotion(_ context.Context, _ string) ([]promotion.Coupon, error) {
	return r.coupons, nil
}
func (r *couponCodeRepo) List(_ context.Context, _, _ int) ([]promotion.Coupon, error) {
	return r.coupons, nil
}
func (r *couponCodeRepo) Save(_ context.Context, _ *promotion.Coupon) error { return nil }
func (r *couponCodeRepo) Delete(_ context.Context, _ string) error          { return nil }

func TestRecalculatePricingStep_ForwardsCartCouponCode(t *testing.T) {
	probe := &metaProbeStep{}
	step := checkout.NewRecalculatePricingStep(pricing.NewPipeline(probe))

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v1")
	if err := cctx.Cart.ApplyCoupon("SAVE10"); err != nil {
		t.Fatalf("ApplyCoupon: %v", err)
	}

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := probe.meta["coupon_code"]; got != "SAVE10" {
		t.Fatalf("pricing meta coupon_code = %v, want SAVE10", got)
	}
}

func TestRecalculatePricingStep_NoCouponLeavesMetaUnset(t *testing.T) {
	probe := &metaProbeStep{}
	step := checkout.NewRecalculatePricingStep(pricing.NewPipeline(probe))

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Cart = cartWithItems(t, "cust-1", "v1")

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if _, ok := probe.meta["coupon_code"]; ok {
		t.Fatalf("coupon_code set without a cart coupon: %v", probe.meta["coupon_code"])
	}
}

func TestRecalculatePricingStep_CouponBoundCatalogPromotionApplies(t *testing.T) {
	now := time.Now()
	promoID := id.New()
	cond, _ := json.Marshal(map[string]string{"type": "always"})
	act, _ := json.Marshal(map[string]interface{}{"type": "percentage", "percentage": 10})
	promos := &couponPromotionRepo{promos: []promotion.Promotion{{
		ID: promoID, Name: "SAVE10", Type: promotion.TypeCatalog, Active: true, CouponBound: true,
		Conditions: cond, Actions: act, CreatedAt: now, UpdatedAt: now,
	}}}
	coupon, err := promotion.NewCoupon(id.New(), "SAVE10", promoID)
	if err != nil {
		t.Fatalf("NewCoupon: %v", err)
	}
	coupons := &couponCodeRepo{coupons: []promotion.Coupon{coupon}}
	pipeline := pricing.NewPipeline(
		appPricing.NewCatalogPromotionStep(promos, coupons, nil),
		pricing.NewFinalizeStep(),
	)

	run := func(code string) *pricing.PricingContext {
		t.Helper()
		cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
		cctx.Cart = cartWithItems(t, "cust-1", "v1")
		if code != "" {
			if err := cctx.Cart.ApplyCoupon(code); err != nil {
				t.Fatalf("ApplyCoupon: %v", err)
			}
		}
		if err := checkout.NewRecalculatePricingStep(pipeline).Execute(context.Background(), cctx); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		raw, _ := cctx.GetMeta("pricing")
		return raw.(*pricing.PricingContext)
	}

	with := run("SAVE10")
	if with.DiscountsTotal.Amount() != 100 {
		t.Fatalf("with coupon: discounts = %d, want 100", with.DiscountsTotal.Amount())
	}
	if with.GrandTotal.Amount() != 900 {
		t.Fatalf("with coupon: grand total = %d, want 900", with.GrandTotal.Amount())
	}

	without := run("")
	if !without.DiscountsTotal.IsZero() {
		t.Fatalf("without coupon: discounts = %d, want 0", without.DiscountsTotal.Amount())
	}
}
