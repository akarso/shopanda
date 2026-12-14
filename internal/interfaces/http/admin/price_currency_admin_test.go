package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
)

type fakeCurrencyRelabeler struct {
	mix        []pricing.CurrencyMix
	result     pricing.CurrencyRelabelResult
	mixScope   *pricing.CurrencyRelabelScope
	relabelled *pricing.CurrencyRelabelScope
}

func (f *fakeCurrencyRelabeler) CurrencyMix(_ context.Context, scope pricing.CurrencyRelabelScope) ([]pricing.CurrencyMix, error) {
	f.mixScope = &scope
	return f.mix, nil
}

func (f *fakeCurrencyRelabeler) RelabelCurrency(_ context.Context, scope pricing.CurrencyRelabelScope) (pricing.CurrencyRelabelResult, error) {
	f.relabelled = &scope
	return f.result, nil
}

func priceCurrencyStores(isDefault bool) *mockStoreAdminRepo {
	now := time.Now()
	return &mockStoreAdminRepo{
		findByIDFn: func(_ context.Context, id string) (*store.Store, error) {
			if id != "s-1" {
				return nil, nil
			}
			return store.NewStoreFromDB("s-1", "pl", "Polska", "PLN", "PL", "pl", "", isDefault, now, now), nil
		},
	}
}

func newPriceCurrencyMux(h *admin.PriceCurrencyAdminHandler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/stores/{id}/price-currency", h.Mix())
	mux.HandleFunc("POST /api/v1/admin/stores/{id}/price-currency/relabel", h.Relabel())
	return mux
}

func decodePriceCurrencyData(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var body struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return body.Data
}

func TestPriceCurrencyAdmin_MixCountsPerCurrency(t *testing.T) {
	rel := &fakeCurrencyRelabeler{mix: []pricing.CurrencyMix{
		{Currency: "EUR", StoreRows: 2, GlobalRows: 3, Movable: 4},
		{Currency: "USD", StoreRows: 1, Movable: 1},
	}}
	auditor, _ := newRecordingAuditor()
	mux := newPriceCurrencyMux(admin.NewPriceCurrencyAdminHandler(priceCurrencyStores(true), rel, auditor))

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/stores/s-1/price-currency", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if rel.mixScope == nil || *rel.mixScope != (pricing.CurrencyRelabelScope{StoreID: "s-1", Currency: "PLN", IncludeGlobal: true}) {
		t.Fatalf("scope = %+v, want s-1 PLN with global rows", rel.mixScope)
	}
	data := decodePriceCurrencyData(t, rec)
	if data["store_currency"] != "PLN" || data["total_rows"] != float64(6) || data["movable_rows"] != float64(5) || data["includes_global"] != true {
		t.Fatalf("data = %v", data)
	}
	cur := data["currencies"].([]interface{})
	first := cur[0].(map[string]interface{})
	if len(cur) != 2 || first["currency"] != "EUR" || first["rows"] != float64(5) || first["global_rows"] != float64(3) {
		t.Fatalf("currencies = %v", cur)
	}
}

func TestPriceCurrencyAdmin_MixNonDefaultStoreSkipsGlobalRows(t *testing.T) {
	rel := &fakeCurrencyRelabeler{}
	auditor, _ := newRecordingAuditor()
	mux := newPriceCurrencyMux(admin.NewPriceCurrencyAdminHandler(priceCurrencyStores(false), rel, auditor))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/stores/s-1/price-currency", nil))
	if rec.Code != http.StatusOK || rel.mixScope == nil || rel.mixScope.IncludeGlobal {
		t.Fatalf("status = %d scope = %+v, want store rows only", rec.Code, rel.mixScope)
	}
	data := decodePriceCurrencyData(t, rec)
	if cur, ok := data["currencies"].([]interface{}); !ok || len(cur) != 0 {
		t.Fatalf("currencies = %v, want empty list", data["currencies"])
	}
}

func TestPriceCurrencyAdmin_MixUnknownStore404(t *testing.T) {
	auditor, _ := newRecordingAuditor()
	mux := newPriceCurrencyMux(admin.NewPriceCurrencyAdminHandler(priceCurrencyStores(true), &fakeCurrencyRelabeler{}, auditor))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/stores/nope/price-currency", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestPriceCurrencyAdmin_RelabelReportsMovedAndSkipped(t *testing.T) {
	rel := &fakeCurrencyRelabeler{result: pricing.CurrencyRelabelResult{
		Moved: []pricing.RelabeledPrice{
			{PriceID: "p1", VariantID: "v1", ProductID: "prod-1", StoreID: "s-1", FromCurrency: "EUR", Amount: 1299},
			{PriceID: "p2", VariantID: "v2", ProductID: "prod-2", StoreID: "", FromCurrency: "EUR", Amount: 500},
		},
		Skipped:     1,
		SkippedSKUs: []string{"SKU-1"},
	}}
	auditor, audits := newRecordingAuditor()
	bus := storeAdminBus()
	var published []pricing.PriceUpsertedData
	bus.On(pricing.EventPriceUpserted, func(_ context.Context, evt event.Event) error {
		published = append(published, evt.Data.(pricing.PriceUpsertedData))
		return nil
	})
	h := admin.NewPriceCurrencyAdminHandler(priceCurrencyStores(true), rel, auditor)
	h.SetBus(bus)
	mux := newPriceCurrencyMux(h)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/stores/s-1/price-currency/relabel", strings.NewReader(`{"currency":"pln"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if rel.relabelled == nil || *rel.relabelled != (pricing.CurrencyRelabelScope{StoreID: "s-1", Currency: "PLN", IncludeGlobal: true}) {
		t.Fatalf("relabel scope = %+v", rel.relabelled)
	}
	data := decodePriceCurrencyData(t, rec)
	if data["moved"] != float64(2) || data["skipped"] != float64(1) || data["moved_from"].(map[string]interface{})["EUR"] != float64(2) {
		t.Fatalf("data = %v", data)
	}
	if skus := data["skipped_skus"].([]interface{}); len(skus) != 1 || skus[0] != "SKU-1" {
		t.Fatalf("skipped_skus = %v", skus)
	}
	if len(published) != 2 || published[0].Currency != "PLN" || published[0].ProductID != "prod-1" || published[1].Amount != 500 {
		t.Fatalf("published = %+v", published)
	}
	if len(audits.inserted) != 1 {
		t.Fatalf("audit entries = %d, want 1", len(audits.inserted))
	}
	got := audits.inserted[0]
	if got.Action != "price.currency_relabel" || got.Result != "success" || got.ResourceID != "s-1" || got.Currency != "PLN" || got.Metadata["moved"] != 2 || got.Metadata["skipped"] != 1 {
		t.Fatalf("audit = %+v", got)
	}
}

func TestPriceCurrencyAdmin_RelabelRefusesStaleCurrency(t *testing.T) {
	rel := &fakeCurrencyRelabeler{}
	auditor, audits := newRecordingAuditor()
	mux := newPriceCurrencyMux(admin.NewPriceCurrencyAdminHandler(priceCurrencyStores(true), rel, auditor))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/stores/s-1/price-currency/relabel", strings.NewReader(`{"currency":"EUR"}`)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	if rel.relabelled != nil {
		t.Fatal("relabel ran for a stale currency")
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Result != "error" {
		t.Fatalf("audit = %+v, want one error entry", audits.inserted)
	}
}
