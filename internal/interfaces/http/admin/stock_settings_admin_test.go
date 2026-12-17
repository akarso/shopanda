package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type fakeStockRules struct {
	shop    appinventory.ShopStockSettings
	product map[string]inventory.ProductStockSettings
}

func (f *fakeStockRules) Shop(context.Context) (appinventory.ShopStockSettings, error) {
	return f.shop, nil
}
func (f *fakeStockRules) SaveShop(_ context.Context, s appinventory.ShopStockSettings) error {
	f.shop = s
	return nil
}
func (f *fakeStockRules) Product(_ context.Context, id string) (inventory.ProductStockSettings, error) {
	return f.product[id], nil
}
func (f *fakeStockRules) SaveProduct(_ context.Context, s inventory.ProductStockSettings) error {
	f.product[s.ProductID] = s
	return nil
}

func stockSettingsHandler(rules *fakeStockRules) *admin.StockSettingsAdminHandler {
	products := &mockAdminProductRepo{findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
		if id != "p1" {
			return nil, nil
		}
		return &catalog.Product{ID: "p1"}, nil
	}}
	return admin.NewStockSettingsAdminHandler(rules, products, adminapp.NewAuditor(logger.New("error")))
}

func TestStockSettingsAdmin_Shop(t *testing.T) {
	rules := &fakeStockRules{product: map[string]inventory.ProductStockSettings{}}
	h := stockSettingsHandler(rules)

	rec := httptest.NewRecorder()
	h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings", strings.NewReader(`{"backorders":"maybe"}`)))
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid mode status = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings", strings.NewReader(`{"backorders":"allow"}`)))
	if rec.Code != http.StatusOK || !rules.shop.Backorders {
		t.Fatalf("allow: status %d, saved %+v", rec.Code, rules.shop)
	}
	rec = httptest.NewRecorder()
	h.GetShop()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/stock-settings", nil))
	if !strings.Contains(rec.Body.String(), `"backorders":"allow"`) {
		t.Fatalf("get body = %s", rec.Body.String())
	}
}

