package admin_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

// PR-1983: zero stock display on the shop and product stock settings.
func TestStockSettingsAdmin_ZeroStockDisplay(t *testing.T) {
	rules := &fakeStockRules{product: map[string]inventory.ProductStockSettings{}}
	h := stockSettingsHandler(rules)

	rec := httptest.NewRecorder()
	h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings",
		strings.NewReader(`{"backorders":"refuse","zero_stock_display":"sometimes"}`)))
	if rec.Code == http.StatusOK {
		t.Fatalf("unknown display accepted: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.UpdateShop()(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/stock-settings",
		strings.NewReader(`{"backorders":"refuse","zero_stock_display":"hide"}`)))
	if rec.Code != http.StatusOK || rules.shop.ZeroStockDisplay != inventory.ZeroStockHide {
		t.Fatalf("hide: status %d, saved %+v", rec.Code, rules.shop)
	}
	if !strings.Contains(rec.Body.String(), `"zero_stock_display":"hide"`) {
		t.Fatalf("shop body = %s", rec.Body.String())
	}

	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/p1/stock-settings",
		strings.NewReader(`{"backorders":"","backorder_limit":null,"zero_stock_display":"show_zero"}`))
	req.SetPathValue("id", "p1")
	rec = httptest.NewRecorder()
	h.UpdateProduct()(rec, req)
	if rec.Code != http.StatusOK || rules.product["p1"].ZeroStockDisplay != inventory.ZeroStockShowZero {
		t.Fatalf("product show_zero: status %d body %s saved %+v", rec.Code, rec.Body.String(), rules.product["p1"])
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/products/p1/stock-settings", nil)
	req.SetPathValue("id", "p1")
	rec = httptest.NewRecorder()
	h.GetProduct()(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, `"zero_stock_display":"show_zero"`) || !strings.Contains(body, `"zero_stock_display":"hide"`) {
		t.Fatalf("product get body = %s", body)
	}
}
