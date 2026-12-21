package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/identity"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/auth"
	"github.com/akarso/shopanda/internal/platform/id"
)

type adminMemRates struct {
	rows    []tax.TaxRate
	saved   *tax.TaxRate
	deleted string
	err     error
}

func (m *adminMemRates) ListByClass(_ context.Context, class string) ([]tax.TaxRate, error) {
	if m.err != nil {
		return nil, m.err
	}
	var out []tax.TaxRate
	for _, row := range m.rows {
		if row.Class == class {
			out = append(out, row)
		}
	}
	return out, nil
}

func (m *adminMemRates) Upsert(_ context.Context, r *tax.TaxRate) error {
	if m.err != nil {
		return m.err
	}
	cp := *r
	m.saved = &cp
	replaced := false
	for i := range m.rows {
		if m.rows[i].Country == r.Country && m.rows[i].Class == r.Class && m.rows[i].StoreID == r.StoreID {
			m.rows[i] = cp
			replaced = true
		}
	}
	if !replaced {
		m.rows = append(m.rows, cp)
	}
	return nil
}

func (m *adminMemRates) Delete(_ context.Context, rateID string) error {
	if m.err != nil {
		return m.err
	}
	for i := range m.rows {
		if m.rows[i].ID == rateID {
			m.rows = append(m.rows[:i], m.rows[i+1:]...)
			m.deleted = rateID
			return nil
		}
	}
	return tax.ErrRateNotFound
}

type adminMemStores struct {
	ids map[string]bool
}

func (m adminMemStores) FindByID(_ context.Context, storeID string) (*store.Store, error) {
	if m.ids[storeID] {
		return &store.Store{ID: storeID}, nil
	}
	return nil, nil
}

func newTaxHandler(mem *adminMemRates) *admin.TaxRateAdminHandler {
	if mem == nil {
		mem = &adminMemRates{}
	}
	return admin.NewTaxRateAdminHandler(taxapp.NewService(mem, adminMemStores{ids: map[string]bool{"store-1": true}}))
}