func TestStockSettingsAdmin_Product(t *testing.T) {
	rules := &fakeStockRules{product: map[string]inventory.ProductStockSettings{}}
	h := stockSettingsHandler(rules)

	put := func(id, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/"+id+"/stock-settings", strings.NewReader(body))
		req.SetPathValue("id", id)
		rec := httptest.NewRecorder()
		h.UpdateProduct()(rec, req)
		return rec
	}
	if rec := put("missing", `{"backorders":"allow"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing product status = %d", rec.Code)
	}
	if rec := put("p1", `{"backorders":"allow","backorder_limit":-1}`); rec.Code == http.StatusOK {
		t.Fatal("negative limit accepted")
	}
	if rec := put("p1", `{"backorders":"allow","backorder_limit":4}`); rec.Code != http.StatusOK {
		t.Fatalf("save status = %d: %s", rec.Code, rec.Body.String())
	}
	saved := rules.product["p1"]
	if saved.Backorders != inventory.BackorderAllow || saved.BackorderLimit == nil || *saved.BackorderLimit != 4 {
		t.Fatalf("saved = %+v", saved)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/p1/stock-settings", nil)
	req.SetPathValue("id", "p1")
	rec := httptest.NewRecorder()
	h.GetProduct()(rec, req)
	var body struct {
		Data struct {
			Backorders     string `json:"backorders"`
			BackorderLimit *int   `json:"backorder_limit"`
			Shop           struct {
				Backorders string `json:"backorders"`
			} `json:"shop"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.Backorders != "allow" || body.Data.BackorderLimit == nil || *body.Data.BackorderLimit != 4 || body.Data.Shop.Backorders != "refuse" {
		t.Fatalf("get = %+v", body.Data)
	}
}

// PR-1982b: the shop default and the product choice for stock tracking.
func TestStockSettingsAdmin_TrackStock(t *testing.T) {
	rules := &fakeStockRules{shop: appinventory.ShopStockSettings{TrackStock: true, BackInStock: true}, product: map[string]inventory.ProductStockSettings{}}
	h := stockSettingsHandler(rules)

	putShop := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings", strings.NewReader(body)))
		return rec
	}
	if rec := putShop(`{"backorders":"refuse"}`); rec.Code != http.StatusOK || !rules.shop.TrackStock || !rules.shop.BackInStock {
		t.Fatalf("omitted: status %d, saved %+v; want tracking kept", rec.Code, rules.shop)
	}
	rec := putShop(`{"backorders":"refuse","track_stock":false}`)
	if rec.Code != http.StatusOK || rules.shop.TrackStock {
		t.Fatalf("off: status %d, saved %+v", rec.Code, rules.shop)
	}
	if !strings.Contains(rec.Body.String(), `"track_stock":false`) {
		t.Fatalf("put body = %s", rec.Body.String())
	}
	if rec := putShop(`{"backorders":"refuse","track_stock":true}`); rec.Code != http.StatusOK || !rules.shop.TrackStock {
		t.Fatalf("on: status %d, saved %+v", rec.Code, rules.shop)
	}
	rec = httptest.NewRecorder()
	h.GetShop()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/stock-settings", nil))
	if !strings.Contains(rec.Body.String(), `"track_stock":true`) {
		t.Fatalf("get body = %s", rec.Body.String())
	}

	putProduct := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/p1/stock-settings", strings.NewReader(body))
		req.SetPathValue("id", "p1")
		rec := httptest.NewRecorder()
		h.UpdateProduct()(rec, req)
		return rec
	}
	if rec := putProduct(`{"track_stock":"maybe"}`); rec.Code == http.StatusOK {
		t.Fatal("unknown track_stock accepted")
	}
	rec = putProduct(`{"track_stock":" off "}`)
	if rec.Code != http.StatusOK || rules.product["p1"].TrackStock != inventory.TrackStockOff {
		t.Fatalf("off: status %d, saved %+v", rec.Code, rules.product["p1"])
	}
	if !strings.Contains(rec.Body.String(), `"track_stock":"off"`) {
		t.Fatalf("put body = %s", rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/p1/stock-settings", nil)
	req.SetPathValue("id", "p1")
	rec = httptest.NewRecorder()
	h.GetProduct()(rec, req)
	var body struct {
		Data struct {
			TrackStock string `json:"track_stock"`
			Shop       struct {
				TrackStock *bool `json:"track_stock"`
			} `json:"shop"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.TrackStock != "off" || body.Data.Shop.TrackStock == nil || !*body.Data.Shop.TrackStock {
		t.Fatalf("get = %+v", body.Data)
	}
	if rec := putProduct(`{}`); rec.Code != http.StatusOK || rules.product["p1"].TrackStock != inventory.TrackStockInherit {
		t.Fatalf("omitted: status %d, saved %+v; want use shop", rec.Code, rules.product["p1"])
	}
}

// PR-1983c: in_stock_filter is read back, set, refused when unknown, and
// omitted keeps it (empty to the service).
func TestStockSettingsAdmin_InStockFilter(t *testing.T) {
	rules := &fakeStockRules{shop: appinventory.ShopStockSettings{InStockFilter: inventory.InStockFilterHide}, product: map[string]inventory.ProductStockSettings{}}
	h := stockSettingsHandler(rules)
	rec := httptest.NewRecorder()
	h.GetShop()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/stock-settings", nil))
	if !strings.Contains(rec.Body.String(), `"in_stock_filter":"hide"`) {
		t.Fatalf("get body = %s", rec.Body.String())
	}
	putShop := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings", strings.NewReader(body)))
		return rec
	}
	if rec := putShop(`{"backorders":"refuse","in_stock_filter":"off"}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `in stock filter must be`) || rules.shop.InStockFilter != inventory.InStockFilterHide {
		t.Fatalf("unknown: status %d, body %s, saved %+v", rec.Code, rec.Body.String(), rules.shop)
	}
	if rec := putShop(`{"backorders":"refuse","in_stock_filter":" on "}`); rec.Code != http.StatusOK || rules.shop.InStockFilter != inventory.InStockFilterOn || !strings.Contains(rec.Body.String(), `"in_stock_filter":"on"`) {
		t.Fatalf("on: status %d, saved %+v", rec.Code, rules.shop)
	}
	if rec := putShop(`{"backorders":"refuse"}`); rec.Code != http.StatusOK || rules.shop.InStockFilter != "" {
		t.Fatalf("omitted: status %d, saved %+v; want empty (keep)", rec.Code, rules.shop)
	}
}
