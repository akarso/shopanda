package storefront_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/translation"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

// PR-1957b: order JSON carries value_label beside value for enum fields
// (the admin order view reads the same response).
func TestOrderHandler_EnumValueLabel(t *testing.T) {
	repo := newStubOrderRepo()
	o, err := order.NewOrder("ord-1", "cust-1", "ada@example.com", "EUR", []order.Item{
		mustOrderItem(t, "var-1", "SKU-1", "Widget", 1, 1000),
	})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	repo.orders["ord-1"] = &o
	reg := extensionapp.NewRegistry()
	for _, def := range []domainext.FieldDef{
		{
			Code: "acme.gift.wrap", Label: "Wrap", Type: domainext.FieldTypeEnum,
			Scope: domainext.TargetOrderItem, StorageMode: domainext.StorageSnapshot,
			Validation: domainext.Validation{
				Options:      []string{"red"},
				OptionLabels: map[string]domainext.OptionLabel{"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}}},
			},
		},
		{Code: "acme.gift.message", Label: "Message", Type: domainext.FieldTypeString, Scope: domainext.TargetOrderItem, StorageMode: domainext.StorageSnapshot},
	} {
		if err := reg.Register(def); err != nil {
			t.Fatalf("register: %v", err)
		}
	}
	extRepo := newOrderTestExtensionValueRepo()
	red, msg := "red", "Hello"
	target := domainext.OrderItemTarget("ord-1", "var-1")
	extRepo.values[orderTestExtKey(target, "acme.gift.wrap")] = domainext.Value{FieldCode: "acme.gift.wrap", TargetType: target.Type, TargetID: target.ID, Payload: domainext.ValuePayload{StringValue: &red}}
	extRepo.values[orderTestExtKey(target, "acme.gift.message")] = domainext.Value{FieldCode: "acme.gift.message", TargetType: target.Type, TargetID: target.ID, Payload: domainext.ValuePayload{StringValue: &msg}}
	handler := storefront.NewOrderHandler(repo, extensionapp.NewValueService(reg, extRepo))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/orders/{orderId}", storefront.RequireAuth()(handler.Get()))
	mux.Handle("GET /api/v1/orders", storefront.RequireAuth()(handler.List()))

	for lang, want := range map[string]string{"pl": "Czerwony", "en": "Red"} {
		for _, path := range []string{"/api/v1/orders/ord-1", "/api/v1/orders"} {
			rec := httptest.NewRecorder()
			req := testhelper.CustomerRequest(httptest.NewRequest("GET", path, nil), "cust-1")
			req = req.WithContext(translation.WithLanguage(req.Context(), lang))
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d; body: %s", path, rec.Code, rec.Body.String())
			}
			var body struct {
				Data struct {
					Order  *orderJSON  `json:"order"`
					Orders []orderJSON `json:"orders"`
				} `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			ord := body.Data.Order
			if ord == nil && len(body.Data.Orders) == 1 {
				ord = &body.Data.Orders[0]
			}
			if ord == nil || len(ord.Items) != 1 {
				t.Fatalf("%s body = %s", path, rec.Body.String())
			}
			byCode := map[string]map[string]interface{}{}
			for _, ext := range ord.Items[0].Extensions {
				byCode[ext["field_code"].(string)] = ext
			}
			if ext := byCode["acme.gift.wrap"]; ext["value"] != "red" || ext["value_label"] != want {
				t.Fatalf("%s %s wrap = %+v, want %q", path, lang, ext, want)
			}
			if _, has := byCode["acme.gift.message"]["value_label"]; has {
				t.Fatalf("string field has value_label: %+v", byCode["acme.gift.message"])
			}
		}
	}
}

type orderJSON struct {
	Items []struct {
		Extensions []map[string]interface{} `json:"extensions"`
	} `json:"items"`
}
