package storefront_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/testutil"

	cartApp "github.com/akarso/shopanda/internal/application/cart"
	"github.com/akarso/shopanda/internal/application/composition"
	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/application/hooks"
	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	domainCart "github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/pkg/extapi"
)

type failExistingSaveRepo struct {
	*storefrontCartRepoStub
}

func (r *failExistingSaveRepo) Save(ctx context.Context, c *domainCart.Cart) error {
	if _, exists := r.carts[c.ID]; exists {
		return fmt.Errorf("disk full")
	}
	return r.storefrontCartRepoStub.Save(ctx, c)
}

func (r *storefrontCartRepoStub) count() int {
	return len(r.carts)
}

type storefrontCartRepoStub struct {
	carts map[string]*domainCart.Cart
}

func newStorefrontCartRepoStub() *storefrontCartRepoStub {
	return &storefrontCartRepoStub{carts: make(map[string]*domainCart.Cart)}
}

func (r *storefrontCartRepoStub) FindByID(_ context.Context, id string) (*domainCart.Cart, error) {
	c, ok := r.carts[id]
	if !ok {
		return nil, nil
	}
	clone := *c
	clone.Items = append([]domainCart.Item(nil), c.Items...)
	return &clone, nil
}

func (r *storefrontCartRepoStub) FindActiveByCustomerID(_ context.Context, customerID string) (*domainCart.Cart, error) {
	for _, c := range r.carts {
		if c.CustomerID == customerID && c.IsActive() {
			clone := *c
			clone.Items = append([]domainCart.Item(nil), c.Items...)
			return &clone, nil
		}
	}
	return nil, nil
}

func (r *storefrontCartRepoStub) Save(_ context.Context, c *domainCart.Cart) error {
	clone := *c
	clone.Items = append([]domainCart.Item(nil), c.Items...)
	r.carts[c.ID] = &clone
	return nil
}

func (r *storefrontCartRepoStub) Delete(_ context.Context, id string) error {
	delete(r.carts, id)
	return nil
}

func (r *storefrontCartRepoStub) DeleteEmptyGuestIfUnchanged(_ context.Context, cartID string, expectedVersion int) (bool, error) {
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

func (r *storefrontCartRepoStub) FindRecoveryCandidates(_ context.Context, _ time.Time, _ int) ([]*domainCart.Cart, error) {
	return nil, nil
}

func (r *storefrontCartRepoStub) MarkRecoveryEmailSent(_ context.Context, _ string, _ time.Time) (bool, error) {
	return false, nil
}
func (r *storefrontCartRepoStub) ClearRecoveryEmailSent(context.Context, string, time.Time) error {
	return nil
}

func (r *storefrontCartRepoStub) CloseForCheckout(_ context.Context, cartID string, expectedVersion int) (int, error) {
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

func (r *storefrontCartRepoStub) ReopenAfterCheckout(_ context.Context, cartID string, expectedVersion int) (int, error) {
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

type storefrontPriceRepoStub struct {
	prices map[string]*pricing.Price
}

func newStorefrontPriceRepoStub() *storefrontPriceRepoStub {
	return &storefrontPriceRepoStub{prices: make(map[string]*pricing.Price)}
}

func (r *storefrontPriceRepoStub) set(variantID, currency string, amount int64) {
	key := variantID + ":" + currency + ":"
	p, _ := pricing.NewPrice("price-"+key, variantID, "", shared.MustNewMoney(amount, currency))
	r.prices[key] = &p
}

func (r *storefrontPriceRepoStub) FindByVariantCurrencyAndStore(_ context.Context, variantID, currency, storeID string) (*pricing.Price, error) {
	return r.prices[variantID+":"+currency+":"+storeID], nil
}

func (r *storefrontPriceRepoStub) FindByVariantsCurrencyAndStore(ctx context.Context, variantIDs []string, currency, storeID string) (map[string]*pricing.Price, error) {
	return testutil.FindByVariantsCurrencyAndStoreFromFind(ctx, r.FindByVariantCurrencyAndStore, variantIDs, currency, storeID)
}

func (r *storefrontPriceRepoStub) ListByVariantID(_ context.Context, _ string) ([]pricing.Price, error) {
	return nil, nil
}

func (r *storefrontPriceRepoStub) List(_ context.Context, _, _ int) ([]pricing.Price, error) {
	return nil, nil
}

func (r *storefrontPriceRepoStub) Upsert(_ context.Context, _ *pricing.Price) error { return nil }

type mockStorefrontVariantRepo struct {
	findByIDFn        func(ctx context.Context, id string) (*catalog.Variant, error)
	listByProductIDFn func(ctx context.Context, productID string, offset, limit int) ([]catalog.Variant, error)
}

func (m *mockStorefrontVariantRepo) FindByID(ctx context.Context, id string) (*catalog.Variant, error) {
	if m.findByIDFn != nil {
		return m.findByIDFn(ctx, id)
	}
	return nil, nil
}

func (m *mockStorefrontVariantRepo) FindBySKU(_ context.Context, _ string) (*catalog.Variant, error) {
	return nil, nil
}
func (m *mockStorefrontVariantRepo) FindBySKUs(_ context.Context, _ []string) (map[string]*catalog.Variant, error) {
	return map[string]*catalog.Variant{}, nil
}

func (m *mockStorefrontVariantRepo) ListByProductID(ctx context.Context, productID string, offset, limit int) ([]catalog.Variant, error) {
	if m.listByProductIDFn != nil {
		return m.listByProductIDFn(ctx, productID, offset, limit)
	}
	return nil, nil
}

func (m *mockStorefrontVariantRepo) ListByProductIDs(ctx context.Context, productIDs []string, limitPerProduct int) (map[string][]catalog.Variant, error) {
	return testutil.ListByProductIDsFromList(ctx, m.ListByProductID, productIDs, limitPerProduct)
}

func (m *mockStorefrontVariantRepo) Create(_ context.Context, _ *catalog.Variant) error { return nil }
func (m *mockStorefrontVariantRepo) Update(_ context.Context, _ *catalog.Variant) error { return nil }

func newStorefrontCartService() (*cartApp.Service, *storefrontCartRepoStub, *storefrontPriceRepoStub) {
	return newStorefrontCartServiceWith(nil, nil)
}

func newKitCartService(products catalog.ProductRepository, variants catalog.VariantRepository, components catalog.BundleComponentRepository) (*cartApp.Service, *storefrontCartRepoStub, *storefrontPriceRepoStub) {
	carts := newStorefrontCartRepoStub()
	prices := newStorefrontPriceRepoStub()
	log := logger.NewWithWriter(io.Discard, "error")
	pipeline := pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), pricing.NewFinalizeStep())
	return cartApp.NewService(carts, prices, nil, nil, variants, products, components, cartApp.PermissiveStock(), pipeline, log, event.NewBus(log), nil, nil), carts, prices
}

func newStorefrontCartServiceWith(values *extensionapp.ValueService, hookReg *hooks.Registry) (*cartApp.Service, *storefrontCartRepoStub, *storefrontPriceRepoStub) {
	carts := newStorefrontCartRepoStub()
	prices := newStorefrontPriceRepoStub()
	log := logger.NewWithWriter(io.Discard, "error")
	pipeline := pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), pricing.NewFinalizeStep())
	vr, pr := cartApp.PermissiveCatalogRepos()
	// Pass untyped nil so the cart service's extension writer interface stays
	// nil (a typed *ValueService(nil) would panic on claim cleanup).
	if values != nil {
		return cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, log, event.NewBus(log), values, hookReg), carts, prices
	}
	return cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, log, event.NewBus(log), nil, hookReg), carts, prices
}

