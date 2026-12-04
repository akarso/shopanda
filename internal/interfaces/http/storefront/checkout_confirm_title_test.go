package storefront_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/logger"
)

func TestStorefrontCheckout_ConfirmAttachRendersCatalogTitle(t *testing.T) {
	products := &confirmTitleProducts{byID: map[string]*catalog.Product{
		"p-mouse": {ID: "p-mouse", Name: "Wireless Mouse", Status: catalog.StatusActive, Type: catalog.TypeSimple},
	}}
	variants := &confirmTitleVariants{byID: map[string]*catalog.Variant{
		"var-mouse": {ID: "var-mouse", ProductID: "p-mouse", SKU: "MOUSE-BLK", Name: "Black"},
	}}
	body := getConfirmPage(t, products, variants, nil)
	if !strings.Contains(body, "<strong>Wireless Mouse</strong>") || !strings.Contains(body, "Black · Qty 1") || !strings.Contains(body, "Reference ord-mouse") {
		t.Fatalf("confirm title:\n%s", body)
	}
	if strings.Contains(body, "MOUSE-BLK") || strings.Contains(body, "Order #ord-mouse") {
		t.Fatal("confirm still leads with the SKU or the order id")
	}
	if products.findByID != 0 || variants.findByID != 0 || products.batch != 1 || variants.batch != 1 {
		t.Fatalf("lookups products batch=%d find=%d variants batch=%d find=%d", products.batch, products.findByID, variants.batch, variants.findByID)
	}
}

func TestStorefrontCheckout_ConfirmTitleLookupErrorKeepsSnapshot(t *testing.T) {
	products := &confirmTitleProducts{}
	variants := &confirmTitleVariants{err: errors.New("variants down")}
	assertConfirmSnapshotTitle(t, products, variants)
}

func TestStorefrontCheckout_ConfirmProductLookupErrorKeepsSnapshot(t *testing.T) {
	products := &confirmTitleProducts{err: errors.New("products down")}
	variants := &confirmTitleVariants{byID: map[string]*catalog.Variant{
		"var-mouse": {ID: "var-mouse", ProductID: "p-mouse", SKU: "MOUSE-BLK", Name: "Black"},
	}}
	assertConfirmSnapshotTitle(t, products, variants)
}

func assertConfirmSnapshotTitle(t *testing.T, products catalog.ProductRepository, variants catalog.VariantRepository) {
	t.Helper()
	var logs bytes.Buffer
	body := getConfirmPage(t, products, variants, logger.NewWithWriter(&logs, "error"))
	if !strings.Contains(body, "<strong>Black</strong>") || strings.Contains(body, "Wireless Mouse") {
		t.Fatalf("snapshot title:\n%s", body)
	}
	if !strings.Contains(logs.String(), "storefront.checkout.confirm_product_titles_failed") {
		t.Fatalf("log = %s", logs.String())
	}
}

func getConfirmPage(t *testing.T, products catalog.ProductRepository, variants catalog.VariantRepository, log logger.Logger) string {
	t.Helper()
	item, err := order.NewItem("var-mouse", "MOUSE-BLK", "Black", 1, shared.MustNewMoney(4999, "PLN"))
	if err != nil {
		t.Fatal(err)
	}
	placed, err := order.NewOrder("ord-mouse", "", "ada@example.com", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	orders := newStorefrontAccountOrderRepoStub()
	orders.byID[placed.ID] = &placed
	h := withCheckoutFlash(storefront.NewStorefrontHandler(
		loadDefaultTheme(t), products, newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithAccount(nil, orders, &storefrontAccountDeleterStub{}).WithCart(variants, nil))
	if log != nil {
		h = h.WithLog(log)
	}
	flash := signCheckoutFlashCookie(t, map[string]interface{}{
		"order_id": "ord-mouse", "status": "pending", "total_text": "PLN 49.99",
		"notice": "Placed", "continue_url": "/products", "guest_email": "ada@example.com",
		"exp": time.Now().UTC().Add(10 * time.Minute).Unix(),
	})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/checkout/confirm", nil)
	req.AddCookie(&http.Cookie{Name: "shopanda_checkout_placed", Value: flash})
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

type confirmTitleVariants struct {
	byID     map[string]*catalog.Variant
	err      error
	batch    int
	findByID int
}

func (s *confirmTitleVariants) FindByIDs(_ context.Context, ids []string) (map[string]*catalog.Variant, error) {
	s.batch++
	if s.err != nil {
		return nil, s.err
	}
	out := map[string]*catalog.Variant{}
	for _, id := range ids {
		if v := s.byID[id]; v != nil {
			out[id] = v
		}
	}
	return out, nil
}
func (s *confirmTitleVariants) FindByID(context.Context, string) (*catalog.Variant, error) {
	s.findByID++
	return nil, errors.New("FindByID should not run when FindByIDs is available")
}
func (confirmTitleVariants) FindBySKU(context.Context, string) (*catalog.Variant, error) {
	return nil, nil
}
func (confirmTitleVariants) FindBySKUs(context.Context, []string) (map[string]*catalog.Variant, error) {
	return nil, nil
}
func (confirmTitleVariants) ListByProductID(context.Context, string, int, int) ([]catalog.Variant, error) {
	return nil, nil
}
func (confirmTitleVariants) ListByProductIDs(context.Context, []string, int) (map[string][]catalog.Variant, error) {
	return nil, nil
}
func (confirmTitleVariants) Create(context.Context, *catalog.Variant) error { return nil }
func (confirmTitleVariants) Update(context.Context, *catalog.Variant) error { return nil }

type confirmTitleProducts struct {
	byID     map[string]*catalog.Product
	err      error
	batch    int
	findByID int
}

func (s *confirmTitleProducts) ListByIDs(_ context.Context, ids []string) (map[string]*catalog.Product, error) {
	s.batch++
	if s.err != nil {
		return nil, s.err
	}
	out := map[string]*catalog.Product{}
	for _, id := range ids {
		if p := s.byID[id]; p != nil {
			out[id] = p
		}
	}
	return out, nil
}
func (s *confirmTitleProducts) FindByID(context.Context, string) (*catalog.Product, error) {
	s.findByID++
	return nil, errors.New("FindByID should not run when ListByIDs is available")
}
func (confirmTitleProducts) FindBySlug(context.Context, string) (*catalog.Product, error) {
	return nil, nil
}
func (confirmTitleProducts) List(context.Context, catalog.ListFilter) ([]catalog.Product, error) {
	return nil, nil
}
func (confirmTitleProducts) FindByCategoryID(context.Context, string, int, int) ([]catalog.Product, error) {
	return nil, nil
}
func (confirmTitleProducts) Create(context.Context, *catalog.Product) error { return nil }
func (confirmTitleProducts) Update(context.Context, *catalog.Product) error { return nil }
