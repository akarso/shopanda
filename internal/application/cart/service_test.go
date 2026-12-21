package cart_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/testutil"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	"github.com/akarso/shopanda/internal/application/hooks"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	domainCart "github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ── stub implementations ────────────────────────────────────────────────

// stubCartRepo is an in-memory cart repository for tests.
type stubCartRepo struct {
	mu    sync.RWMutex
	carts map[string]*domainCart.Cart
}

func newStubCartRepo() *stubCartRepo {
	return &stubCartRepo{carts: make(map[string]*domainCart.Cart)}
}

func (r *stubCartRepo) FindByID(_ context.Context, id string) (*domainCart.Cart, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.carts[id]
	if !ok {
		return nil, nil
	}
	clone := *c
	clone.Items = make([]domainCart.Item, len(c.Items))
	copy(clone.Items, c.Items)
	return &clone, nil
}

func (r *stubCartRepo) FindActiveByCustomerID(_ context.Context, customerID string) (*domainCart.Cart, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, c := range r.carts {
		if c.CustomerID == customerID && c.IsActive() {
			clone := *c
			clone.Items = make([]domainCart.Item, len(c.Items))
			copy(clone.Items, c.Items)
			return &clone, nil
		}
	}
	return nil, nil
}

func (r *stubCartRepo) Save(_ context.Context, c *domainCart.Cart) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Store a shallow copy so tests can verify independently.
	clone := *c
	clone.Items = make([]domainCart.Item, len(c.Items))
	copy(clone.Items, c.Items)
	r.carts[c.ID] = &clone
	return nil
}

func (r *stubCartRepo) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.carts, id)
	return nil
}

func (r *stubCartRepo) DeleteEmptyGuestIfUnchanged(_ context.Context, cartID string, expectedVersion int) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.carts[cartID]
	if !ok || c.CustomerID != "" || c.ItemCount() > 0 || c.Version != expectedVersion {
		return false, nil
	}
	delete(r.carts, cartID)
	return true, nil
}

func (r *stubCartRepo) FindRecoveryCandidates(_ context.Context, _ time.Time, _ int) ([]*domainCart.Cart, error) {
	return nil, nil
}

func (r *stubCartRepo) MarkRecoveryEmailSent(_ context.Context, _ string, _ time.Time) (bool, error) {
	return false, nil
}
func (r *stubCartRepo) ClearRecoveryEmailSent(context.Context, string, time.Time) error { return nil }

// stubPriceRepo returns pre-set prices by variant+currency+store.
type stubPriceRepo struct {
	mu     sync.RWMutex
	prices map[string]*pricing.Price // key: "variantID:currency:storeID"
	writes int
	reads  int
}

func newStubPriceRepo() *stubPriceRepo {
	return &stubPriceRepo{prices: make(map[string]*pricing.Price)}
}

func (r *stubPriceRepo) set(variantID, currency string, amount int64) {
	r.setWithStore(variantID, currency, "", amount)
}

func (r *stubPriceRepo) setWithStore(variantID, currency, storeID string, amount int64) {
	key := variantID + ":" + currency + ":" + storeID
	p, _ := pricing.NewPrice("price-"+key, variantID, storeID, shared.MustNewMoney(amount, currency))
	r.mu.Lock()
	r.prices[key] = &p
	r.mu.Unlock()
}

func (r *stubPriceRepo) FindByVariantCurrencyAndStore(_ context.Context, variantID, currency, storeID string) (*pricing.Price, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads++
	p := r.prices[variantID+":"+currency+":"+storeID]
	if p == nil {
		return nil, nil
	}
	clone := *p
	return &clone, nil
}

func (r *stubPriceRepo) FindByVariantsCurrencyAndStore(ctx context.Context, variantIDs []string, currency, storeID string) (map[string]*pricing.Price, error) {
	return testutil.FindByVariantsCurrencyAndStoreFromFind(ctx, r.FindByVariantCurrencyAndStore, variantIDs, currency, storeID)
}

func (r *stubPriceRepo) ListByVariantID(_ context.Context, _ string) ([]pricing.Price, error) {
	return nil, nil
}

func (r *stubPriceRepo) List(_ context.Context, _, _ int) ([]pricing.Price, error) {
	return nil, nil
}

func (r *stubPriceRepo) Upsert(_ context.Context, _ *pricing.Price) error {
	r.mu.Lock()
	r.writes++
	r.mu.Unlock()
	return nil
}

// testLogger returns a silent logger for tests.
func testLogger() logger.Logger {
	return logger.NewWithWriter(io.Discard, "error")
}

// testBus returns an event bus for tests.
func testBus() *event.Bus {
	return event.NewBus(testLogger())
}

// testPipeline returns a pricing pipeline with BasePriceStep + FinalizeStep.
func testPipeline(prices pricing.PriceRepository) pricing.Pipeline {
	return pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		pricing.NewFinalizeStep(),
	)
}

type stubTaxRateRepo struct {
	rates map[string]*tax.TaxRate
	err   error
}

type stubPromotionRepo struct {
	promotions map[string]*promotion.Promotion
	err        error
}

func (r *stubPromotionRepo) FindByID(_ context.Context, promoID string) (*promotion.Promotion, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.promotions[promoID], nil
}

func (r *stubPromotionRepo) ListActive(_ context.Context, _ promotion.PromotionType) ([]promotion.Promotion, error) {
	return nil, nil
}

func (r *stubPromotionRepo) List(_ context.Context, _, _ int) ([]promotion.Promotion, error) {
	return nil, nil
}

func (r *stubPromotionRepo) Save(_ context.Context, _ *promotion.Promotion) error { return nil }
func (r *stubPromotionRepo) Delete(_ context.Context, _ string) error             { return nil }

type stubCouponRepo struct {
	coupons map[string]*promotion.Coupon
	err     error
}

func (r *stubCouponRepo) FindByCode(_ context.Context, code string) (*promotion.Coupon, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.coupons[code], nil
}

func (r *stubCouponRepo) FindByID(_ context.Context, couponID string) (*promotion.Coupon, error) {
	if r.err != nil {
		return nil, r.err
	}
	for _, coupon := range r.coupons {
		if coupon.ID == couponID {
			return coupon, nil
		}
	}
	return nil, nil
}

func (r *stubCouponRepo) ListByPromotion(_ context.Context, _ string) ([]promotion.Coupon, error) {
	return nil, nil
}

func (r *stubCouponRepo) List(_ context.Context, _, _ int) ([]promotion.Coupon, error) {
	out := make([]promotion.Coupon, 0, len(r.coupons))
	for _, coupon := range r.coupons {
		out = append(out, *coupon)
	}
	return out, nil
}

func (r *stubCouponRepo) Save(_ context.Context, _ *promotion.Coupon) error { return nil }
func (r *stubCouponRepo) Delete(_ context.Context, _ string) error          { return nil }

type deleteFailCartRepo struct {
	*stubCartRepo
	deleteErr       error
	failDeleteCount int
}

func (r *deleteFailCartRepo) Delete(ctx context.Context, id string) error {
	if r.failDeleteCount > 0 {
		r.failDeleteCount--
		return r.deleteErr
	}
	return r.stubCartRepo.Delete(ctx, id)
}

func (r *deleteFailCartRepo) DeleteEmptyGuestIfUnchanged(ctx context.Context, cartID string, expectedVersion int) (bool, error) {
	c, err := r.FindByID(ctx, cartID)
	if err != nil {
		return false, err
	}
	if c == nil || c.CustomerID != "" || c.ItemCount() > 0 || c.Version != expectedVersion {
		return false, nil
	}
	if err := r.Delete(ctx, cartID); err != nil {
		return false, err
	}
	return true, nil
}

