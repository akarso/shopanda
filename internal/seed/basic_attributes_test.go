package seed

import (
	"context"
	"io"
	"testing"

	adminApp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type memConfigRepo struct {
	store map[string]interface{}
}

func newMemConfigRepo() *memConfigRepo {
	return &memConfigRepo{store: make(map[string]interface{})}
}

func (m *memConfigRepo) Get(_ context.Context, key string) (interface{}, error) {
	return m.store[key], nil
}

func (m *memConfigRepo) Set(_ context.Context, key string, value interface{}) error {
	m.store[key] = value
	return nil
}

func (m *memConfigRepo) SetMany(_ context.Context, entries map[string]interface{}) error {
	for k, v := range entries {
		m.store[k] = v
	}
	return nil
}

func (m *memConfigRepo) Delete(_ context.Context, key string) error {
	delete(m.store, key)
	return nil
}

func (m *memConfigRepo) All(_ context.Context) ([]config.Entry, error) {
	out := make([]config.Entry, 0, len(m.store))
	for k, v := range m.store {
		out = append(out, config.Entry{Key: k, Value: v})
	}
	return out, nil
}

func quietLogger() logger.Logger { return logger.NewWithWriter(io.Discard, "error") }

func TestBasicAttributesSeeder_Name(t *testing.T) {
	if got := (&BasicAttributesSeeder{}).Name(); got != "basic-attributes" {
		t.Fatalf("Name() = %q", got)
	}
}

func TestSeedBasicAttributes_CreatesOptionalGroup(t *testing.T) {
	ctx := context.Background()
	cfg := newMemConfigRepo()
	if err := seedBasicAttributes(ctx, cfg, quietLogger()); err != nil {
		t.Fatal(err)
	}
	store := adminApp.NewAttributeStore(cfg)
	group, err := store.GetGroup(ctx, BasicAttributeGroupCode)
	if err != nil {
		t.Fatalf("basic group: %v", err)
	}
	if group.Label != "Basic" {
		t.Errorf("label = %q, want Basic", group.Label)
	}
	want := []string{"brand", "ean", "mpn", "country_of_origin", "length_cm", "width_cm", "height_cm", "warranty_months", "condition"}
	if len(group.Attributes) != len(want) {
		t.Fatalf("group attributes = %v, want %v", group.Attributes, want)
	}
	for i := range want {
		if group.Attributes[i] != want[i] {
			t.Fatalf("group attributes = %v, want %v", group.Attributes, want)
		}
	}
	attrs, err := store.ListAttributes(ctx, BasicAttributeGroupCode)
	if err != nil {
		t.Fatal(err)
	}
	byCode := map[string]catalog.Attribute{}
	for _, a := range attrs {
		if a.Required {
			t.Errorf("attribute %q must be optional", a.Code)
		}
		byCode[a.Code] = a
	}
	if byCode["brand"].Type != catalog.AttributeTypeSelect {
		t.Errorf("brand type = %q, want select", byCode["brand"].Type)
	}
	if c := byCode["condition"]; c.Type != catalog.AttributeTypeSelect || len(c.Options) != 2 || c.Options[0].Value != "new" || c.Options[1].Value != "used" {
		t.Errorf("condition = %+v, want select new/used", c)
	}
	for _, code := range []string{"length_cm", "width_cm", "height_cm", "warranty_months"} {
		if byCode[code].Type != catalog.AttributeTypeNumber {
			t.Errorf("%s type = %q, want number", code, byCode[code].Type)
		}
	}
	for _, code := range []string{"ean", "mpn", "country_of_origin"} {
		if byCode[code].Type != catalog.AttributeTypeText {
			t.Errorf("%s type = %q, want text", code, byCode[code].Type)
		}
	}
}

// The group is seeded once. A merchant who edits or removes it must not get
// it back on the next `seed` run.
func TestSeedBasicAttributes_KeepsMerchantEdits(t *testing.T) {
	ctx := context.Background()
	cfg := newMemConfigRepo()
	store := adminApp.NewAttributeStore(cfg)
	// A merchant already has their own text "brand" before the first seed.
	if err := store.CreateAttribute(ctx, catalog.Attribute{Code: "brand", Label: "Maker", Type: catalog.AttributeTypeText}); err != nil {
		t.Fatal(err)
	}
	if err := seedBasicAttributes(ctx, cfg, quietLogger()); err != nil {
		t.Fatal(err)
	}
	brand, err := store.GetAttribute(ctx, "brand")
	if err != nil {
		t.Fatal(err)
	}
	if brand.Label != "Maker" || brand.Type != catalog.AttributeTypeText {
		t.Fatalf("existing brand overwritten: %+v", brand)
	}

	if err := store.DeleteGroup(ctx, BasicAttributeGroupCode); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteAttribute(ctx, "condition"); err != nil {
		t.Fatal(err)
	}
	if err := seedBasicAttributes(ctx, cfg, quietLogger()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetGroup(ctx, BasicAttributeGroupCode); err == nil {
		t.Fatal("removed basic group was seeded again")
	}
	if _, err := store.GetAttribute(ctx, "condition"); err == nil {
		t.Fatal("removed condition attribute was seeded again")
	}
}
