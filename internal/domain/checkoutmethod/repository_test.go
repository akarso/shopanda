package checkoutmethod

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

type memoryRawSettings struct {
	rows  []Settings
	saved *Settings
}

func (m *memoryRawSettings) ListRaw(context.Context, Kind) ([]Settings, error) {
	return m.rows, nil
}

func (m *memoryRawSettings) GetRaw(context.Context, Kind, string, string) (*Settings, error) {
	return &m.rows[0], nil
}

func (m *memoryRawSettings) UpsertRaw(_ context.Context, settings Settings) (int64, error) {
	m.saved = &settings
	return 42, nil
}

func (m *memoryRawSettings) DeleteRaw(context.Context, Kind, string, string) error {
	return nil
}

func TestSchemaRepositoryEnforcesRulesWithRawStorage(t *testing.T) {
	ctx := context.Background()
	schema := Schema{Fields: []FieldSpec{
		{Key: "amount", Type: FieldTypeMoney, Scope: FieldScopeStore},
		{Key: "label", Type: FieldTypeString, Scope: FieldScopeGlobal},
		{Key: "secret_key", Type: FieldTypeString, Scope: FieldScopeGlobal, Secret: true, EnvVar: "TEST_KEY"},
	}}
	raw := &memoryRawSettings{rows: []Settings{
		{Kind: KindShipping, Code: "flat_rate", StoreID: "pl", Fields: map[string]any{
			"amount": float64(700), "label": "global-only", "secret_key": "imported", "unknown_key": true,
		}},
		{Kind: KindShipping, Code: "unregistered", Fields: map[string]any{"secret_key": "imported"}},
	}}
	repo, err := NewSchemaRepository(raw, func(_ Kind, code string) Schema {
		if code == "flat_rate" {
			return schema
		}
		return Schema{}
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"amount": int64(700)}
	row, err := repo.Get(ctx, KindShipping, "flat_rate", "pl")
	if err != nil || row == nil || !reflect.DeepEqual(row.Fields, want) {
		t.Fatalf("Get: got %+v, %v", row, err)
	}
	rows, err := repo.List(ctx, KindShipping)
	if err != nil || len(rows) != 2 || !reflect.DeepEqual(rows[0].Fields, want) || len(rows[1].Fields) != 0 {
		t.Fatalf("List: got %+v, %v", rows, err)
	}
	if len(raw.rows[0].Fields) != 4 {
		t.Fatal("projecting rows changed the underlying storage")
	}

	for _, fields := range []map[string]any{
		{"secret_key": "private"}, {"unknown_key": true}, {"label": "global only"}, {"amount": "700"},
	} {
		if _, err := repo.Upsert(ctx, Settings{Kind: KindShipping, Code: "flat_rate", StoreID: "pl", Fields: fields}); err == nil {
			t.Fatalf("unexpected acceptance of field keys %v", fields)
		}
		if raw.saved != nil {
			t.Fatal("a rejected write reached storage")
		}
	}
	revision, err := repo.Upsert(ctx, *row)
	if err != nil || revision != 42 || raw.saved == nil || !reflect.DeepEqual(raw.saved.Fields, want) {
		t.Fatalf("expected full replacement and returned revision, got %+v, %d, %v", raw.saved, revision, err)
	}
	schema.Fields[2].EnvVar = ""
	if _, err := repo.Get(ctx, KindShipping, "flat_rate", "pl"); err == nil {
		t.Fatal("expected invalid schema to fail closed")
	}
}

func TestNormalizeFieldsReportsFirstInvalidKeyInOrder(t *testing.T) {
	settings := &Settings{Fields: map[string]any{"zz": true, "aa": true}}
	if _, err := (Schema{}).NormalizeFields(settings); err == nil || !strings.Contains(err.Error(), `"aa"`) {
		t.Fatalf("expected first invalid key to be aa, got %v", err)
	}
}