type probeStep struct {
	name string
	fn   func(context.Context, *pricing.PricingContext) error
}

func (s probeStep) Name() string { return s.name }

func (s probeStep) Apply(ctx context.Context, pctx *pricing.PricingContext) error {
	return s.fn(ctx, pctx)
}

func (r *stubTaxRateRepo) FindByCountryClassAndStore(_ context.Context, country, class, storeID string) (*tax.TaxRate, error) {
	if r.err != nil {
		return nil, r.err
	}
	return r.rates[country+":"+class+":"+storeID], nil
}

func (r *stubTaxRateRepo) ListByCountry(_ context.Context, _ string) ([]tax.TaxRate, error) {
	return nil, nil
}

func (r *stubTaxRateRepo) ListByClass(_ context.Context, _ string) ([]tax.TaxRate, error) {
	return nil, nil
}

func (r *stubTaxRateRepo) Upsert(_ context.Context, _ *tax.TaxRate) error { return nil }
func (r *stubTaxRateRepo) CreateIfNotExists(_ context.Context, _ *tax.TaxRate) (bool, error) {
	return false, nil
}
func (r *stubTaxRateRepo) Delete(_ context.Context, _ string) error { return nil }

var permissiveVR, permissivePR = cartApp.PermissiveCatalogRepos()

// ── tests ───────────────────────────────────────────────────────────────

func TestService_CreateCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	c, err := svc.CreateCart(context.Background(), "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if c.ID == "" {
		t.Error("expected non-empty ID")
	}
	if c.Currency != "EUR" {
		t.Errorf("Currency = %q, want EUR", c.Currency)
	}
	if c.Status() != domainCart.CartStatusActive {
		t.Errorf("Status = %q, want active", c.Status())
	}
	if c.CustomerID != "cust-1" {
		t.Errorf("CustomerID = %q, want cust-1", c.CustomerID)
	}
	// Verify persisted.
	got, _ := carts.FindByID(context.Background(), c.ID)
	if got == nil {
		t.Error("cart not persisted")
	}
}

func TestService_CreateCart_Guest(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	c, err := svc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if c.CustomerID != "" {
		t.Errorf("CustomerID = %q, want empty", c.CustomerID)
	}
	if c.Status() != domainCart.CartStatusActive {
		t.Errorf("Status = %q, want active", c.Status())
	}
	persisted, _ := carts.FindByID(context.Background(), c.ID)
	if persisted == nil {
		t.Fatal("guest cart not persisted")
	}
	if persisted.CustomerID != "" {
		t.Errorf("persisted CustomerID = %q, want empty", persisted.CustomerID)
	}
}

func TestService_DiscardEmptyGuestCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	empty, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	discarded, err := svc.DiscardEmptyGuestCart(ctx, empty.ID)
	if err != nil {
		t.Fatalf("discard empty: %v", err)
	}
	if !discarded {
		t.Fatal("empty guest cart should report discarded")
	}
	if got, _ := carts.FindByID(ctx, empty.ID); got != nil {
		t.Fatal("empty guest cart should be deleted")
	}

	customer, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	discarded, err = svc.DiscardEmptyGuestCart(ctx, customer.ID)
	if err != nil {
		t.Fatalf("discard customer: %v", err)
	}
	if discarded {
		t.Fatal("customer cart must not report discarded")
	}
	if got, _ := carts.FindByID(ctx, customer.ID); got == nil {
		t.Fatal("customer cart must not be discarded")
	}

	filled, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddItem(ctx, filled.ID, "", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatal(err)
	}
	discarded, err = svc.DiscardEmptyGuestCart(ctx, filled.ID)
	if err != nil {
		t.Fatalf("discard filled: %v", err)
	}
	if discarded {
		t.Fatal("guest cart with items must not report discarded")
	}
	if got, _ := carts.FindByID(ctx, filled.ID); got == nil {
		t.Fatal("guest cart with items must not be discarded")
	}
}

func TestService_CreateCart_InvalidCurrency(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	_, err := svc.CreateCart(context.Background(), "cust-1", "bad")
	if err == nil {
		t.Fatal("expected error for invalid currency")
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Errorf("expected validation error, got: %v", err)
	}
}

func TestService_GetCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	c, _ := svc.CreateCart(context.Background(), "cust-1", "EUR")
	got, err := svc.GetCart(context.Background(), c.ID, "cust-1")
	if err != nil {
		t.Fatalf("GetCart: %v", err)
	}
	if got.ID != c.ID {
		t.Errorf("ID = %q, want %q", got.ID, c.ID)
	}
}

func TestService_GetCart_ForbiddenForOtherCustomer(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	c, _ := svc.CreateCart(context.Background(), "cust-1", "EUR")
	_, err := svc.GetCart(context.Background(), c.ID, "cust-2")
	if err == nil {
		t.Fatal("expected error")
	}
	if !apperror.Is(err, apperror.CodeForbidden) {
		t.Errorf("expected forbidden, got: %v", err)
	}
}

func TestService_GetCart_NotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	_, err := svc.GetCart(context.Background(), "no-such-id", "cust-1")
	if err == nil {
		t.Fatal("expected error")
	}
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("expected not_found, got: %v", err)
	}
}

func TestService_AddItem(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500) // 15.00 EUR
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	got, err := svc.AddItem(ctx, c.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{})
	if err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(got.Items))
	}
	if got.Items[0].VariantID != "var-1" {
		t.Errorf("VariantID = %q, want var-1", got.Items[0].VariantID)
	}
	if got.Items[0].Quantity != 2 {
		t.Errorf("Quantity = %d, want 2", got.Items[0].Quantity)
	}
	if got.Items[0].UnitPrice.Amount() != 1500 {
		t.Errorf("UnitPrice = %d, want 1500", got.Items[0].UnitPrice.Amount())
	}
}

func TestService_AddItem_CartNotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	_, err := svc.AddItem(context.Background(), "no-cart", "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("expected not_found, got: %v", err)
	}
}

func TestService_AddItem_NoPriceForVariant(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	_, err := svc.AddItem(ctx, c.ID, "cust-1", "var-no-price", 1, cartApp.AddItemOptions{})
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("expected validation error, got: %v", err)
	}
	if appErr.Message == "bundle cannot be reserved" {
		t.Fatalf("message = %q, want a product-neutral missing-price message", appErr.Message)
	}
	if strings.Contains(appErr.Message, "var-no-price") {
		t.Fatalf("message = %q, want no variant id", appErr.Message)
	}
	if appErr.Message != appPricing.PriceNotAvailableMessage {
		t.Fatalf("message = %q, want %q", appErr.Message, appPricing.PriceNotAvailableMessage)
	}
}

func TestService_AddItem_MergesQuantity(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{})
	got, err := svc.AddItem(ctx, c.ID, "cust-1", "var-1", 3, cartApp.AddItemOptions{})
	if err != nil {
		t.Fatalf("AddItem merge: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("len(Items) = %d, want 1", len(got.Items))
	}
	if got.Items[0].Quantity != 5 {
		t.Errorf("Quantity = %d, want 5 (2+3)", got.Items[0].Quantity)
	}
}

func TestService_UpdateItemQuantity(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{})

	got, err := svc.UpdateItemQuantity(ctx, c.ID, "cust-1", "var-1", 5)
	if err != nil {
		t.Fatalf("UpdateItemQuantity: %v", err)
	}
	if got.Items[0].Quantity != 5 {
		t.Errorf("Quantity = %d, want 5", got.Items[0].Quantity)
	}
}

func TestService_UpdateItemQuantity_CartNotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	_, err := svc.UpdateItemQuantity(context.Background(), "no-cart", "cust-1", "var-1", 1)
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("expected not_found, got: %v", err)
	}
}

