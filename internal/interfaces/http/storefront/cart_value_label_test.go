package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domainCart "github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

// PR-1957b: cart JSON carries value_label beside value for enum fields.
func TestCartHandler_EnumValueLabel(t *testing.T) {
	cases := []struct {
		name string
		ctx  func(context.Context) context.Context
		red  string
	}{
		{"request pl", func(c context.Context) context.Context { return translation.WithLanguage(c, "pl") }, "Czerwony"},
		{"store pl", func(c context.Context) context.Context { return store.WithStore(c, &store.Store{Language: "pl"}) }, "Czerwony"},
		{"request en", func(c context.Context) context.Context { return translation.WithLanguage(c, "en") }, "Red"},
		{"none", func(c context.Context) context.Context { return c }, "Red"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			carts, prices, _, mux := cartExtensionSetup(t)
			prices.set("var-1", "EUR", 1000)
			prices.set("var-2", "EUR", 1000)
			c, _ := domainCart.NewCart("cart-1", "EUR")
			c.SetCustomerID("cust-1")
			carts.Save(context.Background(), &c)
			add := func(body string) {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", "/api/v1/carts/cart-1/items", strings.NewReader(body))
				req = testhelper.CustomerRequest(req, "cust-1")
				req = req.WithContext(tc.ctx(req.Context()))
				mux.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
				}
			}
			add(`{"variant_id":"var-1","quantity":1,"extensions":[{"field_code":"acme.gift.wrap","value":"red"},{"field_code":"acme.gift.message","value":"Hello"}]}`)
			add(`{"variant_id":"var-2","quantity":1,"extensions":[{"field_code":"acme.gift.wrap","value":"gold, matte"}]}`)

			rec := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "/api/v1/carts/cart-1", nil)
			req = testhelper.CustomerRequest(req, "cust-1")
			req = req.WithContext(tc.ctx(req.Context()))
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("get status = %d; body: %s", rec.Code, rec.Body.String())
			}
			got := map[string]map[string]interface{}{}
			cart := parseCartBody(t, rec)["data"].(map[string]interface{})["cart"].(map[string]interface{})
			for _, it := range cart["items"].([]interface{}) {
				item := it.(map[string]interface{})
				for _, e := range item["extensions"].([]interface{}) {
					ext := e.(map[string]interface{})
					got[item["variant_id"].(string)+"/"+ext["field_code"].(string)] = ext
				}
			}
			if ext := got["var-1/acme.gift.wrap"]; ext["value"] != "red" || ext["value_label"] != tc.red {
				t.Fatalf("red = %+v, want label %q", ext, tc.red)
			}
			if ext := got["var-2/acme.gift.wrap"]; ext["value"] != "gold, matte" || ext["value_label"] != "gold, matte" {
				t.Fatalf("unlabeled = %+v", ext)
			}
			if ext, ok := got["var-1/acme.gift.message"]; !ok || ext["value"] != "Hello" {
				t.Fatalf("message = %+v", ext)
			} else if _, has := ext["value_label"]; has {
				t.Fatalf("string field has value_label: %+v", ext)
			}
		})
	}
}