func TestStorefrontHandler_Product_RendersCartForm(t *testing.T) {
	repo := &mockStorefrontRepo{findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
		return &catalog.Product{ID: "p1", Name: "Widget", Slug: slug, Description: "A fine widget"}, nil
	}}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(_ context.Context, productID string, offset, limit int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "var-1", ProductID: productID, SKU: "WID-1"}}, nil
	}}
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(variants, cartSvc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/products/widget", nil)
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "action=\"/cart/add\"") {
		t.Fatalf("body missing cart form action: %s", body)
	}
	if !strings.Contains(body, "name=\"variant_id\" value=\"var-1\"") {
		t.Fatalf("body missing variant id: %s", body)
	}
	if !strings.Contains(body, "Add to cart") {
		t.Fatalf("body missing add to cart button: %s", body)
	}
	if strings.Contains(body, "needs-stamp") {
		t.Fatalf("plain product asked for a linked card: %s", body)
	}
}

type stubBundleComponents struct {
	rows []catalog.BundleComponent
	err  error
}

func (s stubBundleComponents) ListByBundleID(context.Context, string) ([]catalog.BundleComponent, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.rows == nil {
		return []catalog.BundleComponent{}, nil
	}
	return s.rows, nil
}
func (stubBundleComponents) CountByBundleID(context.Context, string) (int, error) { return 0, nil }
func (stubBundleComponents) CountByComponentID(context.Context, string) (int, error) {
	return 0, nil
}
func (stubBundleComponents) Upsert(context.Context, *catalog.BundleComponent) error { return nil }
func (stubBundleComponents) Remove(context.Context, string, string) error           { return nil }

func TestStorefrontHandler_Product_BundleLeafNeedsAssignmentStamp(t *testing.T) {
	bundle := &catalog.Product{ID: "kit-1", Name: "Kit", Slug: "kit", Type: catalog.TypeBundle, Status: catalog.StatusActive}
	ticket := &catalog.Product{ID: "ticket-1", Name: "Ticket", Slug: "ticket", Type: catalog.TypeVirtual, Status: catalog.StatusActive, RequiresLinkedParent: true}
	optional := &catalog.Product{ID: "hat-1", Name: "Hat", Type: catalog.TypeSimple, Status: catalog.StatusActive, RequiresLinkedParent: true}
	repo := &mockStorefrontRepo{
		findBySlugFn: func(_ context.Context, slug string) (*catalog.Product, error) {
			if slug == "kit" {
				return bundle, nil
			}
			return nil, nil
		},
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
			switch id {
			case bundle.ID:
				return bundle, nil
			case ticket.ID:
				return ticket, nil
			case optional.ID:
				return optional, nil
			default:
				return nil, nil
			}
		},
	}
	variants := &mockStorefrontVariantRepo{listByProductIDFn: func(_ context.Context, productID string, offset, limit int) ([]catalog.Variant, error) {
		return []catalog.Variant{{ID: "var-kit", ProductID: productID, SKU: "KIT-1"}}, nil
	}}
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, _ := newStorefrontCartService()
	components := stubBundleComponents{rows: []catalog.BundleComponent{
		{BundleProductID: bundle.ID, ComponentProductID: ticket.ID, Quantity: 1, Required: true},
		{BundleProductID: bundle.ID, ComponentProductID: optional.ID, Quantity: 1, Required: false},
	}}
	h := storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithBundleComponents(components)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/products/kit", nil)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "needs-stamp") || strings.Contains(rec.Body.String(), "assign-later-only") {
		t.Fatalf("one required leaf should ask for a stamp and still offer an owned card: %s", rec.Body.String())
	}

	ticket2 := &catalog.Product{ID: "ticket-2", Name: "Second", Slug: "ticket-2", Type: catalog.TypeVirtual, Status: catalog.StatusActive, RequiresLinkedParent: true}
	repo.findByIDFn = func(_ context.Context, id string) (*catalog.Product, error) {
		switch id {
		case bundle.ID:
			return bundle, nil
		case ticket.ID:
			return ticket, nil
		case ticket2.ID:
			return ticket2, nil
		case optional.ID:
			return optional, nil
		default:
			return nil, nil
		}
	}
	components.rows = []catalog.BundleComponent{
		{BundleProductID: bundle.ID, ComponentProductID: ticket.ID, Quantity: 1, Required: true},
		{BundleProductID: bundle.ID, ComponentProductID: ticket2.ID, Quantity: 1, Required: true},
	}
	h = storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithBundleComponents(components)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/products/kit", nil)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "needs-stamp") || !strings.Contains(rec.Body.String(), "assign-later-only") {
		t.Fatalf("two required leaves status=%d body=%s", rec.Code, rec.Body.String())
	}

	components.rows = []catalog.BundleComponent{
		{BundleProductID: bundle.ID, ComponentProductID: optional.ID, Quantity: 1, Required: false},
	}
	h = storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithBundleComponents(components)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/products/kit", nil)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "needs-stamp") {
		t.Fatalf("optional leaf status=%d body=%s", rec.Code, rec.Body.String())
	}

	components.err = fmt.Errorf("components down")
	components.rows = nil
	h = storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithCart(variants, cartSvc).
		WithBundleComponents(components)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/products/kit", nil)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("component read status = %d, want 500", rec.Code)
	}
}