func TestService_UpdateItemQuantity_ItemNotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	_, err := svc.UpdateItemQuantity(ctx, c.ID, "cust-1", "var-1", 1)
	if err == nil {
		t.Fatal("expected error for non-existent item")
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Errorf("expected validation error, got: %v", err)
	}
}

func TestService_RemoveItem(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})

	got, err := svc.RemoveItem(ctx, c.ID, "cust-1", "var-1")
	if err != nil {
		t.Fatalf("RemoveItem: %v", err)
	}
	if len(got.Items) != 0 {
		t.Errorf("len(Items) = %d, want 0", len(got.Items))
	}
}

func TestService_RemoveItem_CartNotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	_, err := svc.RemoveItem(context.Background(), "no-cart", "cust-1", "var-1")
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("expected not_found, got: %v", err)
	}
}

func TestService_RemoveItem_ItemNotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	_, err := svc.RemoveItem(ctx, c.ID, "cust-1", "var-x")
	if err == nil {
		t.Fatal("expected error for non-existent item")
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Errorf("expected validation error, got: %v", err)
	}
}

func TestService_GetActiveCartByCustomer(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	c.SetCustomerID("cust-1")
	carts.Save(ctx, c)

	got, err := svc.GetActiveCartByCustomer(ctx, "cust-1")
	if err != nil {
		t.Fatalf("GetActiveCartByCustomer: %v", err)
	}
	if got.ID != c.ID {
		t.Errorf("ID = %q, want %q", got.ID, c.ID)
	}
}

func TestService_ClaimGuestCart_AssignsGuestCartToCustomer(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	guestCart, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := svc.AddItem(ctx, guestCart.ID, "", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}

	claimed, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestCart: %v", err)
	}
	if claimed == nil {
		t.Fatal("ClaimGuestCart() returned nil")
	}
	if claimed.ID != guestCart.ID {
		t.Fatalf("claimed cart id = %q, want %q", claimed.ID, guestCart.ID)
	}
	if claimed.CustomerID != "cust-1" {
		t.Fatalf("claimed customer id = %q, want cust-1", claimed.CustomerID)
	}
	got, err := svc.GetActiveCartByCustomer(ctx, "cust-1")
	if err != nil {
		t.Fatalf("GetActiveCartByCustomer: %v", err)
	}
	if got.ID != guestCart.ID {
		t.Fatalf("active cart id = %q, want %q", got.ID, guestCart.ID)
	}
	if got.TotalQuantity() != 2 {
		t.Fatalf("total quantity = %d, want 2", got.TotalQuantity())
	}
}

func TestService_ClaimGuestCart_MergesIntoExistingCustomerCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	prices.set("var-2", "EUR", 2500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	customerCart, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart customer: %v", err)
	}
	if _, err := svc.AddItem(ctx, customerCart.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem customer: %v", err)
	}

	guestCart, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := svc.AddItem(ctx, guestCart.ID, "", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest var-1: %v", err)
	}
	if _, err := svc.AddItem(ctx, guestCart.ID, "", "var-2", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest var-2: %v", err)
	}

	merged, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestCart: %v", err)
	}
	if merged == nil {
		t.Fatal("ClaimGuestCart() returned nil")
	}
	if merged.ID != customerCart.ID {
		t.Fatalf("merged cart id = %q, want %q", merged.ID, customerCart.ID)
	}
	if len(merged.Items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(merged.Items))
	}
	quantities := map[string]int{}
	for _, item := range merged.Items {
		quantities[item.VariantID] = item.Quantity
	}
	if quantities["var-1"] != 3 {
		t.Fatalf("var-1 quantity = %d, want 3", quantities["var-1"])
	}
	if quantities["var-2"] != 1 {
		t.Fatalf("var-2 quantity = %d, want 1", quantities["var-2"])
	}
	deletedGuest, err := svc.GetCart(ctx, guestCart.ID, "")
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("GetCart(guest) error = %v, want not_found", err)
	}
	if deletedGuest != nil {
		t.Fatal("expected guest cart to be deleted after merge")
	}
}

func TestService_ClaimGuestCart_ForeignOwnedGuestCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	foreignCart, err := svc.CreateCart(ctx, "cust-2", "EUR")
	if err != nil {
		t.Fatalf("CreateCart foreign: %v", err)
	}

	claimed, err := svc.ClaimGuestCart(ctx, foreignCart.ID, "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestCart: %v", err)
	}
	if claimed != nil {
		t.Fatalf("ClaimGuestCart() = %#v, want nil", claimed)
	}
}

func TestService_ClaimGuestCart_EmptyGuestID(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	claimed, err := svc.ClaimGuestCart(context.Background(), "", "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestCart: %v", err)
	}
	if claimed != nil {
		t.Fatalf("ClaimGuestCart() = %#v, want nil", claimed)
	}
}

func TestService_ClaimGuestCart_EmptyCustomerID(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	claimed, err := svc.ClaimGuestCart(context.Background(), id.New(), "")
	if claimed != nil {
		t.Fatalf("ClaimGuestCart() = %#v, want nil", claimed)
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("ClaimGuestCart error = %v, want validation", err)
	}
}

func TestService_ClaimGuestCart_CurrencyMismatch_NonEmptyCustomerCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-usd", "USD", 1500)
	prices.set("var-eur", "EUR", 2500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	customerCart, err := svc.CreateCart(ctx, "cust-1", "USD")
	if err != nil {
		t.Fatalf("CreateCart customer: %v", err)
	}
	if _, err := svc.AddItem(ctx, customerCart.ID, "cust-1", "var-usd", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem customer: %v", err)
	}
	guestCart, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := svc.AddItem(ctx, guestCart.ID, "", "var-eur", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}

	claimed, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1")
	if claimed != nil {
		t.Fatalf("ClaimGuestCart() = %#v, want nil", claimed)
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("ClaimGuestCart error = %v, want validation", err)
	}
}

func TestService_ClaimGuestCart_CurrencyMismatch_EmptyCustomerCart(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-eur", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	customerCart, err := svc.CreateCart(ctx, "cust-1", "USD")
	if err != nil {
		t.Fatalf("CreateCart customer: %v", err)
	}
	guestCart, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	if _, err := svc.AddItem(ctx, guestCart.ID, "", "var-eur", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}

	claimed, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1")
	if err != nil {
		t.Fatalf("ClaimGuestCart: %v", err)
	}
	if claimed == nil || claimed.ID != guestCart.ID {
		t.Fatalf("claimed cart = %#v, want guest cart %q", claimed, guestCart.ID)
	}
	if _, err := svc.GetCart(ctx, customerCart.ID, "cust-1"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("GetCart(old customer cart) error = %v, want not_found", err)
	}
}

