package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

type fixedWaiting struct{}

func (fixedWaiting) Waiting(context.Context, string) (inventory.BackInStockWaiting, error) {
	return inventory.BackInStockWaiting{Confirmed: 3, Pending: 1}, nil
}

// PR-1984: shop switch (omitted = keep), product "off", waiting counts.
func TestStockSettingsAdmin_BackInStock(t *testing.T) {
	rules := &fakeStockRules{product: map[string]inventory.ProductStockSettings{}}
	h := stockSettingsHandler(rules).WithBackInStockWaiting(fixedWaiting{})

	rec := httptest.NewRecorder()
	h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings",
		strings.NewReader(`{"backorders":"refuse","back_in_stock":true}`)))
	if rec.Code != http.StatusOK || !rules.shop.BackInStock || !strings.Contains(rec.Body.String(), `"back_in_stock":true`) {
		t.Fatalf("on: %d %s %+v", rec.Code, rec.Body.String(), rules.shop)
	}
	rec = httptest.NewRecorder()
	h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings",
		strings.NewReader(`{"backorders":"allow"}`)))
	if rec.Code != http.StatusOK || !rules.shop.BackInStock {
		t.Fatalf("omitted must keep the switch: %+v", rules.shop)
	}

	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/p1/stock-settings",
		strings.NewReader(`{"backorders":"","backorder_limit":null,"zero_stock_display":"","back_in_stock":"off"}`))
	req.SetPathValue("id", "p1")
	rec = httptest.NewRecorder()
	h.UpdateProduct()(rec, req)
	if rec.Code != http.StatusOK || rules.product["p1"].BackInStock != inventory.BackInStockOff {
		t.Fatalf("product off: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/p1/stock-settings", nil)
	req.SetPathValue("id", "p1")
	rec = httptest.NewRecorder()
	h.GetProduct()(rec, req)
	if !strings.Contains(rec.Body.String(), `"back_in_stock_waiting":{"confirmed":3,"pending":1}`) {
		t.Fatalf("get body = %s", rec.Body.String())
	}
}