func TestStorefrontHandler_CartAdd_BundleLeafStamp(t *testing.T) {
	bundle := &catalog.Product{ID: "kit-1", Name: "Kit", Slug: "kit", Type: catalog.TypeBundle, Status: catalog.StatusActive}
	ticket := &catalog.Product{ID: "ticket-1", Name: "Ticket", Type: catalog.TypeVirtual, Status: catalog.StatusActive, RequiresLinkedParent: true}
	ticket2 := &catalog.Product{ID: "ticket-2", Name: "Second", Type: catalog.TypeVirtual, Status: catalog.StatusActive, RequiresLinkedParent: true}
	products := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		switch id {
		case bundle.ID:
			return bundle, nil
		case ticket.ID:
			return ticket, nil
		case ticket2.ID:
			return ticket2, nil
		default:
			return nil, nil
		}
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		if id == "var-kit" {
			return &catalog.Variant{ID: id, ProductID: bundle.ID, SKU: "KIT-1"}, nil
		}
		return nil, nil
	}}
	oneLeaf := stubBundleComponents{rows: []catalog.BundleComponent{
		{BundleProductID: bundle.ID, ComponentProductID: ticket.ID, Quantity: 1, Required: true},
	}}
	twoLeaves := stubBundleComponents{rows: []catalog.BundleComponent{
		{BundleProductID: bundle.ID, ComponentProductID: ticket.ID, Quantity: 1, Required: true},
		{BundleProductID: bundle.ID, ComponentProductID: ticket2.ID, Quantity: 1, Required: true},
	}}
	engine := createTestTheme(t)
	add := func(components stubBundleComponents, fields url.Values) (int, string, *domainCart.Item) {
		t.Helper()
		cartSvc, carts, prices := newKitCartService(products, variants, components)
		prices.set("var-kit", "EUR", 1500)
		h := storefront.NewStorefrontHandler(engine, products, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
			WithCart(variants, cartSvc)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(fields.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		newStorefrontRouter(h).ServeHTTP(rec, req)
		var item *domainCart.Item
		for _, cookie := range rec.Result().Cookies() {
			if cookie.Name != "shopanda_storefront_cart" {
				continue
			}
			cart, err := carts.FindByID(context.Background(), cookie.Value)
			if err != nil || cart == nil {
				t.Fatalf("cart = %+v err=%v", cart, err)
			}
			if len(cart.Items) == 0 {
				continue
			}
			if len(cart.Items) != 1 {
				t.Fatalf("cart = %+v", cart)
			}
			copied := cart.Items[0]
			item = &copied
		}
		return rec.Code, rec.Body.String(), item
	}

	code, body, item := add(oneLeaf, url.Values{"variant_id": {"var-kit"}, "quantity": {"1"}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "product requires a linked parent") || item != nil {
		t.Fatalf("empty stamp status=%d item=%+v body=%s", code, item, body)
	}

	code, body, item = add(oneLeaf, url.Values{"variant_id": {"var-kit"}, "quantity": {"1"}, "assignment_deferred": {"true"}})
	if code != http.StatusSeeOther || item == nil || !item.AssignmentDeferred || item.AssignmentParentUnitID != "" {
		t.Fatalf("deferred status=%d item=%+v body=%s", code, item, body)
	}

	// No assignment flow is wired, so CheckPurchase does not run. This 303
	// proves the parent unit is stored on the line, not that the shopper owns it.
	code, body, item = add(oneLeaf, url.Values{"variant_id": {"var-kit"}, "quantity": {"1"}, "assignment_parent_unit_id": {"ord-1/card-var"}})
	if code != http.StatusSeeOther || item == nil || item.AssignmentDeferred || item.AssignmentParentUnitID != "ord-1/card-var" {
		t.Fatalf("parent unit status=%d item=%+v body=%s", code, item, body)
	}

	code, body, item = add(twoLeaves, url.Values{"variant_id": {"var-kit"}, "quantity": {"1"}, "assignment_parent_unit_id": {"ord-1/card-var"}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "Choose assign later") || item != nil {
		t.Fatalf("multi-leaf unit status=%d item=%+v body=%s", code, item, body)
	}

	code, body, item = add(twoLeaves, url.Values{"variant_id": {"var-kit"}, "quantity": {"1"}, "assignment_deferred": {"true"}})
	if code != http.StatusSeeOther || item == nil || !item.AssignmentDeferred || item.AssignmentParentUnitID != "" {
		t.Fatalf("multi-leaf deferred status=%d item=%+v body=%s", code, item, body)
	}

	code, body, item = add(twoLeaves, url.Values{
		"variant_id": {"var-kit"}, "quantity": {"1"},
		"assignment_leaf_deferred_ticket-1": {"true"},
		"assignment_leaf_unit_ticket-2":     {"ord-1/card-var"},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "one order line") || item != nil {
		t.Fatalf("fixed kit leaves status=%d item=%+v body=%s", code, item, body)
	}

	bundle.ExplodeOrderLines = true
	code, body, item = add(twoLeaves, url.Values{
		"variant_id": {"var-kit"}, "quantity": {"1"},
		"assignment_leaf_deferred_ticket-1": {"true"},
		"assignment_leaf_unit_ticket-1":     {"ord-1/card-var"},
		"assignment_leaf_deferred_ticket-2": {"true"},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "not both") || item != nil {
		t.Fatalf("both choices status=%d item=%+v body=%s", code, item, body)
	}

	code, body, item = add(twoLeaves, url.Values{
		"variant_id": {"var-kit"}, "quantity": {"1"},
		"assignment_leaf_deferred_ticket-1": {"true"},
		"assignment_leaf_unit_ticket-2":     {"ord-1/card-var"},
	})
	if code != http.StatusSeeOther || item == nil || item.AssignmentDeferred || item.AssignmentParentUnitID != "" {
		t.Fatalf("exploded leaves status=%d item=%+v body=%s", code, item, body)
	}
	if item.AssignmentLeaves["ticket-1"].Deferred == false || item.AssignmentLeaves["ticket-1"].ParentUnitID != "" ||
		item.AssignmentLeaves["ticket-2"].ParentUnitID != "ord-1/card-var" || item.AssignmentLeaves["ticket-2"].Deferred {
		t.Fatalf("leaves = %+v", item.AssignmentLeaves)
	}
	bundle.ExplodeOrderLines = false
}

func TestAssignmentLeavesJSONOnBothAddEndpoints(t *testing.T) {
	bundle := &catalog.Product{ID: "kit-1", Name: "Kit", Slug: "kit", Type: catalog.TypeBundle, Status: catalog.StatusActive, ExplodeOrderLines: true}
	ticket := &catalog.Product{ID: "ticket-1", Name: "Ticket", Type: catalog.TypeVirtual, Status: catalog.StatusActive, RequiresLinkedParent: true}
	ticket2 := &catalog.Product{ID: "ticket-2", Name: "Second", Type: catalog.TypeVirtual, Status: catalog.StatusActive, RequiresLinkedParent: true}
	products := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		switch id {
		case bundle.ID:
			return bundle, nil
		case ticket.ID:
			return ticket, nil
		case ticket2.ID:
			return ticket2, nil
		default:
			return nil, nil
		}
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		if id == "var-kit" {
			return &catalog.Variant{ID: id, ProductID: bundle.ID, SKU: "KIT-1"}, nil
		}
		return nil, nil
	}}
	components := stubBundleComponents{rows: []catalog.BundleComponent{
		{BundleProductID: bundle.ID, ComponentProductID: ticket.ID, Quantity: 1, Required: true},
		{BundleProductID: bundle.ID, ComponentProductID: ticket2.ID, Quantity: 1, Required: true},
	}}
	mixed := `{"variant_id":"var-kit","quantity":1,"assignment_leaves":{"ticket-1":"defer","ticket-2":"ord-1/card-var"}}`
	missing := `{"variant_id":"var-kit","quantity":1,"assignment_leaves":{"ticket-1":"defer"}}`
	unknown := `{"variant_id":"var-kit","quantity":1,"assignment_leaves":{"ticket-1":"defer","other":"defer"}}`
	mixedKit := `{"variant_id":"var-kit","quantity":1,"assignment_deferred":true,"assignment_leaves":{"ticket-1":"defer","ticket-2":"defer"}}`
	cases := []struct {
		name    string
		explode bool
		body    string
		status  int
		text    string
	}{
		{name: "mixed", explode: true, body: mixed, status: http.StatusOK},
		{name: "missing", explode: true, body: missing, status: http.StatusUnprocessableEntity, text: "requires a linked parent"},
		{name: "unknown", explode: true, body: unknown, status: http.StatusUnprocessableEntity, text: "not part of this kit"},
		{name: "one line", explode: false, body: mixed, status: http.StatusUnprocessableEntity, text: "one order line"},
		{name: "kit and leaves", explode: true, body: mixedKit, status: http.StatusUnprocessableEntity, text: "one assignment for each ticket"},
	}

	for _, tc := range cases {
		t.Run("storefront/"+tc.name, func(t *testing.T) {
			bundle.ExplodeOrderLines = tc.explode
			cartSvc, carts, prices := newKitCartService(products, variants, components)
			prices.set("var-kit", "EUR", 1500)
			h := storefront.NewStorefrontHandler(createTestTheme(t), products, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
				WithCart(variants, cartSvc)
			rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", tc.body, storefrontJSONCartCall{})
			if rec.Code != tc.status || (tc.text != "" && !strings.Contains(rec.Body.String(), tc.text)) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.name != "mixed" {
				return
			}
			cookie, ok := findCookie(rec, "shopanda_storefront_cart")
			if !ok {
				t.Fatal("missing cart cookie")
			}
			got, err := carts.FindByID(context.Background(), cookie.Value)
			if err != nil || got == nil || len(got.Items) != 1 {
				t.Fatalf("cart = %+v err=%v", got, err)
			}
			item := got.Items[0]
			if item.AssignmentDeferred || item.AssignmentParent() != "" || item.AssignmentUnit() != "" ||
				!item.AssignmentLeaves["ticket-1"].Deferred || item.AssignmentLeaves["ticket-2"].ParentUnitID != "ord-1/card-var" {
				t.Fatalf("line = %+v leaves=%+v", item, item.AssignmentLeaves)
			}
		})
		t.Run("api/"+tc.name, func(t *testing.T) {
			bundle.ExplodeOrderLines = tc.explode
			cartSvc, carts, prices := newKitCartService(products, variants, components)
			prices.set("var-kit", "EUR", 1500)
			c, err := cartSvc.CreateCart(context.Background(), "cust-1", "EUR")
			if err != nil {
				t.Fatal(err)
			}
			mux := newCartRouter(storefront.NewCartHandler(cartSvc, nil))
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/carts/"+c.ID+"/items", strings.NewReader(tc.body))
			req = testhelper.CustomerRequest(req, "cust-1")
			mux.ServeHTTP(rec, req)
			if rec.Code != tc.status || (tc.text != "" && !strings.Contains(rec.Body.String(), tc.text)) {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			if tc.name != "mixed" {
				return
			}
			got, err := carts.FindByID(context.Background(), c.ID)
			if err != nil || got == nil || len(got.Items) != 1 {
				t.Fatalf("cart = %+v err=%v", got, err)
			}
			item := got.Items[0]
			if item.AssignmentDeferred || item.AssignmentParent() != "" || item.AssignmentUnit() != "" ||
				!item.AssignmentLeaves["ticket-1"].Deferred || item.AssignmentLeaves["ticket-2"].ParentUnitID != "ord-1/card-var" {
				t.Fatalf("line = %+v leaves=%+v", item, item.AssignmentLeaves)
			}
		})
	}
}

func TestStorefrontHandler_CartAdd_IgnoresPostedPluginOnlyField(t *testing.T) {
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code: "acme.gift.message", Label: "Gift message", Type: domainext.FieldTypeString,
		Scope: domainext.TargetCartItem, StorageMode: domainext.StorageStored,
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(domainext.FieldDef{
		Code: "acme.print.design", Label: "Print design", Type: domainext.FieldTypeString,
		Scope: domainext.TargetCartItem, StorageMode: domainext.StorageSnapshot,
		Access: domainext.Access{PluginOnlyWrite: true},
	}); err != nil {
		t.Fatal(err)
	}
	extRepo := newCartTestExtensionValueRepo()
	values := extensionapp.NewValueService(reg, extRepo)
	engine := createTestTheme(t)
	cartSvc, carts, prices := newStorefrontCartServiceWith(values, nil)
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(nil, cartSvc).WithExtensions(values)

	form := url.Values{
		"variant_id":             {"var-1"},
		"quantity":               {"1"},
		"redirect_to":            {"/products/widget"},
		"ext__acme-gift-message": {"hello"},
		"ext__acme-print-design": {""},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	var cartID string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartID = cookie.Value
		}
	}
	if cartID == "" {
		t.Fatal("expected storefront cart cookie")
	}
	cart, err := carts.FindByID(context.Background(), cartID)
	if err != nil || cart == nil || len(cart.Items) != 1 || cart.Items[0].VariantID != "var-1" {
		t.Fatalf("cart = %+v err=%v", cart, err)
	}
	stored, err := extRepo.ListByTarget(context.Background(), domainext.CartItemTarget(cartID, "var-1"))
	if err != nil {
		t.Fatal(err)
	}
	var sawGift, sawDesign bool
	for _, value := range stored {
		switch value.FieldCode {
		case "acme.gift.message":
			sawGift = true
		case "acme.print.design":
			sawDesign = true
		}
	}
	if !sawGift || sawDesign {
		t.Fatalf("stored = %+v, want gift message only", stored)
	}
}

func TestStorefrontHandler_CartAdd_LinkedParentSecondModeConflicts(t *testing.T) {
	engine := createTestTheme(t)
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(nil, cartSvc)

	first := url.Values{"variant_id": {"var-1"}, "quantity": {"1"}, "assignment_deferred": {"true"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(first.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("first status = %d body %s", rec.Code, rec.Body.String())
	}
	var cartCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartCookie = cookie
		}
	}
	if cartCookie == nil {
		t.Fatal("expected storefront cart cookie")
	}
	second := url.Values{"variant_id": {"var-1"}, "quantity": {"1"}, "assignment_parent_unit_id": {"ord-1/card-var"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(second.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cartCookie)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Remove the line and add it again") {
		t.Fatalf("second status = %d body %s", rec.Code, rec.Body.String())
	}
	cart, err := carts.FindByID(context.Background(), cartCookie.Value)
	if err != nil || cart == nil || len(cart.Items) != 1 || !cart.Items[0].AssignmentDeferred || cart.Items[0].AssignmentParentUnitID != "" {
		t.Fatalf("cart = %+v err=%v", cart, err)
	}
	again := url.Values{"variant_id": {"var-1"}, "quantity": {"1"}, "assignment_deferred": {"true"}}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/cart/add", strings.NewReader(again.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cartCookie)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "assign later binds one ticket") {
		t.Fatalf("deferred again status = %d body %s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_CartPage_ShowsClaimDropNotice(t *testing.T) {
	engine := createTestTheme(t)
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(nil, cartSvc)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/cart", nil)
	req.AddCookie(&http.Cookie{Name: "shopanda_claim_dropped", Value: url.QueryEscape(`["Festival ticket"]`)})
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Some items from your guest cart were not kept: Festival ticket.") {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	cleared := false
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_claim_dropped" && cookie.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("claim notice cookie was not cleared")
	}
}

func TestStorefrontHandler_HomeAndListing_ShowClaimDropNotice(t *testing.T) {
	engine := createTestTheme(t)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock())
	for _, path := range []string{"/", "/products"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(&http.Cookie{Name: "shopanda_claim_dropped", Value: url.QueryEscape(`["Festival ticket"]`)})
		newStorefrontRouter(h).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Some items from your guest cart were not kept: Festival ticket.") {
			t.Fatalf("%s status = %d body %s", path, rec.Code, rec.Body.String())
		}
		cleared := false
		for _, cookie := range rec.Result().Cookies() {
			if cookie.Name == "shopanda_claim_dropped" && cookie.MaxAge < 0 {
				cleared = true
			}
		}
		if !cleared {
			t.Fatalf("%s left the claim notice cookie", path)
		}
	}
}

func TestStorefrontHandler_CartAdd_SetsCookie_AndCountFragment(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	form := url.Values{"variant_id": {"var-1"}, "quantity": {"2"}, "redirect_to": {"/products/widget"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	var cartCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartCookie = cookie
			break
		}
	}
	if cartCookie == nil {
		t.Fatal("expected storefront cart cookie to be set")
	}
	if cartCookie.Secure {
		t.Fatal("guest cart cookie should not be secure on plain HTTP requests")
	}
	countRec := httptest.NewRecorder()
	countReq := httptest.NewRequest("GET", "/fragments/cart-count", nil)
	countReq.AddCookie(cartCookie)
	newStorefrontRouter(h).ServeHTTP(countRec, countReq)

	if got := strings.TrimSpace(countRec.Body.String()); got != "Cart (2)" {
		t.Fatalf("cart count = %q, want %q", got, "Cart (2)")
	}
}

func TestStorefrontHandler_CartAdd_InvalidRedirect_FallsBackToCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	form := url.Values{"variant_id": {"var-1"}, "quantity": {"1"}, "redirect_to": {"https://evil.example/phish"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusSeeOther, rec.Body.String())
	}
	if location := rec.Header().Get("Location"); location != "/cart" {
		t.Fatalf("Location = %q, want %q", location, "/cart")
	}
}

func TestStorefrontHandler_CartAdd_LogsInternalError(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	var logs bytes.Buffer
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).
		WithLog(logger.NewWithWriter(&logs, "error"))

	form := url.Values{"variant_id": {"var-1"}, "quantity": {"1"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Request-ID", "req-123")
	handler := httpshared.RequestIDMiddleware()(newStorefrontRouter(h))
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	output := logs.String()
	if !strings.Contains(output, `"event":"storefront.cart.add.ensure_failed"`) {
		t.Fatalf("expected structured cart error event, got %s", output)
	}
	if !strings.Contains(output, `"request_id":"req-123"`) {
		t.Fatalf("expected request_id in structured cart error log, got %s", output)
	}
	if !strings.Contains(output, `"variant_id":"var-1"`) {
		t.Fatalf("expected variant_id in structured cart error log, got %s", output)
	}
	if !strings.Contains(output, `"message":"storefront cart service is not configured"`) {
		t.Fatalf("expected underlying error in structured cart error log, got %s", output)
	}
}

func TestStorefrontHandler_CartAdd_SetsSecureCookie_OnHTTPS(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	form := url.Values{"variant_id": {"var-1"}, "quantity": {"1"}, "redirect_to": {"/products/widget"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "https://example.test/cart/add", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.TLS = &tls.ConnectionState{}
	newStorefrontRouter(h).ServeHTTP(rec, req)

	var cartCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "shopanda_storefront_cart" {
			cartCookie = cookie
			break
		}
	}
	if cartCookie == nil {
		t.Fatal("expected storefront cart cookie to be set")
	}
	if !cartCookie.Secure {
		t.Fatal("guest cart cookie should be secure on HTTPS requests")
	}
}

func TestStorefrontHandler_Cart_OK(t *testing.T) {
	repo := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		return &catalog.Product{ID: id, Name: "Trail Shoe", Slug: "trail-shoe"}, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "p1", SKU: "SHOE-42", Name: "Size 42"}, nil
	}}
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	currentCart, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatalf("CreateCart: %v", err)
	}
	if _, err := cartSvc.AddItem(context.Background(), currentCart.ID, "", "var-1", 2, cartApp.AddItemOptions{}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	h := storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(variants, cartSvc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/cart", nil)
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: currentCart.ID})
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Shopping Cart") {
		t.Fatalf("body missing cart title: %s", body)
	}
	if !strings.Contains(body, "Trail Shoe") {
		t.Fatalf("body missing product name: %s", body)
	}
	if !strings.Contains(body, "value=\"2\"") {
		t.Fatalf("body missing quantity: %s", body)
	}
	if !strings.Contains(body, "EUR 30.00") {
		t.Fatalf("body missing subtotal: %s", body)
	}
}