func TestService_ClaimGuestCart_CouponCarryOver(t *testing.T) {
	newCouponAwareService := func() (*cartApp.Service, *stubCartRepo, *stubPriceRepo) {
		carts := newStubCartRepo()
		prices := newStubPriceRepo()
		prices.set("var-1", "EUR", 1500)
		promoID := id.New()
		promos := &stubPromotionRepo{promotions: map[string]*promotion.Promotion{
			promoID: {ID: promoID, Type: promotion.TypeCatalog, Active: true, CouponBound: true},
		}}
		coupons := &stubCouponRepo{coupons: map[string]*promotion.Coupon{
			"WELCOME-10": {ID: id.New(), Code: "WELCOME-10", PromotionID: promoID, Active: true},
		}}
		return cartApp.NewService(carts, prices, promos, coupons, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil), carts, prices
	}

	t.Run("copies guest coupon when target has none", func(t *testing.T) {
		svc, carts, _ := newCouponAwareService()
		ctx := context.Background()
		if _, err := svc.CreateCart(ctx, "cust-1", "EUR"); err != nil {
			t.Fatalf("CreateCart customer: %v", err)
		}
		guestCart, err := svc.CreateCart(ctx, "", "EUR")
		if err != nil {
			t.Fatalf("CreateCart guest: %v", err)
		}
		guestCart, err = svc.AddItem(ctx, guestCart.ID, "", "var-1", 1, cartApp.AddItemOptions{})
		if err != nil {
			t.Fatalf("AddItem guest: %v", err)
		}
		if err := guestCart.ApplyCoupon("WELCOME-10"); err != nil {
			t.Fatalf("ApplyCoupon guest: %v", err)
		}
		if err := carts.Save(ctx, guestCart); err != nil {
			t.Fatalf("Save guest cart: %v", err)
		}

		if _, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1"); err != nil {
			t.Fatalf("ClaimGuestCart: %v", err)
		}
		merged, err := svc.GetActiveCartByCustomer(ctx, "cust-1")
		if err != nil {
			t.Fatalf("GetActiveCartByCustomer: %v", err)
		}
		if merged.CouponCode != "WELCOME-10" {
			t.Fatalf("CouponCode = %q, want WELCOME-10", merged.CouponCode)
		}
	})

	t.Run("does not overwrite existing customer coupon", func(t *testing.T) {
		svc, carts, _ := newCouponAwareService()
		ctx := context.Background()
		customerCart, err := svc.CreateCart(ctx, "cust-1", "EUR")
		if err != nil {
			t.Fatalf("CreateCart customer: %v", err)
		}
		customerCart.CouponCode = "KEEP-ME"
		if err := carts.Save(ctx, customerCart); err != nil {
			t.Fatalf("Save customer cart: %v", err)
		}
		guestCart, err := svc.CreateCart(ctx, "", "EUR")
		if err != nil {
			t.Fatalf("CreateCart guest: %v", err)
		}
		guestCart, err = svc.AddItem(ctx, guestCart.ID, "", "var-1", 1, cartApp.AddItemOptions{})
		if err != nil {
			t.Fatalf("AddItem guest: %v", err)
		}
		guestCart.CouponCode = "WELCOME-10"
		if err := carts.Save(ctx, guestCart); err != nil {
			t.Fatalf("Save guest cart: %v", err)
		}

		if _, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1"); err != nil {
			t.Fatalf("ClaimGuestCart: %v", err)
		}
		merged, err := svc.GetActiveCartByCustomer(ctx, "cust-1")
		if err != nil {
			t.Fatalf("GetActiveCartByCustomer: %v", err)
		}
		if merged.CouponCode != "KEEP-ME" {
			t.Fatalf("CouponCode = %q, want KEEP-ME", merged.CouponCode)
		}
	})
}

func TestService_ClaimGuestCart_DeleteFailsAfterSave_RetryDoesNotDoubleQuantities(t *testing.T) {
	inner := newStubCartRepo()
	carts := &deleteFailCartRepo{stubCartRepo: inner, deleteErr: errors.New("delete failed"), failDeleteCount: 1}
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	customerCart, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart customer: %v", err)
	}
	if _, err := svc.AddItem(ctx, customerCart.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem customer: %v", err)
	}
	guestCart, err := svc.CreateCart(ctx, "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart guest: %v", err)
	}
	guestCart, err = svc.AddItem(ctx, guestCart.ID, "", "var-1", 2, cartApp.AddItemOptions{})
	if err != nil {
		t.Fatalf("AddItem guest: %v", err)
	}

	if _, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1"); err == nil {
		t.Fatal("expected delete failure on first claim")
	}
	retried, err := svc.ClaimGuestCart(ctx, guestCart.ID, "cust-1")
	if err != nil {
		t.Fatalf("retry ClaimGuestCart: %v", err)
	}
	if retried == nil {
		t.Fatal("retry ClaimGuestCart() returned nil")
	}
	if retried.TotalQuantity() != 3 {
		t.Fatalf("total quantity after retry = %d, want 3", retried.TotalQuantity())
	}
	if retried.MergedGuestID != guestCart.ID {
		t.Fatalf("MergedGuestID = %q, want %q", retried.MergedGuestID, guestCart.ID)
	}
	if _, err := svc.GetCart(ctx, guestCart.ID, ""); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("GetCart(guest) after retry error = %v, want not_found", err)
	}
	if g, _ := carts.FindByID(ctx, guestCart.ID); g != nil {
		t.Fatal("expected guest cart deleted after successful merge retry")
	}
}

func TestService_GetActiveCartByCustomer_NotFound(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)

	_, err := svc.GetActiveCartByCustomer(context.Background(), "no-customer")
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("expected not_found, got: %v", err)
	}
}

func TestService_RecalculateUpdatesPrices(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	prices.set("var-2", "EUR", 2500)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	got, _ := svc.AddItem(ctx, c.ID, "cust-1", "var-2", 3, cartApp.AddItemOptions{})

	// Verify prices were set by the pipeline.
	if got.Items[0].UnitPrice.Amount() != 1000 {
		t.Errorf("Items[0].UnitPrice = %d, want 1000", got.Items[0].UnitPrice.Amount())
	}
	if got.Items[1].UnitPrice.Amount() != 2500 {
		t.Errorf("Items[1].UnitPrice = %d, want 2500", got.Items[1].UnitPrice.Amount())
	}
}

func TestService_AddItem_UsesStoreTaxDefaults(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	taxRates := &stubTaxRateRepo{rates: map[string]*tax.TaxRate{
		"DE:standard:": {ID: "rate-1", Country: "DE", Class: "standard", Rate: 1900},
	}}
	sawTaxDefaults := false
	sawTaxAdjustment := false
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-defaults", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			country, _ := pctx.Meta["tax_country"].(string)
			if country != "DE" {
				return fmt.Errorf("tax_country = %q, want DE", country)
			}
			mode, _ := pctx.Meta["tax_mode"].(string)
			if mode != string(tax.ModeExclusive) {
				return fmt.Errorf("tax_mode = %q, want %q", mode, tax.ModeExclusive)
			}
			sawTaxDefaults = true
			return nil
		}},
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(taxRates, "standard")),
		probeStep{name: "assert-tax-applied", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			if len(pctx.Items) != 1 {
				return fmt.Errorf("items = %d, want 1", len(pctx.Items))
			}
			if len(pctx.Items[0].Adjustments) != 1 {
				return fmt.Errorf("tax adjustments = %d, want 1", len(pctx.Items[0].Adjustments))
			}
			adj := pctx.Items[0].Adjustments[0]
			if adj.Type != pricing.AdjustmentTax {
				return fmt.Errorf("adjustment type = %q, want %q", adj.Type, pricing.AdjustmentTax)
			}
			if adj.Code != "tax.DE.standard" {
				return fmt.Errorf("adjustment code = %q, want tax.DE.standard", adj.Code)
			}
			if adj.Amount.Amount() != 190 {
				return fmt.Errorf("adjustment amount = %d, want 190", adj.Amount.Amount())
			}
			sawTaxAdjustment = true
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}

	got, err := svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	if err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(got.Items))
	}
	if got.Items[0].UnitPrice.Amount() != 1000 {
		t.Fatalf("UnitPrice = %d, want 1000", got.Items[0].UnitPrice.Amount())
	}
	if !sawTaxDefaults {
		t.Fatal("expected pricing pipeline to receive store tax defaults")
	}
	if !sawTaxAdjustment {
		t.Fatal("expected tax step to add a tax adjustment")
	}
}

