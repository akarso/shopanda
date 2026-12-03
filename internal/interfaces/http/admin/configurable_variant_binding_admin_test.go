package admin_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type stubAdminBindingOptions struct {
	rows []catalog.ConfigurableOption
}

func (s stubAdminBindingOptions) ListByProductID(context.Context, string) ([]catalog.ConfigurableOption, error) {
	if s.rows == nil {
		return []catalog.ConfigurableOption{}, nil
	}
	return s.rows, nil
}
func (stubAdminBindingOptions) CountByProductID(context.Context, string) (int, error) {
	return 1, nil
}
func (stubAdminBindingOptions) Replace(context.Context, string, []catalog.ConfigurableOption) error {
	return nil
}
func (s stubAdminBindingOptions) WithTx(*sql.Tx) catalog.ConfigurableOptionRepository { return s }

type stubAdminBindings struct {
	stored []catalog.ConfigurableVariantBinding
}

func (s *stubAdminBindings) ListByProductID(context.Context, string) ([]catalog.ConfigurableVariantBinding, error) {
	if s.stored == nil {
		return []catalog.ConfigurableVariantBinding{}, nil
	}
	return append([]catalog.ConfigurableVariantBinding(nil), s.stored...), nil
}

func (s *stubAdminBindings) CountByProductID(context.Context, string) (int, error) {
	return len(s.stored), nil
}

func (s *stubAdminBindings) FindByProductIDAndCombinationKey(_ context.Context, productID, key string) (string, error) {
	for _, row := range s.stored {
		if row.ProductID != "" && row.ProductID != productID {
			continue
		}
		got, err := catalog.CombinationKey(row.Selections)
		if err != nil {
			return "", err
		}
		if got == key {
			return row.VariantID, nil
		}
	}
	return "", nil
}

func (s *stubAdminBindings) Replace(_ context.Context, productID string, bindings []catalog.ConfigurableVariantBinding) error {
	s.stored = append([]catalog.ConfigurableVariantBinding(nil), bindings...)
	for i := range s.stored {
		s.stored[i].ProductID = productID
	}
	return nil
}

func (s *stubAdminBindings) WithTx(*sql.Tx) catalog.ConfigurableVariantBindingRepository {
	return s
}

type stubAdminBindingVariants struct {
	catalog.VariantRepository
	byID map[string]*catalog.Variant
}

func (s stubAdminBindingVariants) FindByID(_ context.Context, id string) (*catalog.Variant, error) {
	if s.byID != nil {
		return s.byID[id], nil
	}
	return &catalog.Variant{ID: id, ProductID: "cfg", SKU: "RED"}, nil
}

func (s stubAdminBindingVariants) WithTx(*sql.Tx) catalog.VariantRepository { return s }

func TestConfigurableVariantBindings_ListAndReplace(t *testing.T) {
	products := compositionProducts(&catalog.Product{
		ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusDraft,
	})
	options := stubAdminBindingOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}}
	bindings := &stubAdminBindings{}
	svc := catalogApp.NewConfigurableVariantBindingService(products, stubAdminBindingVariants{}, options, bindings, adminFakeTxDBConn())
	h := newCompositionHandler(products, nil, nil).WithConfigurableVariantBindings(svc)

	rec := httptest.NewRecorder()
	h.ReplaceConfigurableVariantBindings()(rec, compositionRequest(http.MethodPut, "/", map[string]any{
		"bindings": []map[string]any{{
			"variant_id": "v-red",
			"selections": []map[string]any{{"option_code": "color", "value_code": "red"}},
		}},
	}, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("put status = %d body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ListConfigurableVariantBindings()(rec, compositionRequest(http.MethodGet, "/", nil, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d body = %s", rec.Code, rec.Body.String())
	}
	data := decodeData(t, rec)
	rows, _ := data["bindings"].([]any)
	if len(rows) != 1 {
		t.Fatalf("bindings = %#v", data["bindings"])
	}

	rec = httptest.NewRecorder()
	h.ReplaceConfigurableVariantBindings()(rec, compositionRequest(http.MethodPut, "/", map[string]any{}, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing bindings status = %d body = %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ReplaceConfigurableVariantBindings()(rec, compositionRequest(http.MethodPut, "/", map[string]any{
		"bindings": []map[string]any{},
	}, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ListConfigurableVariantBindings()(rec, compositionRequest(http.MethodGet, "/", nil, map[string]string{"id": "cfg"}))
	cleared := decodeData(t, rec)
	left, _ := cleared["bindings"].([]any)
	if len(left) != 0 {
		t.Fatalf("cleared = %#v", cleared["bindings"])
	}

	rec = httptest.NewRecorder()
	h.ReplaceConfigurableVariantBindings()(rec, compositionRequest(http.MethodPut, "/", map[string]any{
		"bindings": []map[string]any{
			{"variant_id": "v-red", "selections": []map[string]any{{"option_code": "color", "value_code": "red"}}},
			{"variant_id": "v-blue", "selections": []map[string]any{{"option_code": "color", "value_code": "red"}}},
		},
	}, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "share a combination") {
		t.Fatalf("duplicate = %d %s", rec.Code, rec.Body.String())
	}
}

func TestConfigurableVariantBindings_ForeignVariantAndWrongType(t *testing.T) {
	products := compositionProducts(&catalog.Product{
		ID: "cfg", Type: catalog.TypeConfigurable, Status: catalog.StatusDraft,
	}, &catalog.Product{
		ID: "hat", Type: catalog.TypeSimple, Status: catalog.StatusDraft,
	})
	options := stubAdminBindingOptions{rows: []catalog.ConfigurableOption{{
		Code: "color", Values: []catalog.ConfigurableOptionValue{{Code: "red"}},
	}}}
	svc := catalogApp.NewConfigurableVariantBindingService(products, stubAdminBindingVariants{byID: map[string]*catalog.Variant{
		"v-other": {ID: "v-other", ProductID: "hat", SKU: "OTHER"},
	}}, options, &stubAdminBindings{}, adminFakeTxDBConn())
	h := newCompositionHandler(products, nil, nil).WithConfigurableVariantBindings(svc)

	rec := httptest.NewRecorder()
	h.ReplaceConfigurableVariantBindings()(rec, compositionRequest(http.MethodPut, "/", map[string]any{
		"bindings": []map[string]any{{
			"variant_id": "v-other",
			"selections": []map[string]any{{"option_code": "color", "value_code": "red"}},
		}},
	}, map[string]string{"id": "cfg"}))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "does not belong") {
		t.Fatalf("foreign = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ReplaceConfigurableVariantBindings()(rec, compositionRequest(http.MethodPut, "/", map[string]any{
		"bindings": []any{},
	}, map[string]string{"id": "hat"}))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "configurable") {
		t.Fatalf("wrong type = %d %s", rec.Code, rec.Body.String())
	}
}