func TestStorefrontHandler_CartUpdate_HTMX(t *testing.T) {
	repo := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		return &catalog.Product{ID: id, Name: "Trail Shoe", Slug: "trail-shoe"}, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "p1", SKU: "SHOE-42", Name: "Size 42"}, nil
	}}
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	currentCart, _ := cartSvc.CreateCart(context.Background(), "", "EUR")
	_, _ = cartSvc.AddItem(context.Background(), currentCart.ID, "", "var-1", 1, cartApp.AddItemOptions{})
	h := storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(variants, cartSvc)

	form := url.Values{"variant_id": {"var-1"}, "quantity": {"3"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/cart/update", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: currentCart.ID})
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if rec.Header().Get("HX-Trigger") != "cart-updated" {
		t.Fatalf("HX-Trigger = %q, want %q", rec.Header().Get("HX-Trigger"), "cart-updated")
	}
	body := rec.Body.String()
	if !strings.Contains(body, "value=\"3\"") {
		t.Fatalf("body missing updated quantity: %s", body)
	}
	if !strings.Contains(body, "EUR 45.00") {
		t.Fatalf("body missing updated subtotal: %s", body)
	}
}

func TestStorefrontHandler_CartRemove_HTMX(t *testing.T) {
	repo := &mockStorefrontRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		return &catalog.Product{ID: id, Name: "Trail Shoe", Slug: "trail-shoe"}, nil
	}}
	variants := &mockStorefrontVariantRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Variant, error) {
		return &catalog.Variant{ID: id, ProductID: "p1", SKU: "SHOE-42", Name: "Size 42"}, nil
	}}
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	currentCart, _ := cartSvc.CreateCart(context.Background(), "", "EUR")
	_, _ = cartSvc.AddItem(context.Background(), currentCart.ID, "", "var-1", 1, cartApp.AddItemOptions{})
	h := storefront.NewStorefrontHandler(engine, repo, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(variants, cartSvc)

	form := url.Values{"variant_id": {"var-1"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/cart/remove", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(&http.Cookie{Name: "shopanda_storefront_cart", Value: currentCart.ID})
	newStorefrontRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Your cart is empty.") {
		t.Fatalf("body missing empty message: %s", body)
	}
}

func storefrontCSRFToken(t *testing.T, h *storefront.StorefrontHandler) (token string, cookies []*http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/storefront/csrf", nil)
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("csrf status = %d body=%s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&env); err != nil {
		t.Fatalf("csrf decode: %v", err)
	}
	if env.Data.CSRFToken == "" {
		t.Fatal("empty csrf_token")
	}
	return env.Data.CSRFToken, rec.Result().Cookies()
}

func TestStorefrontHandler_JSONCartAdd_SetsCookieAndCounts(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	token, cookies := storefrontCSRFToken(t, h)
	body := `{"variant_id":"var-1","quantity":2}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/storefront/cart/items", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(httpshared.CSRFHeaderName, token)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"total_quantity":2`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "cart_id") {
		t.Fatal("JSON add must not expose cart_id")
	}
	var cartCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "shopanda_storefront_cart" {
			cartCookie = c
			break
		}
	}
	if cartCookie == nil {
		t.Fatal("expected storefront cart cookie")
	}
	countRec := httptest.NewRecorder()
	countReq := httptest.NewRequest(http.MethodGet, "/fragments/cart-count", nil)
	countReq.AddCookie(cartCookie)
	newStorefrontRouter(h).ServeHTTP(countRec, countReq)
	if got := strings.TrimSpace(countRec.Body.String()); got != "Cart (2)" {
		t.Fatalf("cart count = %q", got)
	}
}

