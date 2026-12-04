package storefront_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/testutil"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	checkoutApp "github.com/akarso/shopanda/internal/application/checkout"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	domainCart "github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ── E2E stubs ───────────────────────────────────────────────────────────

type e2eCartRepo struct {
	carts map[string]*domainCart.Cart
}

func (r *e2eCartRepo) cloneCart(c *domainCart.Cart) *domainCart.Cart {
	clone := *c
	clone.Items = make([]domainCart.Item, len(c.Items))
	copy(clone.Items, c.Items)
	return &clone
}
func (r *e2eCartRepo) FindByID(_ context.Context, id string) (*domainCart.Cart, error) {
	c, ok := r.carts[id]
	if !ok {
		return nil, nil
	}
	return r.cloneCart(c), nil
}
func (r *e2eCartRepo) FindActiveByCustomerID(_ context.Context, cid string) (*domainCart.Cart, error) {
	for _, c := range r.carts {
		if c.CustomerID == cid && c.IsActive() {
			return r.cloneCart(c), nil
		}
	}
	return nil, nil
}
func (r *e2eCartRepo) Save(_ context.Context, c *domainCart.Cart) error {
	clone := *c
	clone.Items = make([]domainCart.Item, len(c.Items))
	copy(clone.Items, c.Items)
	r.carts[c.ID] = &clone
	return nil
}
func (r *e2eCartRepo) Delete(_ context.Context, id string) error {
	delete(r.carts, id)
	return nil
}

func (r *e2eCartRepo) DeleteEmptyGuestIfUnchanged(_ context.Context, cartID string, expectedVersion int) (bool, error) {
	c, err := r.FindByID(context.Background(), cartID)
	if err != nil {
		return false, err
	}
	if c == nil || c.CustomerID != "" || c.ItemCount() > 0 || c.Version != expectedVersion {
		return false, nil
	}
	if err := r.Delete(context.Background(), cartID); err != nil {
		return false, err
	}
	return true, nil
}


func (r *e2eCartRepo) FindRecoveryCandidates(_ context.Context, _ time.Time, _ int) ([]*domainCart.Cart, error) {
	return nil, nil
}

func (r *e2eCartRepo) MarkRecoveryEmailSent(_ context.Context, _ string, _ time.Time) (bool, error) {
	return false, nil
}
func (r *e2eCartRepo) ClearRecoveryEmailSent(context.Context, string, time.Time) error { return nil }

func (r *e2eCartRepo) CloseForCheckout(_ context.Context, cartID string, expectedVersion int) (int, error) {
	stored, ok := r.carts[cartID]
	if !ok {
		return 0, domainCart.ErrCheckoutStatusConflict
	}
	next := *stored // callers may hold the stored pointer; swap, do not mutate
	v, err := testutil.CloseCartForCheckout(&next, expectedVersion)
	if err == nil {
		r.carts[cartID] = &next
	}
	return v, err
}

func (r *e2eCartRepo) ReopenAfterCheckout(_ context.Context, cartID string, expectedVersion int) (int, error) {
	stored, ok := r.carts[cartID]
	if !ok {
		return 0, domainCart.ErrCheckoutStatusConflict
	}
	next := *stored // callers may hold the stored pointer; swap, do not mutate
	v, err := testutil.ReopenCartAfterCheckout(&next, expectedVersion)
	if err == nil {
		r.carts[cartID] = &next
	}
	return v, err
}

type e2eVariantRepo struct {
	variants map[string]*catalog.Variant
}

func (r *e2eVariantRepo) FindByID(_ context.Context, id string) (*catalog.Variant, error) {
	return r.variants[id], nil
}
func (r *e2eVariantRepo) FindBySKU(context.Context, string) (*catalog.Variant, error) {
	return nil, nil
}
func (r *e2eVariantRepo) FindBySKUs(context.Context, []string) (map[string]*catalog.Variant, error) {
	return map[string]*catalog.Variant{}, nil
}
func (r *e2eVariantRepo) ListByProductID(context.Context, string, int, int) ([]catalog.Variant, error) {
	return nil, nil
}
func (r *e2eVariantRepo) ListByProductIDs(ctx context.Context, productIDs []string, limitPerProduct int) (map[string][]catalog.Variant, error) {
	return testutil.ListByProductIDsFromList(ctx, r.ListByProductID, productIDs, limitPerProduct)
}

func (r *e2eVariantRepo) Create(context.Context, *catalog.Variant) error { return nil }
func (r *e2eVariantRepo) Update(context.Context, *catalog.Variant) error { return nil }
func (r *e2eVariantRepo) WithTx(*sql.Tx) catalog.VariantRepository       { return r }

type e2ePriceRepo struct {
	prices map[string]*pricing.Price
}

func (r *e2ePriceRepo) FindByVariantCurrencyAndStore(_ context.Context, vid, cur, sid string) (*pricing.Price, error) {
	return r.prices[vid+":"+cur+":"+sid], nil
}
func (r *e2ePriceRepo) FindByVariantsCurrencyAndStore(ctx context.Context, variantIDs []string, currency, storeID string) (map[string]*pricing.Price, error) {
	return testutil.FindByVariantsCurrencyAndStoreFromFind(ctx, r.FindByVariantCurrencyAndStore, variantIDs, currency, storeID)
}

