package admin_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type stubAdminConfigurableOptions struct {
	stored []catalog.ConfigurableOption
}

func (s *stubAdminConfigurableOptions) ListByProductID(context.Context, string) ([]catalog.ConfigurableOption, error) {
	if s.stored == nil {
		return []catalog.ConfigurableOption{}, nil
	}
	return s.stored, nil
}

func (s *stubAdminConfigurableOptions) CountByProductID(context.Context, string) (int, error) {
	return len(s.stored), nil
}

func (s *stubAdminConfigurableOptions) Replace(_ context.Context, _ string, options []catalog.ConfigurableOption) error {
	s.stored = append([]catalog.ConfigurableOption(nil), options...)
	return nil
}

func (s *stubAdminConfigurableOptions) WithTx(*sql.Tx) catalog.ConfigurableOptionRepository {
	return s
}

func TestConfigurableOptions_ListAndReplace(t *testing.T) {
	products := compositionProducts(&catalog.Product{
		ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusDraft,
	})
	options := &stubAdminConfigurableOptions{}
	h := newCompositionHandler(products, nil, nil).
		WithConfigurableOptions(catalogApp.NewConfigurableOptionService(products, options, &stubAdminBindings{}, adminFakeTxDBConn()))

	rec := httptest.NewRecorder()
	h.ReplaceConfigurableOptions()(rec, compositionRequest(http.MethodPut, "/api/v1/admin/products/cfg/configurable-options", map[string]any{
		"options": []map[string]any{{
			"code": "color", "label": "Color",
			"values": []map[string]any{{"code": "red", "label": "Red"}},
		}},
	}, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("put status = %d body = %s", rec.Code, rec.Body.String())
	}
	data := decodeData(t, rec)
	assertConfigurableOptionsOmitIDs(t, data)
	saved, _ := data["options"].([]any)
	if len(saved) != 1 {
		t.Fatalf("saved = %#v", data["options"])
	}

	rec = httptest.NewRecorder()
	h.ListConfigurableOptions()(rec, compositionRequest(http.MethodGet, "/api/v1/admin/products/cfg/configurable-options", nil, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body = %s", rec.Code, rec.Body.String())
	}
	assertConfigurableOptionsOmitIDs(t, decodeData(t, rec))

	rec = putConfigurable(t, h, map[string]any{"options": []any{}})
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ListConfigurableOptions()(rec, compositionRequest(http.MethodGet, "/", nil, map[string]string{"id": "cfg"}))
	cleared := decodeData(t, rec)
	left, _ := cleared["options"].([]any)
	if len(left) != 0 {
		t.Fatalf("cleared = %#v", cleared["options"])
	}
}

func TestConfigurableOptions_OmittedOrNullDoesNotClear(t *testing.T) {
	h := configurableHandler(t, catalog.TypeConfigurable)
	if rec := putConfigurable(t, h, map[string]any{
		"options": []any{map[string]any{"code": "color", "label": "Color", "values": []any{map[string]any{"code": "red", "label": "Red"}}}},
	}); rec.Code != http.StatusOK {
		t.Fatalf("seed status = %d body = %s", rec.Code, rec.Body.String())
	}
	for _, body := range []any{map[string]any{}, map[string]any{"options": nil}} {
		rec := putConfigurable(t, h, body)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "options is required") {
			t.Fatalf("body %#v status = %d response = %s", body, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	h.ListConfigurableOptions()(rec, compositionRequest(http.MethodGet, "/", nil, map[string]string{"id": "cfg"}))
	data := decodeData(t, rec)
	left, _ := data["options"].([]any)
	if len(left) != 1 {
		t.Fatalf("options wiped: %#v", data["options"])
	}
}

func TestConfigurableOptions_RejectsInvalidSets(t *testing.T) {
	h := configurableHandler(t, catalog.TypeConfigurable)
	cases := []struct {
		name string
		body any
		want string
	}{
		{"duplicate option", map[string]any{"options": []any{
			map[string]any{"code": "color", "label": "Color", "values": []any{map[string]any{"code": "red", "label": "Red"}}},
			map[string]any{"code": "color", "label": "Again", "values": []any{map[string]any{"code": "blue", "label": "Blue"}}},
		}}, "duplicate option code"},
		{"duplicate value", map[string]any{"options": []any{
			map[string]any{"code": "color", "label": "Color", "values": []any{
				map[string]any{"code": "red", "label": "Red"},
				map[string]any{"code": "red", "label": "Again"},
			}},
		}}, "duplicate value code"},
		{"empty values", map[string]any{"options": []any{
			map[string]any{"code": "color", "label": "Color", "values": []any{}},
		}}, "at least one value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := putConfigurable(t, h, tc.body)
			if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
		})
	}

	tooMany := make([]any, catalog.MaxConfigurableOptions+1)
	for i := range tooMany {
		tooMany[i] = map[string]any{
			"code": "o" + string(rune('a'+i)), "label": "O",
			"values": []any{map[string]any{"code": "v", "label": "V"}},
		}
	}
	if rec := putConfigurable(t, h, map[string]any{"options": tooMany}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "at most") {
		t.Fatalf("options cap status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestConfigurableOptions_ValueCap(t *testing.T) {
	h := configurableHandler(t, catalog.TypeConfigurable)
	values := make([]any, catalog.MaxConfigurableOptionValues+1)
	for i := range values {
		values[i] = map[string]any{"code": "v" + strconv.Itoa(i), "label": "V"}
	}
	rec := putConfigurable(t, h, map[string]any{"options": []any{
		map[string]any{"code": "color", "label": "Color", "values": values},
	}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "at most") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestConfigurableOptions_NonConfigurableAndMissing(t *testing.T) {
	simple := configurableHandler(t, catalog.TypeSimple)
	rec := putConfigurable(t, simple, map[string]any{"options": []any{
		map[string]any{"code": "color", "label": "Color", "values": []any{map[string]any{"code": "red", "label": "Red"}}},
	}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "configurable") {
		t.Fatalf("simple status = %d body = %s", rec.Code, rec.Body.String())
	}

	missing := newCompositionHandler(compositionProducts(), nil, nil).
		WithConfigurableOptions(catalogApp.NewConfigurableOptionService(compositionProducts(), &stubAdminConfigurableOptions{}, &stubAdminBindings{}, adminFakeTxDBConn()))
	rec = httptest.NewRecorder()
	missing.ReplaceConfigurableOptions()(rec, compositionRequest(http.MethodPut, "/", map[string]any{"options": []any{}}, map[string]string{"id": "missing"}))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestConfigurableOptions_Unwired(t *testing.T) {
	h := newCompositionHandler(compositionProducts(&catalog.Product{ID: "cfg", Type: catalog.TypeConfigurable}), nil, nil)
	rec := httptest.NewRecorder()
	h.ListConfigurableOptions()(rec, compositionRequest(http.MethodGet, "/", nil, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestProductAdminHandler_Update_TypeChangeConfigurableOptionsRejected(t *testing.T) {
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
			return &catalog.Product{
				ID: id, Name: "Shirt", Slug: "shirt", Status: catalog.StatusDraft, Type: catalog.TypeConfigurable,
				VisibilityModes: catalog.DefaultVisibilityAxes(),
			}, nil
		},
		updateFn: func(_ context.Context, _ *catalog.Product) error {
			t.Fatal("Update must not run")
			return nil
		},
	}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).
		WithBundleComponents(&mockBundleComponentGuard{}).
		WithGroupedMembers(&mockGroupedMemberGuard{}).
		WithDownloadableFiles(&mockDownloadableFileGuard{}).
		WithConfigurableOptions(&stubAdminConfigurableOptions{stored: []catalog.ConfigurableOption{{ID: "opt"}}}).
		WithConfigurableVariantBindings(zeroConfigurableBindingCounts{}).
		WithTxStarter(adminFakeTxDBConn())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/cfg", jsonBody(t, map[string]any{"type": "simple"}))
	req.SetPathValue("id", "cfg")
	newAdminRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "product has configurable options") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestProductAdminHandler_Update_TypeChangeConfigurableUnwired(t *testing.T) {
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
			return &catalog.Product{
				ID: id, Name: "Shirt", Slug: "shirt", Status: catalog.StatusDraft, Type: catalog.TypeConfigurable,
				VisibilityModes: catalog.DefaultVisibilityAxes(),
			}, nil
		},
	}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).
		WithBundleComponents(&mockBundleComponentGuard{}).
		WithGroupedMembers(&mockGroupedMemberGuard{}).
		WithDownloadableFiles(&mockDownloadableFileGuard{}).
		WithTxStarter(adminFakeTxDBConn())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/cfg", jsonBody(t, map[string]any{"type": "simple"}))
	newAdminRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestProductAdminHandler_Update_TypeChangeIllicitConfigurableOptions(t *testing.T) {
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
			return &catalog.Product{
				ID: id, Name: "Hat", Slug: "hat", Status: catalog.StatusDraft, Type: catalog.TypeSimple,
				VisibilityModes: catalog.DefaultVisibilityAxes(),
			}, nil
		},
		updateFn: func(_ context.Context, _ *catalog.Product) error {
			t.Fatal("Update must not run")
			return nil
		},
	}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).
		WithBundleComponents(&mockBundleComponentGuard{}).
		WithGroupedMembers(&mockGroupedMemberGuard{}).
		WithDownloadableFiles(&mockDownloadableFileGuard{}).
		WithConfigurableOptions(&stubAdminConfigurableOptions{stored: []catalog.ConfigurableOption{{ID: "opt"}}}).
		WithConfigurableVariantBindings(zeroConfigurableBindingCounts{}).
		WithTxStarter(adminFakeTxDBConn())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/hat", jsonBody(t, map[string]any{"type": "virtual"}))
	newAdminRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "product has configurable options") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestProductAdminHandler_Update_TypeChangeConfigurableBindingsRejected(t *testing.T) {
	repo := &mockAdminProductRepo{
		findByIDFn: func(_ context.Context, id string) (*catalog.Product, error) {
			return &catalog.Product{
				ID: id, Name: "Shirt", Slug: "shirt", Status: catalog.StatusDraft, Type: catalog.TypeConfigurable,
				VisibilityModes: catalog.DefaultVisibilityAxes(),
			}, nil
		},
		updateFn: func(_ context.Context, _ *catalog.Product) error {
			t.Fatal("Update must not run")
			return nil
		},
	}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).
		WithBundleComponents(&mockBundleComponentGuard{}).
		WithGroupedMembers(&mockGroupedMemberGuard{}).
		WithDownloadableFiles(&mockDownloadableFileGuard{}).
		WithConfigurableOptions(&stubAdminConfigurableOptions{}).
		WithConfigurableVariantBindings(zeroConfigurableBindingCounts{n: 1}).
		WithTxStarter(adminFakeTxDBConn())
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/cfg", jsonBody(t, map[string]any{"type": "simple"}))
	req.SetPathValue("id", "cfg")
	newAdminRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "configurable variant bindings") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}

	unwired := admin.NewProductAdminHandler(repo, testAdminBus()).
		WithBundleComponents(&mockBundleComponentGuard{}).
		WithGroupedMembers(&mockGroupedMemberGuard{}).
		WithDownloadableFiles(&mockDownloadableFileGuard{}).
		WithConfigurableOptions(&stubAdminConfigurableOptions{}).
		WithTxStarter(adminFakeTxDBConn())
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/products/cfg", jsonBody(t, map[string]any{"type": "simple"}))
	req.SetPathValue("id", "cfg")
	newAdminRouter(unwired).ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("unwired status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func configurableHandler(t *testing.T, typ catalog.Type) *admin.ProductCompositionAdminHandler {
	t.Helper()
	products := compositionProducts(&catalog.Product{ID: "cfg", Type: typ, Status: catalog.StatusDraft})
	return newCompositionHandler(products, nil, nil).
		WithConfigurableOptions(catalogApp.NewConfigurableOptionService(products, &stubAdminConfigurableOptions{}, &stubAdminBindings{}, adminFakeTxDBConn()))
}

func putConfigurable(t *testing.T, h *admin.ProductCompositionAdminHandler, body any) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ReplaceConfigurableOptions()(rec, compositionRequest(http.MethodPut, "/", body, map[string]string{"id": "cfg"}))
	return rec
}

func assertConfigurableOptionsOmitIDs(t *testing.T, data map[string]any) {
	t.Helper()
	options, _ := data["options"].([]any)
	for _, raw := range options {
		option, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("option = %#v", raw)
		}
		if _, exists := option["id"]; exists {
			t.Fatalf("option exposes id: %#v", option)
		}
		values, _ := option["values"].([]any)
		for _, valueRaw := range values {
			value, ok := valueRaw.(map[string]any)
			if !ok {
				t.Fatalf("value = %#v", valueRaw)
			}
			if _, exists := value["id"]; exists {
				t.Fatalf("value exposes id: %#v", value)
			}
		}
	}
}