func TestService_AddItem_SetsTaxClassesByProductType(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v-simple", "EUR", 1000)
	prices.set("v-virtual", "EUR", 1000)
	prices.set("v-downloadable", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v-simple":       {ID: "v-simple", ProductID: "prod-simple"},
		"v-virtual":      {ID: "v-virtual", ProductID: "prod-virtual"},
		"v-downloadable": {ID: "v-downloadable", ProductID: "prod-downloadable"},
	}}
	pr := mapProductRepo{products: map[string]*catalog.Product{
		"prod-simple":       {ID: "prod-simple", Status: catalog.StatusActive, Type: catalog.TypeSimple},
		"prod-virtual":      {ID: "prod-virtual", Status: catalog.StatusActive, Type: catalog.TypeVirtual},
		"prod-downloadable": {ID: "prod-downloadable", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			if classes == nil {
				return fmt.Errorf("tax_classes missing")
			}
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	for _, vid := range []string{"v-simple", "v-virtual", "v-downloadable"} {
		if _, err := svc.AddItem(ctx, c.ID, "cust-1", vid, 1, cartApp.AddItemOptions{}); err != nil {
			t.Fatalf("AddItem(%s): %v", vid, err)
		}
	}
	want := map[string]string{
		"v-simple":       "standard",
		"v-virtual":      "standard",
		"v-downloadable": "digital",
	}
	for vid, class := range want {
		if got := saw[vid]; got != class {
			t.Errorf("tax_classes[%q] = %q, want %q (last recalculate snapshot)", vid, got, class)
		}
	}
}

type cartTaxClassConfig map[string]interface{}

func (m cartTaxClassConfig) Get(_ context.Context, key string) (interface{}, error) {
	return m[key], nil
}

// PR-1913c: cart pricing uses the store's default tax class for standard lines.
func TestService_AddItem_UsesStoreDefaultTaxClass(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v-simple", "EUR", 1000)
	prices.set("v-downloadable", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v-simple":       {ID: "v-simple", ProductID: "prod-simple"},
		"v-downloadable": {ID: "v-downloadable", ProductID: "prod-downloadable"},
	}}
	pr := mapProductRepo{products: map[string]*catalog.Product{
		"prod-simple":       {ID: "prod-simple", Status: catalog.StatusActive, Type: catalog.TypeSimple},
		"prod-downloadable": {ID: "prod-downloadable", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1}).
		WithTaxConfig(cartTaxClassConfig{"tax.default_class": "reduced"})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "PL"})
	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	for _, vid := range []string{"v-simple", "v-downloadable"} {
		if _, err := svc.AddItem(ctx, c.ID, "cust-1", vid, 1, cartApp.AddItemOptions{}); err != nil {
			t.Fatalf("AddItem(%s): %v", vid, err)
		}
	}
	if saw["v-simple"] != "reduced" || saw["v-downloadable"] != "digital" {
		t.Fatalf("tax_classes = %v, want simple=reduced, downloadable=digital", saw)
	}
}

// PR-1913e: a product's own class reaches pricing before the store default.
func TestService_AddItem_UsesProductTaxClass(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v-book", "EUR", 1000)
	prices.set("v-pen", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v-book": {ID: "v-book", ProductID: "prod-book"},
		"v-pen":  {ID: "v-pen", ProductID: "prod-pen"},
	}}
	pr := mapProductRepo{products: map[string]*catalog.Product{
		"prod-book": {ID: "prod-book", Status: catalog.StatusActive, Type: catalog.TypeSimple, TaxClass: "reduced"},
		"prod-pen":  {ID: "prod-pen", Status: catalog.StatusActive, Type: catalog.TypeSimple},
	}}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithTaxConfig(cartTaxClassConfig{"tax.default_class": "zero"})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "PL"})
	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	for _, vid := range []string{"v-book", "v-pen"} {
		if _, err := svc.AddItem(ctx, c.ID, "cust-1", vid, 1, cartApp.AddItemOptions{}); err != nil {
			t.Fatalf("AddItem(%s): %v", vid, err)
		}
	}
	if saw["v-book"] != "reduced" || saw["v-pen"] != "zero" {
		t.Fatalf("tax_classes = %v, want book=reduced, pen=zero (store default)", saw)
	}
}