func (r *e2ePriceRepo) ListByVariantID(context.Context, string) ([]pricing.Price, error) {
	return nil, nil
}
func (r *e2ePriceRepo) List(context.Context, int, int) ([]pricing.Price, error) { return nil, nil }
func (r *e2ePriceRepo) Upsert(context.Context, *pricing.Price) error            { return nil }

type e2eReservationRepo struct{}

func (r *e2eReservationRepo) Reserve(context.Context, *inventory.Reservation) error { return nil }
func (r *e2eReservationRepo) Release(context.Context, string) error                 { return nil }
func (r *e2eReservationRepo) Confirm(context.Context, string) error                 { return nil }
func (r *e2eReservationRepo) FindByID(context.Context, string) (*inventory.Reservation, error) {
	return nil, nil
}
func (r *e2eReservationRepo) ListActiveByVariantID(context.Context, string) ([]inventory.Reservation, error) {
	return nil, nil
}
func (r *e2eReservationRepo) ReleaseExpiredBefore(context.Context, time.Time) ([]inventory.ReleasedReservation, error) {
	return nil, nil
}

type e2eOrderRepo struct {
	saved *order.Order
}

func (r *e2eOrderRepo) FindByID(context.Context, string) (*order.Order, error) { return nil, nil }

func (r *e2eOrderRepo) FindByIDs(ctx context.Context, ids []string) (map[string]*order.Order, error) {
	out := make(map[string]*order.Order, len(ids))
	for _, id := range ids {
		o, err := r.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out[o.ID] = o
		}
	}
	return out, nil
}
func (r *e2eOrderRepo) FindByCustomerID(context.Context, string) ([]order.Order, error) {
	return nil, nil
}
func (r *e2eOrderRepo) FindByContactEmail(context.Context, string) ([]order.Order, error) {
	return nil, nil
}
func (r *e2eOrderRepo) List(context.Context, int, int) ([]order.Order, error) { return nil, nil }
func (r *e2eOrderRepo) Save(_ context.Context, o *order.Order) error {
	r.saved = o
	return nil
}
func (r *e2eOrderRepo) UpdateStatus(context.Context, *order.Order) error   { return nil }
func (r *e2eOrderRepo) LinkToCustomer(context.Context, *order.Order) error { return nil }
func (r *e2eOrderRepo) LinkToCustomerByContactEmail(context.Context, string, string, time.Time) (int64, error) {
	return 0, nil
}
func (r *e2eOrderRepo) ListPaidTaxSnapshots(context.Context, time.Time, time.Time) ([]order.TaxSnapshotRow, error) {
	return nil, nil
}
func (r *e2eOrderRepo) ListCreatedSince(context.Context, time.Time, string, int) ([]order.Order, error) {
	return nil, nil
}


func e2eLogger() logger.Logger {
	return logger.NewWithWriter(io.Discard, "error")
}

type e2eCheckoutEnv struct {
	mux    *http.ServeMux
	orders *e2eOrderRepo
}

func setupE2ECheckout(t *testing.T, seed func(variants *e2eVariantRepo, prices *e2ePriceRepo)) e2eCheckoutEnv {
	t.Helper()

	carts := &e2eCartRepo{carts: make(map[string]*domainCart.Cart)}
	prices := &e2ePriceRepo{prices: make(map[string]*pricing.Price)}
	variants := &e2eVariantRepo{variants: make(map[string]*catalog.Variant)}
	reservations := &e2eReservationRepo{}
	orders := &e2eOrderRepo{}
	log := e2eLogger()
	bus := event.NewBus(log)

	if seed != nil {
		seed(variants, prices)
	}

	pipeline := pricing.NewPipeline(
		appPricing.NewBasePriceStepLegacy(prices),
		pricing.NewFinalizeStep(),
	)

	cartVR, cartPR := cartApp.PermissiveCatalogRepos()
	cartSvc := cartApp.NewService(carts, prices, nil, nil, cartVR, cartPR, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, log, bus, nil, nil)
	cartHandler := storefront.NewCartHandler(cartSvc, nil)

	validateStep := checkoutApp.NewValidateCartStep(variants, &mockStorefrontRepo{}, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock())
	pricingStep := checkoutApp.NewRecalculatePricingStep(pipeline)
	reserveStep := checkoutApp.NewReserveInventoryStep(reservations, &mockStorefrontRepo{}, variants, cartApp.EmptyBundleComponents())
	createOrderStep := checkoutApp.NewCreateOrderStep(orders, variants, nil, nil, &mockStorefrontRepo{}, cartApp.EmptyBundleComponents(), prices)
	workflow := checkoutApp.NewWorkflow([]checkoutApp.Step{
		validateStep, pricingStep, freeShippingQuoteStep(), reserveStep, createOrderStep,
	}, bus, log)

	checkoutSvc := checkoutApp.NewService(carts, carts, workflow, log)
	checkoutHandler := storefront.NewCheckoutHandler(checkoutSvc, nil)

	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/carts", cartHandler.Create())
	mux.Handle("GET /api/v1/carts/{cartId}", cartHandler.Get())
	mux.Handle("POST /api/v1/carts/{cartId}/items", cartHandler.AddItem())
	mux.Handle("POST /api/v1/checkout", checkoutHandler.StartCheckout())

	return e2eCheckoutEnv{mux: mux, orders: orders}
}

