package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type adminMemRates struct {
	rows  []tax.TaxRate
	saved *tax.TaxRate
}

func (m *adminMemRates) ListByClass(_ context.Context, class string) ([]tax.TaxRate, error) {
	var out []tax.TaxRate
	for _, row := range m.rows {
		if row.Class == class {
			out = append(out, row)
		}
	}
	return out, nil
}

func (m *adminMemRates) Upsert(_ context.Context, r *tax.TaxRate) error {
	cp := *r
	m.saved = &cp
	return nil
}

func TestTaxRateAdmin_ListAndSave(t *testing.T) {
	mem := &adminMemRates{rows: []tax.TaxRate{{
		ID: "f47ac10b-58cc-4372-a567-0e02b2c3d479", Country: "DE", Class: tax.TaxClassStandard, Rate: 1900,
	}}}
	h := admin.NewTaxRateAdminHandler(taxapp.NewService(mem))

	rec := httptest.NewRecorder()
	h.List()(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/tax-rates", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d body %s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Data struct {
			Rates []struct {
				Country string `json:"country"`
				Class   string `json:"class"`
				Rate    int    `json:"rate"`
			} `json:"rates"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data.Rates) != 1 || envelope.Data.Rates[0].Country != "DE" || envelope.Data.Rates[0].Rate != 1900 {
		t.Fatalf("list = %#v body %s", envelope.Data.Rates, rec.Body.String())
	}

	body := []byte(`{"country":"fr","class":"digital","store_id":"","rate":2000}`)
	saveRec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/tax-rates", bytes.NewReader(body))
	h.Save()(saveRec, req)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("save status = %d body %s", saveRec.Code, saveRec.Body.String())
	}
	if mem.saved == nil || mem.saved.Class != tax.TaxClassDigital || mem.saved.Country != "FR" || mem.saved.Rate != 2000 {
		t.Fatalf("upsert = %#v", mem.saved)
	}
}

func TestTaxRateAdmin_SaveRejectsZeroDigital(t *testing.T) {
	h := admin.NewTaxRateAdminHandler(taxapp.NewService(&adminMemRates{}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/tax-rates", bytes.NewReader([]byte(`{"country":"DE","class":"digital","rate":0}`)))
	h.Save()(rec, req)
	if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("class zero")) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