func TestStorefrontHandler_JSONCartAdd_RequiresCSRF(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/storefront/cart/items", strings.NewReader(`{"variant_id":"var-1"}`))
	req.Header.Set("Content-Type", "application/json")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if storefrontJSONErrorCode(t, rec) != "forbidden" {
		t.Fatalf("csrf error code = %s body=%s", storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
}

func TestStorefrontHandler_JSONCartAdd_RejectsMismatchedCSRF(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":1}`, storefrontJSONCartCall{CSRFToken: "deadbeef"})
	if rec.Code != http.StatusForbidden || storefrontJSONErrorCode(t, rec) != "forbidden" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
}

func TestStorefrontHandler_JSONCartAdd_RejectsFormBody(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	token, cookies := storefrontCSRFToken(t, h)
	form := url.Values{"variant_id": {"var-1"}}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/storefront/cart/items", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set(httpshared.CSRFHeaderName, token)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 body=%s", rec.Code, rec.Body.String())
	}
}

type storefrontJSONCartCall struct {
	CustomerID  string
	Cookies     []*http.Cookie
	ContentType string
	CSRFToken   string
	SkipCSRF    bool
}

func storefrontJSONCartRequest(t *testing.T, h *storefront.StorefrontHandler, method, path, body string, call storefrontJSONCartCall) *httptest.ResponseRecorder {
	t.Helper()
	token, cookies := storefrontCSRFToken(t, h)
	if call.CSRFToken != "" {
		token = call.CSRFToken
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" || call.ContentType != "" {
		ct := call.ContentType
		if ct == "" {
			ct = "application/json"
		}
		req.Header.Set("Content-Type", ct)
	}
	if !call.SkipCSRF {
		req.Header.Set(httpshared.CSRFHeaderName, token)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	for _, c := range call.Cookies {
		req.AddCookie(c)
	}
	if call.CustomerID != "" {
		req = testhelper.CustomerRequest(req, call.CustomerID)
	}
	newStorefrontRouter(h).ServeHTTP(rec, req)
	return rec
}

func parseStorefrontJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var env map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v body=%s", err, rec.Body.String())
	}
	return env
}

func storefrontJSONErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	env := parseStorefrontJSON(t, rec)
	errBody, _ := env["error"].(map[string]interface{})
	if errBody == nil {
		t.Fatalf("missing error envelope: %s", rec.Body.String())
	}
	code, _ := errBody["code"].(string)
	return code
}

func storefrontJSONErrorMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	env := parseStorefrontJSON(t, rec)
	errBody, _ := env["error"].(map[string]interface{})
	if errBody == nil {
		t.Fatalf("missing error envelope: %s", rec.Body.String())
	}
	msg, _ := errBody["message"].(string)
	return msg
}

func storefrontCartCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == "shopanda_storefront_cart" {
			return c
		}
	}
	t.Fatal("expected storefront cart cookie")
	return nil
}

func TestStorefrontHandler_JSONCartUpdateAndRemove(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	addRec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":2}`, storefrontJSONCartCall{})
	if addRec.Code != http.StatusOK {
		t.Fatalf("add status = %d body=%s", addRec.Code, addRec.Body.String())
	}
	cartCookie := storefrontCartCookie(t, addRec)

	updRec := storefrontJSONCartRequest(t, h, http.MethodPut, "/storefront/cart/items/var-1", `{"quantity":3}`, storefrontJSONCartCall{Cookies: []*http.Cookie{cartCookie}})
	if updRec.Code != http.StatusOK {
		t.Fatalf("update status = %d body=%s", updRec.Code, updRec.Body.String())
	}
	if !strings.Contains(updRec.Body.String(), `"total_quantity":3`) {
		t.Fatalf("update body = %s", updRec.Body.String())
	}

	delRec := storefrontJSONCartRequest(t, h, http.MethodDelete, "/storefront/cart/items/var-1", "", storefrontJSONCartCall{Cookies: []*http.Cookie{cartCookie}})
	if delRec.Code != http.StatusOK {
		t.Fatalf("remove status = %d body=%s", delRec.Code, delRec.Body.String())
	}
	if !strings.Contains(delRec.Body.String(), `"total_quantity":0`) {
		t.Fatalf("remove body = %s", delRec.Body.String())
	}
	if strings.Contains(delRec.Body.String(), "cart_id") {
		t.Fatal("JSON remove must not expose cart_id")
	}

	countRec := httptest.NewRecorder()
	countReq := httptest.NewRequest(http.MethodGet, "/fragments/cart-count", nil)
	countReq.AddCookie(cartCookie)
	newStorefrontRouter(h).ServeHTTP(countRec, countReq)
	if got := strings.TrimSpace(countRec.Body.String()); got != "Cart (0)" {
		t.Fatalf("cart count = %q", got)
	}
}

func TestStorefrontHandler_JSONCartUpdate_RequiresExistingCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := storefrontJSONCartRequest(t, h, http.MethodPut, "/storefront/cart/items/var-1", `{"quantity":2}`, storefrontJSONCartCall{})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 body=%s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_JSONCartUpdate_RequiresCSRF(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/storefront/cart/items/var-1", strings.NewReader(`{"quantity":2}`))
	req.Header.Set("Content-Type", "application/json")
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if storefrontJSONErrorCode(t, rec) != "forbidden" {
		t.Fatalf("csrf error code = %s body=%s", storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
}

func TestStorefrontHandler_JSONCSRF_NoStoreAndCookie(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/storefront/csrf", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}
	found := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == "shopanda_csrf" && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected shopanda_csrf Set-Cookie")
	}
	env := parseStorefrontJSON(t, rec)
	data := env["data"].(map[string]interface{})
	if data["csrf_token"] == "" {
		t.Fatal("missing data.csrf_token")
	}
}

func TestStorefrontHandler_JSONCartAdd_QuantityRules(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	omitted := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1"}`, storefrontJSONCartCall{})
	if omitted.Code != http.StatusOK {
		t.Fatalf("omitted quantity status = %d body=%s", omitted.Code, omitted.Body.String())
	}
	if !strings.Contains(omitted.Body.String(), `"total_quantity":1`) {
		t.Fatalf("omitted quantity body = %s", omitted.Body.String())
	}

	zero := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":0}`, storefrontJSONCartCall{})
	if zero.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, zero) != "validation" {
		t.Fatalf("quantity 0: status=%d code=%s body=%s", zero.Code, storefrontJSONErrorCode(t, zero), zero.Body.String())
	}
	if _, ok := findCookie(zero, "shopanda_storefront_cart"); ok {
		t.Fatal("quantity 0 must not mint a cart cookie")
	}

	neg := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":-2}`, storefrontJSONCartCall{})
	if neg.Code != http.StatusUnprocessableEntity {
		t.Fatalf("negative quantity status = %d", neg.Code)
	}

	nullQty := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":null}`, storefrontJSONCartCall{})
	if nullQty.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, nullQty) != "validation" {
		t.Fatalf("quantity null: status=%d code=%s body=%s", nullQty.Code, storefrontJSONErrorCode(t, nullQty), nullQty.Body.String())
	}
	if _, ok := findCookie(nullQty, "shopanda_storefront_cart"); ok {
		t.Fatal("quantity null must not mint a cart cookie")
	}
}

func TestStorefrontHandler_JSONCartAdd_RejectsTrailingJSON(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	for _, body := range []string{`{"variant_id":"var-1"}{"x":1}`, `{"variant_id":"var-1"}}`} {
		rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", body, storefrontJSONCartCall{})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("body %s status = %d, want 422 body=%s", body, rec.Code, rec.Body.String())
		}
		if _, ok := findCookie(rec, "shopanda_storefront_cart"); ok {
			t.Fatalf("trailing json %s must not mint a cart cookie", body)
		}
	}
}

func TestStorefrontHandler_JSONCartAdd_RejectsJSONP(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1"}`, storefrontJSONCartCall{ContentType: "application/jsonp"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422 body=%s", rec.Code, rec.Body.String())
	}
}

func TestStorefrontHandler_JSONCartUpdate_UnknownVariantAndZeroQty(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	addRec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":1}`, storefrontJSONCartCall{})
	cartCookie := storefrontCartCookie(t, addRec)

	zero := storefrontJSONCartRequest(t, h, http.MethodPut, "/storefront/cart/items/var-1", `{"quantity":0}`, storefrontJSONCartCall{Cookies: []*http.Cookie{cartCookie}})
	if zero.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, zero) != "validation" {
		t.Fatalf("qty 0 status=%d code=%s body=%s", zero.Code, storefrontJSONErrorCode(t, zero), zero.Body.String())
	}

	nullQty := storefrontJSONCartRequest(t, h, http.MethodPut, "/storefront/cart/items/var-1", `{"quantity":null}`, storefrontJSONCartCall{Cookies: []*http.Cookie{cartCookie}})
	if nullQty.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, nullQty) != "validation" {
		t.Fatalf("qty null status=%d code=%s body=%s", nullQty.Code, storefrontJSONErrorCode(t, nullQty), nullQty.Body.String())
	}
	if storefrontJSONErrorMessage(t, nullQty) != "quantity must be positive" {
		t.Fatalf("qty null message = %q", storefrontJSONErrorMessage(t, nullQty))
	}

	missing := storefrontJSONCartRequest(t, h, http.MethodPut, "/storefront/cart/items/no-such", `{"quantity":2}`, storefrontJSONCartCall{Cookies: []*http.Cookie{cartCookie}})
	if missing.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, missing) != "validation" {
		t.Fatalf("unknown variant status=%d code=%s body=%s", missing.Code, storefrontJSONErrorCode(t, missing), missing.Body.String())
	}
}

func TestStorefrontHandler_JSONCartRemove_RequiresCartAndCSRF(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, _, _ := newStorefrontCartService()
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	noCart := storefrontJSONCartRequest(t, h, http.MethodDelete, "/storefront/cart/items/var-1", "", storefrontJSONCartCall{})
	if noCart.Code != http.StatusNotFound {
		t.Fatalf("no cart status = %d body=%s", noCart.Code, noCart.Body.String())
	}

	noCSRF := storefrontJSONCartRequest(t, h, http.MethodDelete, "/storefront/cart/items/var-1", "", storefrontJSONCartCall{SkipCSRF: true})
	if noCSRF.Code != http.StatusForbidden || storefrontJSONErrorCode(t, noCSRF) != "forbidden" {
		t.Fatalf("no csrf status=%d code=%s body=%s", noCSRF.Code, storefrontJSONErrorCode(t, noCSRF), noCSRF.Body.String())
	}
}

