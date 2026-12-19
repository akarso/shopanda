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
	calls    int
	ids      []string
	values   map[string]interface{}
	taxClass *string
	group    *string
}

func (w *fakeBatchWriter) SetBatch(_ context.Context, ids []string, change catalog.ProductBatchChange) error {
	w.calls++
	w.ids = ids
	w.values = change.Attributes
	w.taxClass = change.TaxClass
	w.group = change.AttributeGroup
	return nil
}

func batchDefs() fakeAttrDefs {
	return fakeAttrDefs{attrs: []catalog.Attribute{
		{Code: "color", Label: "Color", Type: catalog.AttributeTypeSelect, Options: catalog.AttributeOptionsFromValues("red", "blue")},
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
	}, nil, nil)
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
			_, err := svc.Apply(context.Background(), tc.ids, tc.values, nil, nil)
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

// PR-1913j: the batch sets the product tax class, alone or with attributes.
func TestProductAttributeBatch_TaxClass(t *testing.T) {
	ctx := context.Background()
	str := func(s string) *string { return &s }

	w := &fakeBatchWriter{}
	svc := adminApp.NewProductAttributeBatch(batchDefs(), w)
	if _, err := svc.Apply(ctx, []string{batchID1}, nil, str(" Reduced "), nil); err != nil {
		t.Fatalf("Apply class only: %v", err)
	}
	if w.calls != 1 || w.taxClass == nil || *w.taxClass != "reduced" || len(w.values) != 0 {
		t.Fatalf("class only: calls=%d class=%v values=%v", w.calls, w.taxClass, w.values)
	}

	w = &fakeBatchWriter{}
	svc = adminApp.NewProductAttributeBatch(batchDefs(), w)
	if _, err := svc.Apply(ctx, []string{batchID1}, map[string]interface{}{"color": "red"}, str(""), nil); err != nil {
		t.Fatalf("Apply with attribute: %v", err)
	}
	if w.taxClass == nil || *w.taxClass != "" || w.values["color"] != "red" {
		t.Fatalf("with attribute: class=%v values=%v", w.taxClass, w.values)
	}

	w = &fakeBatchWriter{}
	svc = adminApp.NewProductAttributeBatch(batchDefs(), w)
	_, err := svc.Apply(ctx, []string{batchID1}, nil, str("luxury"), nil)
	if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "standard, reduced, zero, digital") {
		t.Fatalf("unknown class err = %v", err)
	}
	// A bad attribute rejects the class too.
	_, err = svc.Apply(ctx, []string{batchID1}, map[string]interface{}{"color": "green"}, str("zero"), nil)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("bad attribute err = %v", err)
	}
	if w.calls != 0 {
		t.Fatalf("writer called on invalid input")
	}
}

type fakeBatchGroups struct {
	groups []catalog.AttributeGroup
	err    error
	calls  int
}

func (f *fakeBatchGroups) ListGroups(_ context.Context) ([]catalog.AttributeGroup, error) {
	f.calls++
	return f.groups, f.err
}

func batchGroups() *fakeBatchGroups {
	return &fakeBatchGroups{groups: []catalog.AttributeGroup{
		{Code: "toys", Label: "Toys", PerProduct: true},
		{Code: "basic", Label: "Basic"},
		{Code: "apparel", Label: "Apparel", PerProduct: true},
	}}
}

// PR-2157b: the batch sets, clears or leaves the attribute group; a code
// must be a group a product chooses.
func TestProductAttributeBatch_AttributeGroup(t *testing.T) {
	ctx := context.Background()
	str := func(s string) *string { return &s }

	w := &fakeBatchWriter{}
	svc := adminApp.NewProductAttributeBatch(batchDefs(), w).WithGroups(batchGroups())
	if _, err := svc.Apply(ctx, []string{batchID1}, nil, nil, str("  apparel ")); err != nil {
		t.Fatalf("Apply set: %v", err)
	}
	if w.calls != 1 || w.group == nil || *w.group != "apparel" || w.taxClass != nil || len(w.values) != 0 {
		t.Fatalf("set: calls %d group %v class %v values %v", w.calls, w.group, w.taxClass, w.values)
	}
	if _, err := svc.Apply(ctx, []string{batchID1}, nil, nil, str("  ")); err != nil {
		t.Fatalf("Apply clear: %v", err)
	}
	if w.group == nil || *w.group != "" {
		t.Fatalf("clear: group %v", w.group)
	}
	if _, err := svc.Apply(ctx, []string{batchID1}, map[string]interface{}{"color": "red"}, nil, nil); err != nil {
		t.Fatalf("Apply omitted: %v", err)
	}
	if w.group != nil {
		t.Fatalf("omitted: group %v, want nil", *w.group)
	}

	for name, tc := range map[string]struct {
		groups *fakeBatchGroups
		code   string
		want   string
		valid  bool
	}{
		"every product": {batchGroups(), "basic", `"basic" is on every product`, true},
		"unknown":       {batchGroups(), "nope", `"nope" does not exist`, true},
		"read failure":  {&fakeBatchGroups{err: fmt.Errorf("boom")}, "toys", "boom", false},
		"not wired":     {nil, "toys", "not configured", false},
	} {
		t.Run(name, func(t *testing.T) {
			w := &fakeBatchWriter{}
			svc := adminApp.NewProductAttributeBatch(batchDefs(), w)
			if tc.groups != nil {
				svc = svc.WithGroups(tc.groups)
			}
			_, err := svc.Apply(ctx, []string{batchID1}, nil, nil, str(tc.code))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if apperror.Is(err, apperror.CodeValidation) != tc.valid {
				t.Fatalf("validation = %v, want %v (%v)", !tc.valid, tc.valid, err)
			}
			if w.calls != 0 {
				t.Fatalf("writer called %d times", w.calls)
			}
		})
	}

	// Clearing needs no groups at all.
	w = &fakeBatchWriter{}
	if _, err := adminApp.NewProductAttributeBatch(batchDefs(), w).Apply(ctx, []string{batchID1}, nil, nil, str("")); err != nil || w.calls != 1 {
		t.Fatalf("clear unwired: %v calls %d", err, w.calls)
	}
}

func TestProductAttributeBatch_ChoosableGroups(t *testing.T) {
	ctx := context.Background()
	got, err := adminApp.NewProductAttributeBatch(batchDefs(), &fakeBatchWriter{}).WithGroups(batchGroups()).ChoosableGroups(ctx)
	if err != nil {
		t.Fatalf("ChoosableGroups: %v", err)
	}
	if len(got) != 2 || got[0].Code != "apparel" || got[1].Code != "toys" {
		t.Fatalf("groups = %+v, want apparel, toys", got)
	}
	if _, err := adminApp.NewProductAttributeBatch(batchDefs(), &fakeBatchWriter{}).WithGroups(&fakeBatchGroups{err: fmt.Errorf("boom")}).ChoosableGroups(ctx); err == nil {
		t.Fatal("want read error")
	}
	if got, err := adminApp.NewProductAttributeBatch(batchDefs(), &fakeBatchWriter{}).ChoosableGroups(ctx); err != nil || len(got) != 0 {
		t.Fatalf("unwired = %v %v", got, err)
	}
}