func TestService_AddItem_DownloadableBundleUsesDigitalTaxClass(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v-kit", "EUR", 1000)
	prices.set("v-mixed", "EUR", 1000)
	prices.set("v-exploded", "EUR", 1000)
	prices.set("v-exploded-mixed", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit":            {ID: "v-kit", ProductID: "kit"},
		"v-mixed":          {ID: "v-mixed", ProductID: "mixed"},
		"v-exploded":       {ID: "v-exploded", ProductID: "exploded"},
		"v-exploded-mixed": {ID: "v-exploded-mixed", ProductID: "exploded-mixed"},
	}}
	pr := mapProductRepo{products: map[string]*catalog.Product{
		"kit":            {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"mixed":          {ID: "mixed", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"exploded":       {ID: "exploded", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
		"exploded-mixed": {ID: "exploded-mixed", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
		"file":           {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
		"shirt":          {ID: "shirt", Status: catalog.StatusActive, Type: catalog.TypeSimple},
	}}
	file, err := catalog.NewBundleComponent("kit", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	shirtOptional, err := catalog.NewBundleComponent("kit", "shirt", 1)
	if err != nil {
		t.Fatal(err)
	}
	shirtOptional.Required = false
	mixedFile, err := catalog.NewBundleComponent("mixed", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	mixedShirt, err := catalog.NewBundleComponent("mixed", "shirt", 1)
	if err != nil {
		t.Fatal(err)
	}
	explodedFile, err := catalog.NewBundleComponent("exploded", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	explodedMixedFile, err := catalog.NewBundleComponent("exploded-mixed", "file", 1)
	if err != nil {
		t.Fatal(err)
	}
	explodedMixedShirt, err := catalog.NewBundleComponent("exploded-mixed", "shirt", 1)
	if err != nil {
		t.Fatal(err)
	}
	components := taxClassComponents{*file, *shirtOptional, *mixedFile, *mixedShirt, *explodedFile, *explodedMixedFile, *explodedMixedShirt}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, components, cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	for _, vid := range []string{"v-kit", "v-mixed", "v-exploded", "v-exploded-mixed"} {
		if _, err := svc.AddItem(ctx, c.ID, "cust-1", vid, 1, cartApp.AddItemOptions{}); err != nil {
			t.Fatalf("AddItem(%s): %v", vid, err)
		}
	}
	want := map[string]string{
		"v-kit":            tax.TaxClassDigital,
		"v-mixed":          tax.TaxClassStandard,
		"v-exploded":       tax.TaxClassDigital,
		"v-exploded-mixed": tax.TaxClassStandard,
	}
	for vid, class := range want {
		if got := saw[vid]; got != class {
			t.Errorf("tax_classes[%q] = %q, want %q", vid, got, class)
		}
	}
}

func TestService_AddItem_MissingBundleComponentDoesNotUseStandard(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v-kit", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": {ID: "v-kit", ProductID: "kit"},
	}}
	pr := mapProductRepo{products: map[string]*catalog.Product{
		"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
	}}
	comp, err := catalog.NewBundleComponent("kit", "gone", 1)
	if err != nil {
		t.Fatal(err)
	}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, taxClassComponents{*comp}, cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})
	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.AddItem(ctx, c.ID, "cust-1", "v-kit", 1, cartApp.AddItemOptions{})
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("AddItem = %v", err)
	}
	if saw["v-kit"] == tax.TaxClassStandard {
		t.Fatal("missing component was taxed as standard")
	}
}

func TestService_AddItem_ExplodedMissingBundleComponentDoesNotUseStandard(t *testing.T) {
	err, saw := addKitForTaxClass(t, map[string]*catalog.Product{
		"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle, ExplodeOrderLines: true},
	}, taxClassComponents{*mustBundleComponent(t, "kit", "gone", true)}, false)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("AddItem = %v", err)
	}
	if saw["v-kit"] == tax.TaxClassStandard {
		t.Fatal("exploded missing component was taxed as standard")
	}
}

func TestService_AddItem_InactiveBundleComponentDoesNotUseStandard(t *testing.T) {
	err, saw := addKitForTaxClass(t, map[string]*catalog.Product{
		"kit":  {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"file": {ID: "file", Status: catalog.StatusDraft, Type: catalog.TypeDownloadable},
	}, taxClassComponents{*mustBundleComponent(t, "kit", "file", true)}, true)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "is not active") {
		t.Fatalf("AddItem = %v", err)
	}
	if saw["v-kit"] == tax.TaxClassStandard {
		t.Fatal("inactive component was taxed as standard")
	}
}

func TestService_AddItem_NestedBundleComponentDoesNotUseStandard(t *testing.T) {
	err, saw := addKitForTaxClass(t, map[string]*catalog.Product{
		"kit":   {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"child": {ID: "child", Status: catalog.StatusActive, Type: catalog.TypeBundle},
	}, taxClassComponents{*mustBundleComponent(t, "kit", "child", true)}, false)
	if !apperror.Is(err, apperror.CodeValidation) || !errors.Is(err, catalog.ErrBundleTaxTypeNotLeaf) {
		t.Fatalf("AddItem = %v", err)
	}
	if saw["v-kit"] == tax.TaxClassStandard {
		t.Fatal("nested bundle was taxed as standard")
	}
}

func TestService_AddItem_OnlyOptionalDownloadableDoesNotUseStandard(t *testing.T) {
	err, saw := addKitForTaxClass(t, map[string]*catalog.Product{
		"kit":  {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"file": {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}, taxClassComponents{*mustBundleComponent(t, "kit", "file", false)}, true)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "optional downloadable") {
		t.Fatalf("AddItem = %v", err)
	}
	if saw["v-kit"] == tax.TaxClassStandard {
		t.Fatal("optional downloadable kit was taxed as standard")
	}
}

func TestService_AddItem_MissingOptionalComponentDoesNotUseStandard(t *testing.T) {
	err, saw := addKitForTaxClass(t, map[string]*catalog.Product{
		"kit": {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
	}, taxClassComponents{*mustBundleComponent(t, "kit", "gone", false)}, false)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("AddItem = %v", err)
	}
	if saw["v-kit"] == tax.TaxClassStandard {
		t.Fatal("missing optional component was taxed as standard")
	}
}

func TestService_AddItem_BundleComponentListOnce(t *testing.T) {
	components := &countingTaxComponents{rows: taxClassComponents{
		*mustBundleComponent(t, "kit", "file", true),
	}}
	err, saw := addKitForTaxClass(t, map[string]*catalog.Product{
		"kit":  {ID: "kit", Status: catalog.StatusActive, Type: catalog.TypeBundle},
		"file": {ID: "file", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}, components, true)
	if err != nil {
		t.Fatal(err)
	}
	if saw["v-kit"] != tax.TaxClassDigital {
		t.Fatalf("tax class = %q", saw["v-kit"])
	}
	if components.n != 1 {
		t.Fatalf("ListByBundleID calls = %d, want 1", components.n)
	}
}

func addKitForTaxClass(t *testing.T, products map[string]*catalog.Product, components catalog.BundleComponentRepository, withFiles bool) (error, map[string]string) {
	t.Helper()
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v-kit", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v-kit": {ID: "v-kit", ProductID: "kit"},
	}}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, mapProductRepo{products: products}, components, cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil)
	if withFiles {
		svc = svc.WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	}
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})
	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.AddItem(ctx, c.ID, "cust-1", "v-kit", 1, cartApp.AddItemOptions{})
	return err, saw
}

func mustBundleComponent(t *testing.T, bundleID, componentID string, required bool) *catalog.BundleComponent {
	t.Helper()
	component, err := catalog.NewBundleComponent(bundleID, componentID, 1)
	if err != nil {
		t.Fatal(err)
	}
	component.Required = required
	return component
}

type countingTaxComponents struct {
	rows taxClassComponents
	n    int
}

func (c *countingTaxComponents) ListByBundleID(ctx context.Context, bundleProductID string) ([]catalog.BundleComponent, error) {
	c.n++
	return c.rows.ListByBundleID(ctx, bundleProductID)
}
func (c *countingTaxComponents) CountByBundleID(ctx context.Context, bundleProductID string) (int, error) {
	return c.rows.CountByBundleID(ctx, bundleProductID)
}
func (c *countingTaxComponents) CountByComponentID(ctx context.Context, componentProductID string) (int, error) {
	return c.rows.CountByComponentID(ctx, componentProductID)
}
func (c *countingTaxComponents) Upsert(ctx context.Context, component *catalog.BundleComponent) error {
	return c.rows.Upsert(ctx, component)
}
func (c *countingTaxComponents) Remove(ctx context.Context, bundleProductID, componentProductID string) error {
	return c.rows.Remove(ctx, bundleProductID, componentProductID)
}

type taxClassComponents []catalog.BundleComponent