func e2eParseCreateCartID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var createResp struct {
		Data struct {
			Cart struct {
				ID string `json:"id"`
			} `json:"cart"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("parse create response: %v", err)
	}
	if createResp.Data.Cart.ID == "" {
		t.Fatal("create cart returned empty id")
	}
	return createResp.Data.Cart.ID
}

// ── E2E smoke test: cart → add item → checkout → order ──────────────────

func TestE2E_CartToCheckout(t *testing.T) {
	env := setupE2ECheckout(t, func(variants *e2eVariantRepo, prices *e2ePriceRepo) {
		v, _ := catalog.NewVariant("var-e2e-1", "prod-e2e-1", "SKU-E2E")
		v.Name = "E2E Widget"
		variants.variants["var-e2e-1"] = &v

		p, _ := pricing.NewPrice("price-e2e-1", "var-e2e-1", "", shared.MustNewMoney(2000, "EUR"))
		prices.prices["var-e2e-1:EUR:"] = &p
	})

	// Step 1: Create cart.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/carts", strings.NewReader(`{"currency":"EUR"}`))
	req = testhelper.CustomerRequest(req, "cust-e2e")
	env.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("create cart: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	cartID := e2eParseCreateCartID(t, rec)

	// Step 2: Add item.
	rec = httptest.NewRecorder()
	addBody := `{"variant_id":"var-e2e-1","quantity":2}`
	req = httptest.NewRequest("POST", "/api/v1/carts/"+cartID+"/items", strings.NewReader(addBody))
	req = testhelper.CustomerRequest(req, "cust-e2e")
	env.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("add item: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Step 3: Checkout.
	rec = httptest.NewRecorder()
	checkoutBody := `{"cart_id":"` + cartID + `","address":{"first_name":"Ada","last_name":"Lovelace","street":"1 Logic Lane","city":"Berlin","postcode":"10115","country":"DE"}}`
	req = httptest.NewRequest("POST", "/api/v1/checkout", strings.NewReader(checkoutBody))
	req = testhelper.CustomerRequest(req, "cust-e2e")
	env.mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// Verify order was created.
	if env.orders.saved == nil {
		t.Fatal("checkout did not create an order")
	}
	if env.orders.saved.CustomerID != "cust-e2e" {
		t.Fatalf("order customer = %q, want cust-e2e", env.orders.saved.CustomerID)
	}
	if len(env.orders.saved.Items()) != 1 {
		t.Fatalf("order items = %d, want 1", len(env.orders.saved.Items()))
	}
	if env.orders.saved.Items()[0].Quantity != 2 {
		t.Fatalf("order item quantity = %d, want 2", env.orders.saved.Items()[0].Quantity)
	}
}

func TestE2E_GuestCartToCheckout(t *testing.T) {
	env := setupE2ECheckout(t, func(variants *e2eVariantRepo, prices *e2ePriceRepo) {
		v, _ := catalog.NewVariant("var-guest-1", "prod-guest-1", "SKU-GUEST")
		v.Name = "Guest Widget"
		variants.variants["var-guest-1"] = &v

		p, _ := pricing.NewPrice("price-guest-1", "var-guest-1", "", shared.MustNewMoney(1200, "EUR"))
		prices.prices["var-guest-1:EUR:"] = &p
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/carts", strings.NewReader(`{"currency":"EUR"}`))
	req = testhelper.GuestRequest(req)
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create guest cart: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	cartID := e2eParseCreateCartID(t, rec)

	rec = httptest.NewRecorder()
	req = httptest.NewRequest("POST", "/api/v1/carts/"+cartID+"/items", strings.NewReader(`{"variant_id":"var-guest-1","quantity":1}`))
	req = testhelper.GuestRequest(req)
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("add item: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	checkoutBody := `{"cart_id":"` + cartID + `","contact_email":"guest@example.com","address":{"first_name":"Guest","last_name":"Shopper","street":"1 Lane","city":"Berlin","postcode":"10115","country":"DE"}}`
	req = httptest.NewRequest("POST", "/api/v1/checkout", strings.NewReader(checkoutBody))
	req = testhelper.GuestRequest(req)
	env.mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("checkout: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if env.orders.saved == nil {
		t.Fatal("checkout did not create an order")
	}
	if env.orders.saved.CustomerID != "" {
		t.Fatalf("order customer = %q, want empty guest id", env.orders.saved.CustomerID)
	}
	if env.orders.saved.ContactEmail != "guest@example.com" {
		t.Fatalf("order contact email = %q, want guest@example.com", env.orders.saved.ContactEmail)
	}
}