func TestTaxRateAdmin_ListAndSave(t *testing.T) {
	mem := &adminMemRates{rows: []tax.TaxRate{{
		ID: "f47ac10b-58cc-4372-a567-0e02b2c3d479", Country: "DE", Class: tax.TaxClassStandard, Rate: 1900,
	}}}
	h := newTaxHandler(mem)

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
			Notices []struct {
				Code    string `json:"code"`
				Country string `json:"country"`
			} `json:"notices"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data.Rates) != 1 || envelope.Data.Rates[0].Country != "DE" || envelope.Data.Rates[0].Rate != 1900 {
		t.Fatalf("list = %#v body %s", envelope.Data.Rates, rec.Body.String())
	}
	if len(envelope.Data.Notices) != 1 || envelope.Data.Notices[0].Code != taxapp.NoticeDigitalMissing {
		t.Fatalf("notices = %#v", envelope.Data.Notices)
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

func TestTaxRateAdmin_SaveValidation(t *testing.T) {
	h := newTaxHandler(nil)
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "omitted", body: `{"country":"DE","class":"digital"}`, want: "tax rate is required"},
		{name: "zero digital", body: `{"country":"DE","class":"digital","rate":0}`, want: "class zero"},
		{name: "negative", body: `{"country":"DE","class":"standard","rate":-1}`, want: "negative"},
		{name: "unknown store", body: `{"country":"DE","class":"standard","store_id":"nope","rate":1900}`, want: "store is not known"},
		{name: "unknown field", body: `{"country":"DE","class":"standard","rate":1900,"extra":1}`, want: "invalid tax rate body"},
		{name: "zero class positive", body: `{"country":"DE","class":"zero","rate":100}`, want: "class zero stores a rate of 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/tax-rates", strings.NewReader(tc.body))
			h.Save()(rec, req)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
			}
			if !bytes.Contains(rec.Body.Bytes(), []byte(tc.want)) {
				t.Fatalf("body = %s", rec.Body.String())
			}
		})
	}
}

func TestTaxRateAdmin_SaveBodyTooLarge(t *testing.T) {
	h := newTaxHandler(nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/tax-rates", bytes.NewReader(bytes.Repeat([]byte(" "), 70*1024)))
	h.Save()(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte("too large")) {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
}

func TestTaxRateAdmin_Delete(t *testing.T) {
	rateID := id.New()
	mem := &adminMemRates{rows: []tax.TaxRate{{
		ID: rateID, Country: "DE", Class: tax.TaxClassStandard, Rate: 1900,
	}}}
	h := newTaxHandler(mem)
	mux := http.NewServeMux()
	mux.Handle("DELETE /api/v1/admin/tax-rates/{id}", h.Delete())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/tax-rates/"+rateID, nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || mem.deleted != rateID {
		t.Fatalf("status = %d deleted %q body %s", rec.Code, mem.deleted, rec.Body.String())
	}

	missing := httptest.NewRecorder()
	mux.ServeHTTP(missing, httptest.NewRequest(http.MethodDelete, "/api/v1/admin/tax-rates/"+id.New(), nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d body %s", missing.Code, missing.Body.String())
	}
}

func TestTaxRateAdmin_Permissions(t *testing.T) {
	h := newTaxHandler(&adminMemRates{})
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/tax-rates", admin.RequirePermission(rbac.SettingsRead)(h.List()))
	mux.Handle("PUT /api/v1/admin/tax-rates", admin.RequirePermission(rbac.SettingsWrite)(h.Save()))
	mux.Handle("DELETE /api/v1/admin/tax-rates/{id}", admin.RequirePermission(rbac.SettingsWrite)(h.Delete()))

	guest := httptest.NewRecorder()
	mux.ServeHTTP(guest, withRole(httptest.NewRequest(http.MethodGet, "/api/v1/admin/tax-rates", nil), identity.Guest()))
	if guest.Code != http.StatusUnauthorized {
		t.Fatalf("guest = %d", guest.Code)
	}

	support, err := identity.NewIdentity("user-support", identity.RoleSupport)
	if err != nil {
		t.Fatal(err)
	}
	denied := httptest.NewRecorder()
	mux.ServeHTTP(denied, withRole(httptest.NewRequest(http.MethodGet, "/api/v1/admin/tax-rates", nil), support))
	if denied.Code != http.StatusForbidden {
		t.Fatalf("support read = %d", denied.Code)
	}
	deniedWrite := httptest.NewRecorder()
	mux.ServeHTTP(deniedWrite, withRole(httptest.NewRequest(http.MethodPut, "/api/v1/admin/tax-rates", strings.NewReader(`{"country":"DE","class":"standard","rate":1900}`)), support))
	if deniedWrite.Code != http.StatusForbidden {
		t.Fatalf("support write = %d", deniedWrite.Code)
	}
	deniedDelete := httptest.NewRecorder()
	mux.ServeHTTP(deniedDelete, withRole(httptest.NewRequest(http.MethodDelete, "/api/v1/admin/tax-rates/"+id.New(), nil), support))
	if deniedDelete.Code != http.StatusForbidden {
		t.Fatalf("support delete = %d", deniedDelete.Code)
	}

	adminID, err := identity.NewIdentity("user-admin", identity.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	allowed := httptest.NewRecorder()
	mux.ServeHTTP(allowed, withRole(httptest.NewRequest(http.MethodGet, "/api/v1/admin/tax-rates", nil), adminID))
	if allowed.Code != http.StatusOK {
		t.Fatalf("admin read = %d body %s", allowed.Code, allowed.Body.String())
	}
	saved := httptest.NewRecorder()
	mux.ServeHTTP(saved, withRole(httptest.NewRequest(http.MethodPut, "/api/v1/admin/tax-rates", strings.NewReader(`{"country":"DE","class":"standard","rate":1900}`)), adminID))
	if saved.Code != http.StatusOK {
		t.Fatalf("admin save = %d body %s", saved.Code, saved.Body.String())
	}
	var savedBody struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(saved.Body.Bytes(), &savedBody); err != nil || savedBody.Data.ID == "" {
		t.Fatalf("admin save body = %s", saved.Body.String())
	}
	removed := httptest.NewRecorder()
	mux.ServeHTTP(removed, withRole(httptest.NewRequest(http.MethodDelete, "/api/v1/admin/tax-rates/"+savedBody.Data.ID, nil), adminID))
	if removed.Code != http.StatusOK {
		t.Fatalf("admin delete = %d body %s", removed.Code, removed.Body.String())
	}
}

func withRole(r *http.Request, ident identity.Identity) *http.Request {
	return r.WithContext(auth.WithIdentity(r.Context(), ident))
}

func TestTaxRateAdmin_DeleteStoreErrorIsNotValidation(t *testing.T) {
	h := newTaxHandler(&adminMemRates{err: errors.New("db down")})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/tax-rates/"+id.New(), nil)
	req.SetPathValue("id", id.New())
	h.Delete()(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
}

// PR-1913h: a rate save or delete runs the after-write hook (cache purge);
// a failed hook is an error, the rate stays saved; a failed write skips it.
func TestTaxRateAdmin_AfterWrite(t *testing.T) {
	rateID := id.New()
	mem := &adminMemRates{rows: []tax.TaxRate{{ID: rateID, Country: "DE", Class: tax.TaxClassStandard, Rate: 1900}}}
	calls := 0
	var hookErr error
	h := newTaxHandler(mem).WithAfterWrite(func(context.Context) error {
		calls++
		return hookErr
	})
	mux := http.NewServeMux()
	mux.Handle("PUT /api/v1/admin/tax-rates", h.Save())
	mux.Handle("DELETE /api/v1/admin/tax-rates/{id}", h.Delete())
	do := func(method, path, body string) int {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec.Code
	}
	if code := do(http.MethodPut, "/api/v1/admin/tax-rates", `{"country":"PL","class":"standard","rate":2300}`); code != http.StatusOK || calls != 1 {
		t.Fatalf("save: status %d, calls %d", code, calls)
	}
	if code := do(http.MethodPut, "/api/v1/admin/tax-rates", `{"country":"PL","class":"luxury","rate":2300}`); code == http.StatusOK || calls != 1 {
		t.Fatalf("invalid save: status %d, calls %d", code, calls)
	}
	hookErr = errors.New("cache down")
	if code := do(http.MethodPut, "/api/v1/admin/tax-rates", `{"country":"PL","class":"standard","rate":800}`); code == http.StatusOK || calls != 2 || mem.saved == nil || mem.saved.Rate != 800 {
		t.Fatalf("hook error: status %d, calls %d, saved %#v", code, calls, mem.saved)
	}
	hookErr = nil
	if code := do(http.MethodDelete, "/api/v1/admin/tax-rates/"+rateID, ""); code != http.StatusOK || calls != 3 {
		t.Fatalf("delete: status %d, calls %d", code, calls)
	}
}