func (c taxClassComponents) ListByBundleID(_ context.Context, bundleProductID string) ([]catalog.BundleComponent, error) {
	out := make([]catalog.BundleComponent, 0)
	for _, row := range c {
		if row.BundleProductID == bundleProductID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (taxClassComponents) CountByBundleID(context.Context, string) (int, error) { return 0, nil }
func (taxClassComponents) CountByComponentID(context.Context, string) (int, error) {
	return 0, nil
}
func (taxClassComponents) Upsert(context.Context, *catalog.BundleComponent) error { return nil }
func (taxClassComponents) Remove(context.Context, string, string) error           { return nil }

func TestService_AddItem_PreservesExistingTaxClassKeys(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("v1", "EUR", 1000)
	prices.set("v2", "EUR", 1000)
	vr := mapVariantRepo{variants: map[string]*catalog.Variant{
		"v1": {ID: "v1", ProductID: "prod-1"},
		"v2": {ID: "v2", ProductID: "prod-2"},
	}}
	pr := mapProductRepo{products: map[string]*catalog.Product{
		"prod-1": {ID: "prod-1", Status: catalog.StatusActive, Type: catalog.TypeSimple},
		"prod-2": {ID: "prod-2", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}
	reg := hooks.NewRegistry(nil)
	if err := reg.Register(hooks.HookCartRecalculateBefore, 100, "plugin.test", func(ctx *hooks.Context) error {
		raw, _ := ctx.Get("pricing_meta")
		meta := raw.(map[string]interface{})
		meta["tax_classes"] = map[string]string{"v1": tax.TaxClassReduced}
		return nil
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, reg).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := svc.AddItem(ctx, c.ID, "cust-1", "v1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem v1: %v", err)
	}
	if _, err := svc.AddItem(ctx, c.ID, "cust-1", "v2", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem v2: %v", err)
	}
	if saw["v1"] != tax.TaxClassReduced {
		t.Errorf("v1 = %q, want reduced (hook override preserved)", saw["v1"])
	}
	if saw["v2"] != tax.TaxClassDigital {
		t.Errorf("v2 = %q, want digital (filled for missing)", saw["v2"])
	}
}

// TestService_Recalculate_TaxClassesBatchLoadsCatalog proves ensureTaxClasses
// uses FindByIDs / ListByIDs once each instead of FindByID per line/product
// when the repositories expose those batch methods (postgres).
func TestService_Recalculate_TaxClassesBatchLoadsCatalog(t *testing.T) {
	const n = 8
	variants := make(map[string]*catalog.Variant, n)
	products := make(map[string]*catalog.Product, n)
	prices := newStubPriceRepo()
	unit := shared.MustNewMoney(1000, "EUR")
	items := make([]domainCart.Item, 0, n)
	for i := 0; i < n; i++ {
		vid := fmt.Sprintf("v-%d", i)
		pid := fmt.Sprintf("prod-%d", i)
		variants[vid] = &catalog.Variant{ID: vid, ProductID: pid}
		products[pid] = &catalog.Product{ID: pid, Status: catalog.StatusActive, Type: catalog.TypeDownloadable}
		prices.set(vid, "EUR", 1000)
		items = append(items, domainCart.Item{VariantID: vid, Quantity: 1, UnitPrice: unit})
	}
	vr := &countingBatchVariants{mapVariantRepo: mapVariantRepo{variants: variants}}
	pr := &countingBatchProducts{mapProductRepo: mapProductRepo{products: products}}
	saw := map[string]string{}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		probeStep{name: "assert-tax-classes", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
			classes, _ := pctx.Meta["tax_classes"].(map[string]string)
			for k, v := range classes {
				saw[k] = v
			}
			return nil
		}},
		pricing.NewFinalizeStep(),
	)
	carts := newStubCartRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	stored := carts.carts[c.ID]
	stored.Items = items

	vr.findByIDCalls = 0
	vr.findByIDsCalls = 0
	pr.findByIDCalls = 0
	pr.listByIDsCalls = 0

	// RemoveCoupon with no code still recalculates — no purchasability FindByID.
	if _, err := svc.RemoveCoupon(ctx, c.ID, "cust-1"); err != nil {
		t.Fatalf("RemoveCoupon (recalculate): %v", err)
	}
	if vr.findByIDsCalls != 1 {
		t.Fatalf("variant FindByIDs calls = %d, want 1", vr.findByIDsCalls)
	}
	if pr.listByIDsCalls != 1 {
		t.Fatalf("product ListByIDs calls = %d, want 1", pr.listByIDsCalls)
	}
	if vr.findByIDCalls != 0 {
		t.Fatalf("variant FindByID calls = %d, want 0 (batch path)", vr.findByIDCalls)
	}
	if pr.findByIDCalls != 0 {
		t.Fatalf("product FindByID calls = %d, want 0 (batch path)", pr.findByIDCalls)
	}
	for i := 0; i < n; i++ {
		vid := fmt.Sprintf("v-%d", i)
		if got := saw[vid]; got != tax.TaxClassDigital {
			t.Errorf("tax_classes[%q] = %q, want digital", vid, got)
		}
	}
}

func TestService_Recalculate_TaxClassesRejectsSkippedVariantID(t *testing.T) {
	prices := newStubPriceRepo()
	prices.set("v-ok", "EUR", 1000)
	prices.set("bad", "EUR", 1000)
	unit := shared.MustNewMoney(1000, "EUR")
	vr := &countingBatchVariants{
		mapVariantRepo: mapVariantRepo{variants: map[string]*catalog.Variant{
			"v-ok": {ID: "v-ok", ProductID: "p-ok"},
		}},
		batchErr:    apperror.Validation("invalid variant id"),
		findByIDErr: map[string]error{"bad": apperror.Validation("invalid variant id")},
	}
	pr := &countingBatchProducts{mapProductRepo: mapProductRepo{products: map[string]*catalog.Product{
		"p-ok": {ID: "p-ok", Status: catalog.StatusActive, Type: catalog.TypeDownloadable},
	}}}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		pricing.NewFinalizeStep(),
	)
	carts := newStubCartRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	carts.carts[c.ID].Items = []domainCart.Item{
		{VariantID: "v-ok", Quantity: 1, UnitPrice: unit},
		{VariantID: "bad", Quantity: 1, UnitPrice: unit},
	}

	_, err = svc.RemoveCoupon(ctx, c.ID, "cust-1")
	if err == nil {
		t.Fatal("expected error when a line variant id is invalid/skipped")
	}
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err = %v, want CodeValidation", err)
	}
	if !strings.Contains(err.Error(), "bad") {
		t.Fatalf("err = %v, want mention of bad variant id", err)
	}
}

func TestService_Recalculate_TaxClassesRejectsOverMaxLookupIDs(t *testing.T) {
	n := catalog.MaxLookupIDs + 1
	variants := make(map[string]*catalog.Variant, n)
	products := make(map[string]*catalog.Product, n)
	prices := newStubPriceRepo()
	unit := shared.MustNewMoney(1000, "EUR")
	items := make([]domainCart.Item, 0, n)
	for i := 0; i < n; i++ {
		vid := fmt.Sprintf("v-%d", i)
		pid := fmt.Sprintf("prod-%d", i)
		variants[vid] = &catalog.Variant{ID: vid, ProductID: pid}
		typ := catalog.TypeSimple
		if i == n-1 {
			typ = catalog.TypeDownloadable
		}
		products[pid] = &catalog.Product{ID: pid, Status: catalog.StatusActive, Type: typ}
		prices.set(vid, "EUR", 1000)
		items = append(items, domainCart.Item{VariantID: vid, Quantity: 1, UnitPrice: unit})
	}
	vr := &countingBatchVariants{mapVariantRepo: mapVariantRepo{variants: variants}}
	pr := &countingBatchProducts{mapProductRepo: mapProductRepo{products: products}}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		pricing.NewFinalizeStep(),
	)
	carts := newStubCartRepo()
	svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil).
		WithDownloadableFiles(stubDownloadableFileCount{n: 1})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "DE"})

	c, err := svc.CreateCart(ctx, "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	carts.carts[c.ID].Items = items

	_, err = svc.RemoveCoupon(ctx, c.ID, "cust-1")
	if err == nil {
		t.Fatal("expected error when cart lines exceed MaxLookupIDs")
	}
	if !errors.Is(err, catalog.ErrTooManyLookupIDs) && !strings.Contains(err.Error(), "at most") {
		t.Fatalf("err = %v, want ErrTooManyLookupIDs", err)
	}
}

func TestService_AddItem_WithoutStoreTaxContext_SkipsTaxStep(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	taxRates := &stubTaxRateRepo{rates: map[string]*tax.TaxRate{
		"DE:standard:": {ID: "rate-1", Country: "DE", Class: "standard", Rate: 1900},
	}}
	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		appPricing.NewTaxStep(appPricing.NewRateTableTaxCalculator(taxRates, "standard")),
		pricing.NewFinalizeStep(),
	)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil)

	c, err := svc.CreateCart(context.Background(), "cust-1", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}

	got, err := svc.AddItem(context.Background(), c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	if err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	if len(got.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(got.Items))
	}
	if got.Items[0].UnitPrice.Amount() != 1000 {
		t.Fatalf("UnitPrice = %d, want 1000", got.Items[0].UnitPrice.Amount())
	}
}

// errorCartRepo wraps a stubCartRepo and injects a Save error.
type errorCartRepo struct {
	*stubCartRepo
	saveErr error
}

func (r *errorCartRepo) Save(_ context.Context, _ *domainCart.Cart) error {
	return r.saveErr
}