func TestStorefrontHandler_JSONCartAdd_ExtensionErrors(t *testing.T) {
	reg := extensionapp.NewRegistry()
	max := int64(3)
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.print.design",
		Label:       "Print design",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetCartItem,
		StorageMode: domainext.StorageSnapshot,
		Validation:  domainext.Validation{Max: &max},
	}); err != nil {
		t.Fatal(err)
	}
	values := extensionapp.NewValueService(reg, newCartTestExtensionValueRepo())
	cartSvc, carts, prices := newStorefrontCartServiceWith(values, nil)
	prices.set("var-1", "EUR", 1500)
	engine := createTestTheme(t)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).WithCart(nil, cartSvc).WithExtensions(values)
	before := carts.count()

	unknown := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items",
		`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"missing.field","value":"x"}]}`, storefrontJSONCartCall{})
	if unknown.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, unknown) != "unknown_field_code" {
		t.Fatalf("unknown field status=%d code=%s body=%s", unknown.Code, storefrontJSONErrorCode(t, unknown), unknown.Body.String())
	}
	if _, ok := findCookie(unknown, "shopanda_storefront_cart"); ok {
		t.Fatal("unknown field must not mint a cart cookie")
	}
	if carts.count() != before {
		t.Fatalf("unknown field leftover carts = %d, want %d", carts.count(), before)
	}

	tooLong := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items",
		`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"acme.print.design","value":"toolong"}]}`, storefrontJSONCartCall{})
	if tooLong.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, tooLong) != "field_validation_failed" {
		t.Fatalf("field validation status=%d code=%s body=%s", tooLong.Code, storefrontJSONErrorCode(t, tooLong), tooLong.Body.String())
	}
	if _, ok := findCookie(tooLong, "shopanda_storefront_cart"); ok {
		t.Fatal("field validation must not mint a cart cookie")
	}
	if carts.count() != before {
		t.Fatalf("field validation leftover carts = %d, want %d", carts.count(), before)
	}

	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.print.secret",
		Label:       "Internal design id",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetCartItem,
		StorageMode: domainext.StorageSnapshot,
		Visibility:  domainext.VisibilityPrivate,
	}); err != nil {
		t.Fatal(err)
	}
	private := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items",
		`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"acme.print.secret","value":"x"}]}`, storefrontJSONCartCall{})
	if private.Code != http.StatusForbidden || storefrontJSONErrorCode(t, private) != "forbidden_private_field" {
		t.Fatalf("private field status=%d code=%s body=%s", private.Code, storefrontJSONErrorCode(t, private), private.Body.String())
	}
	if _, ok := findCookie(private, "shopanda_storefront_cart"); ok {
		t.Fatal("private field must not mint a cart cookie")
	}
	if carts.count() != before {
		t.Fatalf("private field leftover carts = %d, want %d", carts.count(), before)
	}

	okRec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items",
		`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"acme.print.design","value":"ok"}]}`, storefrontJSONCartCall{})
	if okRec.Code != http.StatusOK {
		t.Fatalf("valid extension status=%d body=%s", okRec.Code, okRec.Body.String())
	}
	if carts.count() != before+1 {
		t.Fatalf("success carts = %d, want %d (first persisted cart)", carts.count(), before+1)
	}
}

func TestStorefrontHandler_JSONCartAdd_ExistingEmptyGuestCartNotDiscarded(t *testing.T) {
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.print.design",
		Label:       "Print design",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetCartItem,
		StorageMode: domainext.StorageSnapshot,
	}); err != nil {
		t.Fatal(err)
	}
	values := extensionapp.NewValueService(reg, newCartTestExtensionValueRepo())
	cartSvc, carts, prices := newStorefrontCartServiceWith(values, nil)
	prices.set("var-1", "EUR", 1500)
	guest, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	engine := createTestTheme(t)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).WithCart(nil, cartSvc).WithExtensions(values)

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items",
		`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"missing.field","value":"x"}]}`,
		storefrontJSONCartCall{Cookies: []*http.Cookie{{Name: "shopanda_storefront_cart", Value: guest.ID}}})
	if rec.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, rec) != "unknown_field_code" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
	got, err := carts.FindByID(context.Background(), guest.ID)
	if err != nil || got == nil {
		t.Fatalf("existing empty guest cart was discarded: got=%v err=%v", got, err)
	}
	if carts.count() != 1 {
		t.Fatalf("carts = %d, want 1", carts.count())
	}
}

type failDeleteCartRepo struct {
	*storefrontCartRepoStub
	err error
}

func (r *failDeleteCartRepo) Delete(_ context.Context, _ string) error {
	if r.err != nil {
		return r.err
	}
	return fmt.Errorf("delete failed")
}

