package admin_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeAttrDefs struct {
	attrs []catalog.Attribute
}

func (f fakeAttrDefs) ListAttributes(_ context.Context, _ string) ([]catalog.Attribute, error) {
	return f.attrs, nil
}

type fakeBatchWriter struct {
	calls  int
	ids    []string
	values map[string]interface{}
}

func (w *fakeBatchWriter) SetAttributes(_ context.Context, ids []string, values map[string]interface{}) error {
	w.calls++
	w.ids = ids
	w.values = values
	return nil
}

func batchDefs() fakeAttrDefs {
	return fakeAttrDefs{attrs: []catalog.Attribute{
		{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect, Options: []string{"red", "blue"}},
		{Code: "weight", Label: "Weight", Type: catalog.AttributeTypeNumber},
		{Code: "eco", Label: "Eco", Type: catalog.AttributeTypeBoolean},
		{Code: "brand", Label: "Brand", Type: catalog.AttributeTypeText, Required: true},
	}}
}

const (
	batchID1 = "0b8f8a64-2a54-4c55-9b7e-0d2f6f3f0a01"
	batchID2 = "0b8f8a64-2a54-4c55-9b7e-0d2f6f3f0a02"
)

func TestProductAttributeBatch_AppliesOnlyGivenAttributes(t *testing.T) {
	w := &fakeBatchWriter{}
	svc := adminApp.NewProductAttributeBatch(batchDefs(), w)

	ids, err := svc.Apply(context.Background(), []string{batchID1, batchID2, batchID1}, map[string]interface{}{
		"color":  "blue",
		"weight": float64(2.5),
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(ids) != 2 || ids[0] != batchID1 || ids[1] != batchID2 {
		t.Fatalf("ids = %v, want deduplicated [id1 id2]", ids)
	}
	if w.calls != 1 || len(w.ids) != 2 {
		t.Fatalf("writer calls=%d ids=%v", w.calls, w.ids)
	}
	if len(w.values) != 2 || w.values["color"] != "blue" || w.values["weight"] != 2.5 {
		t.Fatalf("values = %v", w.values)
	}
}

func TestProductAttributeBatch_RejectsBadInputBeforeWriting(t *testing.T) {
	tooMany := make([]string, adminApp.MaxBatchAttributeProducts+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("%08d-0000-4000-8000-000000000000", i)
	}
	cases := []struct {
		name   string
		ids    []string
		values map[string]interface{}
		want   string
	}{
		{"no products", nil, map[string]interface{}{"color": "red"}, "select at least one product"},
		{"too many products", tooMany, map[string]interface{}{"color": "red"}, "at most 500"},
		{"bad id", []string{"nope"}, map[string]interface{}{"color": "red"}, "invalid product id"},
		{"no attributes", []string{batchID1}, map[string]interface{}{}, "choose at least one attribute"},
		{"unknown attribute", []string{batchID1}, map[string]interface{}{"image_url": "x"}, "unknown attribute"},
		{"option not allowed", []string{batchID1}, map[string]interface{}{"color": "green"}, "not in allowed options"},
		{"wrong type", []string{batchID1}, map[string]interface{}{"weight": "heavy"}, "must be a number"},
		{"required cleared", []string{batchID1}, map[string]interface{}{"brand": nil}, "is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &fakeBatchWriter{}
			svc := adminApp.NewProductAttributeBatch(batchDefs(), w)
			_, err := svc.Apply(context.Background(), tc.ids, tc.values)
			if !apperror.Is(err, apperror.CodeValidation) {
				t.Fatalf("err = %v, want validation", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %q, want it to contain %q", err.Error(), tc.want)
			}
			if w.calls != 0 {
				t.Fatalf("writer called on invalid input")
			}
		})
	}
}