func TestService_AddItem_SaveError(t *testing.T) {
	inner := newStubCartRepo()
	carts := &errorCartRepo{stubCartRepo: inner, saveErr: errors.New("db down")}
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), testBus(), nil, nil)
	ctx := context.Background()

	// Create the cart directly in the inner repo.
	c, _ := domainCart.NewCart("cart-1", "EUR")
	c.SetCustomerID("cust-1")
	inner.carts["cart-1"] = &c

	_, err := svc.AddItem(ctx, "cart-1", "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	if err == nil {
		t.Fatal("expected save error")
	}
}

// ── event emission tests ────────────────────────────────────────────────

func TestService_AddItem_EmitsEvent(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	bus := testBus()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), bus, nil, nil)
	ctx := context.Background()

	var captured event.Event
	bus.On(domainCart.EventItemAdded, func(_ context.Context, evt event.Event) error {
		captured = evt
		return nil
	})

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{})

	if captured.Name != domainCart.EventItemAdded {
		t.Fatalf("event name = %q, want %q", captured.Name, domainCart.EventItemAdded)
	}
	data, ok := captured.Data.(domainCart.ItemAddedData)
	if !ok {
		t.Fatalf("event data type = %T, want ItemAddedData", captured.Data)
	}
	if data.CartID != c.ID {
		t.Errorf("CartID = %q, want %q", data.CartID, c.ID)
	}
	if data.VariantID != "var-1" {
		t.Errorf("VariantID = %q, want var-1", data.VariantID)
	}
	if data.Quantity != 2 {
		t.Errorf("Quantity = %d, want 2", data.Quantity)
	}
}

func TestService_UpdateItemQuantity_EmitsEvent(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	bus := testBus()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), bus, nil, nil)
	ctx := context.Background()

	var captured event.Event
	bus.On(domainCart.EventItemUpdated, func(_ context.Context, evt event.Event) error {
		captured = evt
		return nil
	})

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	svc.UpdateItemQuantity(ctx, c.ID, "cust-1", "var-1", 5)

	if captured.Name != domainCart.EventItemUpdated {
		t.Fatalf("event name = %q, want %q", captured.Name, domainCart.EventItemUpdated)
	}
	data := captured.Data.(domainCart.ItemUpdatedData)
	if data.Quantity != 5 {
		t.Errorf("Quantity = %d, want 5", data.Quantity)
	}
}

func TestService_RemoveItem_EmitsEvent(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	bus := testBus()
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), bus, nil, nil)
	ctx := context.Background()

	var captured event.Event
	bus.On(domainCart.EventItemRemoved, func(_ context.Context, evt event.Event) error {
		captured = evt
		return nil
	})

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	svc.RemoveItem(ctx, c.ID, "cust-1", "var-1")

	if captured.Name != domainCart.EventItemRemoved {
		t.Fatalf("event name = %q, want %q", captured.Name, domainCart.EventItemRemoved)
	}
	data := captured.Data.(domainCart.ItemRemovedData)
	if data.CartID != c.ID {
		t.Errorf("CartID = %q, want %q", data.CartID, c.ID)
	}
	if data.VariantID != "var-1" {
		t.Errorf("VariantID = %q, want var-1", data.VariantID)
	}
}

// ── publish-error-ignored tests ─────────────────────────────────────────

func TestService_AddItem_PublishError_Ignored(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1500)
	bus := testBus()
	bus.On(domainCart.EventItemAdded, func(_ context.Context, _ event.Event) error {
		return errors.New("publish boom")
	})
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), bus, nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	got, err := svc.AddItem(ctx, c.ID, "cust-1", "var-1", 2, cartApp.AddItemOptions{})
	if err != nil {
		t.Fatalf("AddItem should succeed despite publish error: %v", err)
	}
	if len(got.Items) != 1 || got.Items[0].Quantity != 2 {
		t.Errorf("cart state incorrect after publish error")
	}
	// Verify persisted.
	persisted, _ := carts.FindByID(ctx, c.ID)
	if persisted == nil || len(persisted.Items) != 1 {
		t.Error("cart not persisted after publish error")
	}
}

func TestService_UpdateItemQuantity_PublishError_Ignored(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	bus := testBus()
	bus.On(domainCart.EventItemUpdated, func(_ context.Context, _ event.Event) error {
		return errors.New("publish boom")
	})
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), bus, nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	got, err := svc.UpdateItemQuantity(ctx, c.ID, "cust-1", "var-1", 5)
	if err != nil {
		t.Fatalf("UpdateItemQuantity should succeed despite publish error: %v", err)
	}
	if got.Items[0].Quantity != 5 {
		t.Errorf("Quantity = %d, want 5", got.Items[0].Quantity)
	}
}

func TestService_RemoveItem_PublishError_Ignored(t *testing.T) {
	carts := newStubCartRepo()
	prices := newStubPriceRepo()
	prices.set("var-1", "EUR", 1000)
	bus := testBus()
	bus.On(domainCart.EventItemRemoved, func(_ context.Context, _ event.Event) error {
		return errors.New("publish boom")
	})
	svc := cartApp.NewService(carts, prices, nil, nil, permissiveVR, permissivePR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), testPipeline(prices), testLogger(), bus, nil, nil)
	ctx := context.Background()

	c, _ := svc.CreateCart(ctx, "cust-1", "EUR")
	svc.AddItem(ctx, c.ID, "cust-1", "var-1", 1, cartApp.AddItemOptions{})
	got, err := svc.RemoveItem(ctx, c.ID, "cust-1", "var-1")
	if err != nil {
		t.Fatalf("RemoveItem should succeed despite publish error: %v", err)
	}
	if len(got.Items) != 0 {
		t.Errorf("len(Items) = %d, want 0", len(got.Items))
	}
}

// PR-1913g: the cart prices in the store's "Prices include tax" mode: on when
// nothing is stored, off when the store pins it, exclusive without a config.
func TestService_AddItem_TaxModeFollowsPricesIncludeTax(t *testing.T) {
	cases := []struct {
		name string
		cfg  cartTaxClassConfig
		nil  bool
		want string
	}{
		{name: "nothing stored", cfg: cartTaxClassConfig{}, want: "inclusive"},
		{name: "store pinned off", cfg: cartTaxClassConfig{"store::store-1::tax.included": false}, want: "exclusive"},
		{name: "no config", nil: true, want: "exclusive"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			carts := newStubCartRepo()
			prices := newStubPriceRepo()
			prices.set("v-simple", "EUR", 1000)
			vr := mapVariantRepo{variants: map[string]*catalog.Variant{"v-simple": {ID: "v-simple", ProductID: "prod-simple"}}}
			pr := mapProductRepo{products: map[string]*catalog.Product{
				"prod-simple": {ID: "prod-simple", Status: catalog.StatusActive, Type: catalog.TypeSimple},
			}}
			mode := ""
			pipeline := pricing.NewPipeline(
				appPricing.NewBasePriceStepLegacy(prices),
				probeStep{name: "assert-tax-mode", fn: func(_ context.Context, pctx *pricing.PricingContext) error {
					mode, _ = pctx.Meta["tax_mode"].(string)
					return nil
				}},
				pricing.NewFinalizeStep(),
			)
			svc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, testLogger(), testBus(), nil, nil)
			if !tc.nil {
				svc = svc.WithTaxConfig(tc.cfg)
			}
			ctx := store.WithStore(context.Background(), &store.Store{ID: "store-1", Country: "PL"})
			c, err := svc.CreateCart(ctx, "cust-1", "EUR")
			if err != nil {
				t.Fatalf("CreateCart: %v", err)
			}
			if _, err := svc.AddItem(ctx, c.ID, "cust-1", "v-simple", 1, cartApp.AddItemOptions{}); err != nil {
				t.Fatalf("AddItem: %v", err)
			}
			if mode != tc.want {
				t.Fatalf("tax_mode = %q, want %q", mode, tc.want)
			}
		})
	}
}