func (r *failDeleteCartRepo) DeleteEmptyGuestIfUnchanged(ctx context.Context, cartID string, expectedVersion int) (bool, error) {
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

func TestStorefrontHandler_JSONCartAdd_DiscardDeleteFailureLogs(t *testing.T) {
	carts := &failDeleteCartRepo{storefrontCartRepoStub: newStorefrontCartRepoStub(), err: fmt.Errorf("delete denied")}
	prices := newStorefrontPriceRepoStub()
	prices.set("var-1", "EUR", 1500)
	hookReg := hooks.NewRegistry(nil)
	if err := hookReg.Register(hooks.HookCartValidate, 100, "plugin.test", func(ctx *hooks.Context) error {
		hooks.AppendValidationIssue(ctx, extapi.CartValidationIssue{Code: "acme.blocked", Message: "not allowed"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	svcLog := logger.NewWithWriter(io.Discard, "error")
	pipeline := pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), pricing.NewFinalizeStep())
	vr, pr := cartApp.PermissiveCatalogRepos()
	cartSvc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, svcLog, event.NewBus(svcLog), nil, hookReg)
	engine := createTestTheme(t)
	var logs bytes.Buffer
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(nil, cartSvc).
		WithLog(logger.NewWithWriter(&logs, "error"))

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":1}`, storefrontJSONCartCall{})
	if rec.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, rec) != "cart_validation_failed" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
	if _, ok := findCookie(rec, "shopanda_storefront_cart"); ok {
		t.Fatal("failed discard must not mint a cart cookie")
	}
	if carts.count() != 1 {
		t.Fatalf("leftover carts = %d, want 1 after delete failure", carts.count())
	}
	if !strings.Contains(logs.String(), "storefront.cart.json.add.discard_failed") {
		t.Fatalf("missing discard_failed log: %s", logs.String())
	}
}

func TestStorefrontHandler_JSONCartAdd_BlockedByValidateHook(t *testing.T) {
	hookReg := hooks.NewRegistry(nil)
	if err := hookReg.Register(hooks.HookCartValidate, 100, "plugin.test", func(ctx *hooks.Context) error {
		hooks.AppendValidationIssue(ctx, extapi.CartValidationIssue{Code: "acme.blocked", Message: "not allowed"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	cartSvc, carts, prices := newStorefrontCartServiceWith(nil, hookReg)
	prices.set("var-1", "EUR", 1500)
	engine := createTestTheme(t)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).WithCart(nil, cartSvc)
	before := carts.count()

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":1}`, storefrontJSONCartCall{})
	if rec.Code != http.StatusUnprocessableEntity || storefrontJSONErrorCode(t, rec) != "cart_validation_failed" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
	if _, ok := findCookie(rec, "shopanda_storefront_cart"); ok {
		t.Fatal("blocked validate hook must not mint a cart cookie")
	}
	if carts.count() != before {
		t.Fatalf("hook leftover carts = %d, want %d", carts.count(), before)
	}
	if strings.Contains(rec.Body.String(), "cart_id") {
		t.Fatal("validation failure must not expose cart_id")
	}
	env := parseStorefrontJSON(t, rec)
	data, _ := env["data"].(map[string]interface{})
	if data == nil || data["validation_errors"] == nil {
		t.Fatalf("expected validation_errors, got %s", rec.Body.String())
	}
}

func TestStorefrontHandler_JSONCart_SignedInUsesCustomerCart(t *testing.T) {
	engine := createTestTheme(t)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	cartSvc, carts, prices := newStorefrontCartService()
	prices.set("var-1", "EUR", 1500)
	prices.set("var-2", "EUR", 1500)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), pdp, plp, newStorefrontSearchMock()).WithCart(nil, cartSvc)

	guestCart, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cartSvc.AddItem(context.Background(), guestCart.ID, "", "var-1", 1, cartApp.AddItemOptions{}); err != nil {
		t.Fatal(err)
	}
	custCart, err := cartSvc.CreateCart(context.Background(), "cust-1", "EUR")
	if err != nil {
		t.Fatal(err)
	}

	addRec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-2","quantity":2}`, storefrontJSONCartCall{
		CustomerID: "cust-1",
		Cookies:    []*http.Cookie{{Name: "shopanda_storefront_cart", Value: guestCart.ID}},
	})
	if addRec.Code != http.StatusOK {
		t.Fatalf("add status=%d body=%s", addRec.Code, addRec.Body.String())
	}
	if _, ok := findCookie(addRec, "shopanda_storefront_cart"); ok {
		t.Fatal("signed-in add must not set a guest cart cookie")
	}

	gotCust, err := carts.FindByID(context.Background(), custCart.ID)
	if err != nil || gotCust == nil || gotCust.TotalQuantity() != 2 {
		t.Fatalf("customer cart qty = %+v err=%v", gotCust, err)
	}
	gotGuest, err := carts.FindByID(context.Background(), guestCart.ID)
	if err != nil || gotGuest == nil || gotGuest.TotalQuantity() != 1 {
		t.Fatalf("guest cart should be unchanged, got %+v err=%v", gotGuest, err)
	}

	updRec := storefrontJSONCartRequest(t, h, http.MethodPut, "/storefront/cart/items/var-2", `{"quantity":4}`, storefrontJSONCartCall{
		CustomerID: "cust-1",
		Cookies:    []*http.Cookie{{Name: "shopanda_storefront_cart", Value: guestCart.ID}},
	})
	if updRec.Code != http.StatusOK || !strings.Contains(updRec.Body.String(), `"total_quantity":4`) {
		t.Fatalf("update status=%d body=%s", updRec.Code, updRec.Body.String())
	}

	delRec := storefrontJSONCartRequest(t, h, http.MethodDelete, "/storefront/cart/items/var-2", "", storefrontJSONCartCall{
		CustomerID: "cust-1",
		Cookies:    []*http.Cookie{{Name: "shopanda_storefront_cart", Value: guestCart.ID}},
	})
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"total_quantity":0`) {
		t.Fatalf("remove status=%d body=%s", delRec.Code, delRec.Body.String())
	}
	gotGuest, _ = carts.FindByID(context.Background(), guestCart.ID)
	if gotGuest.TotalQuantity() != 1 {
		t.Fatalf("guest cart mutated: qty=%d", gotGuest.TotalQuantity())
	}
}

func TestStorefrontHandler_JSONCartAdd_UnexpectedErrorIsGeneric500(t *testing.T) {
	carts := &failExistingSaveRepo{storefrontCartRepoStub: newStorefrontCartRepoStub()}
	prices := newStorefrontPriceRepoStub()
	prices.set("var-1", "EUR", 1500)
	svcLog := logger.NewWithWriter(io.Discard, "error")
	pipeline := pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), pricing.NewFinalizeStep())
	vr, pr := cartApp.PermissiveCatalogRepos()
	cartSvc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, svcLog, event.NewBus(svcLog), nil, nil)
	engine := createTestTheme(t)
	var logs bytes.Buffer
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).
		WithCart(nil, cartSvc).
		WithLog(logger.NewWithWriter(&logs, "error"))
	before := carts.count()

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":1}`, storefrontJSONCartCall{})
	if rec.Code != http.StatusInternalServerError || storefrontJSONErrorCode(t, rec) != "internal" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "cart_id") || strings.Contains(body, "disk full") {
		t.Fatalf("500 must not leak internals: %s", body)
	}
	if _, ok := findCookie(rec, "shopanda_storefront_cart"); ok {
		t.Fatal("unexpected add failure must not mint a cart cookie")
	}
	if carts.count() != before {
		t.Fatalf("500 leftover carts = %d, want %d", carts.count(), before)
	}
	if !strings.Contains(logs.String(), "storefront.cart.json.add.failed") {
		t.Fatalf("missing add.failed log: %s", logs.String())
	}
}

type conflictSaveRepo struct {
	*storefrontCartRepoStub
}

func (r *conflictSaveRepo) Save(ctx context.Context, c *domainCart.Cart) error {
	if _, exists := r.carts[c.ID]; exists {
		return apperror.Conflict("cart was modified concurrently")
	}
	return r.storefrontCartRepoStub.Save(ctx, c)
}

func TestStorefrontHandler_JSONCartAdd_ConflictIs409(t *testing.T) {
	carts := &conflictSaveRepo{storefrontCartRepoStub: newStorefrontCartRepoStub()}
	prices := newStorefrontPriceRepoStub()
	prices.set("var-1", "EUR", 1500)
	svcLog := logger.NewWithWriter(io.Discard, "error")
	pipeline := pricing.NewPipeline(appPricing.NewBasePriceStepLegacy(prices), pricing.NewFinalizeStep())
	vr, pr := cartApp.PermissiveCatalogRepos()
	cartSvc := cartApp.NewService(carts, prices, nil, nil, vr, pr, cartApp.EmptyBundleComponents(), cartApp.PermissiveStock(), pipeline, svcLog, event.NewBus(svcLog), nil, nil)
	guest, err := cartSvc.CreateCart(context.Background(), "", "EUR")
	if err != nil {
		t.Fatal(err)
	}
	engine := createTestTheme(t)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).WithCart(nil, cartSvc)

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items", `{"variant_id":"var-1","quantity":1}`, storefrontJSONCartCall{
		Cookies: []*http.Cookie{{Name: "shopanda_storefront_cart", Value: guest.ID}},
	})
	if rec.Code != http.StatusConflict || storefrontJSONErrorCode(t, rec) != "conflict" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
}

func findCookie(rec *httptest.ResponseRecorder, name string) (*http.Cookie, bool) {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c, true
		}
	}
	return nil, false
}

func TestStorefrontHandler_JSONCartAdd_PluginOnlyFieldForbidden(t *testing.T) {
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.print.design",
		Label:       "Print design",
		Type:        domainext.FieldTypeString,
		Scope:       domainext.TargetCartItem,
		StorageMode: domainext.StorageSnapshot,
		Access:      domainext.Access{PluginOnlyWrite: true},
	}); err != nil {
		t.Fatal(err)
	}
	values := extensionapp.NewValueService(reg, newCartTestExtensionValueRepo())
	cartSvc, carts, prices := newStorefrontCartServiceWith(values, nil)
	prices.set("var-1", "EUR", 1500)
	engine := createTestTheme(t)
	h := storefront.NewStorefrontHandler(engine, &mockStorefrontRepo{}, newStorefrontCategoryMock(), composition.NewPipeline[composition.ProductContext](), composition.NewPipeline[composition.ListingContext](), newStorefrontSearchMock()).WithCart(nil, cartSvc).WithExtensions(values)
	before := carts.count()

	rec := storefrontJSONCartRequest(t, h, http.MethodPost, "/storefront/cart/items",
		`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"acme.print.design","value":"d1"}]}`, storefrontJSONCartCall{})
	if rec.Code != http.StatusForbidden || storefrontJSONErrorCode(t, rec) != "forbidden_plugin_only_field" {
		t.Fatalf("status=%d code=%s body=%s", rec.Code, storefrontJSONErrorCode(t, rec), rec.Body.String())
	}
	if carts.count() != before {
		t.Fatalf("leftover carts = %d, want %d", carts.count(), before)
	}
}
