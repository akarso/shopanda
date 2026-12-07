package checkoutmethod

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

type memoryRawSettings struct {
	rows        []Settings
	saved       *Settings
	deleteCalls int
}

func (m *memoryRawSettings) ListRaw(context.Context, Kind) ([]Settings, error) {
	return m.rows, nil
}

func (m *memoryRawSettings) GetRaw(_ context.Context, kind Kind, code, storeID string) (*Settings, error) {
	for i := range m.rows {
		row := &m.rows[i]
		if row.Kind == kind && row.Code == code && row.StoreID == storeID {
			return row, nil
		}
	}
	return nil, nil
}

func (m *memoryRawSettings) UpsertRaw(_ context.Context, settings Settings) (int64, error) {
	m.saved = &settings
	return 42, nil
}

func (m *memoryRawSettings) DeleteRaw(context.Context, Kind, string, string) error {
	m.deleteCalls++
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
		{Kind: KindShipping, Code: "flat_rate", StoreID: "pl", AllowedCountries: ptr([]string{"PL"}), Fields: map[string]any{
			"amount": float64(700), "label": "global-only", "secret_key": "imported", "unknown_key": true,
		}},
		{Kind: KindShipping, Code: "unregistered", Fields: map[string]any{"secret_key": "imported"}},
		{Kind: KindShipping, Code: "other_method", Fields: map[string]any{"label": "Other"}},
	}}
	repo, err := NewSchemaRepository(raw, func(_ Kind, code string) Schema {
		if code == "flat_rate" {
			return schema
		}
		if code == "other_method" {
			return Schema{Fields: []FieldSpec{schema.Fields[1]}}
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
	if err != nil || len(rows) != 3 || !reflect.DeepEqual(rows[0].Fields, want) || len(rows[1].Fields) != 0 {
		t.Fatalf("List: got %+v, %v", rows, err)
	}
	if len(raw.rows[0].Fields) != 4 {
		t.Fatal("projecting rows changed the underlying storage")
	}

	(*row.AllowedCountries)[0] = "GB"
	(*rows[0].AllowedCountries)[0] = "DE"
	if got := (*raw.rows[0].AllowedCountries)[0]; got != "PL" {
		t.Fatalf("country lists share storage: %s", got)
	}
	if missing, err := repo.Get(ctx, KindShipping, "missing", ""); err != nil || missing != nil {
		t.Fatalf("Get miss: got %+v, %v", missing, err)
	}
	for _, key := range []struct {
		kind Kind
		code string
	}{{"bad", "flat_rate"}, {KindShipping, "BAD"}} {
		requireAppError(t, repo.Delete(ctx, key.kind, key.code, ""), apperror.CodeValidation)
	}
	if raw.deleteCalls != 0 {
		t.Fatal("invalid delete reached raw storage")
	}
	_, err = repo.Upsert(ctx, Settings{Kind: KindShipping, Code: "flat_rate", MinOrderTotal: ptr(int64(100))})
	requireAppError(t, err, apperror.CodeValidation)

	for _, fields := range []map[string]any{
		{"secret_key": "private"}, {"unknown_key": true}, {"label": "global only"}, {"amount": "700"},
	} {
		_, err := repo.Upsert(ctx, Settings{Kind: KindShipping, Code: "flat_rate", StoreID: "pl", Fields: fields})
		requireAppError(t, err, apperror.CodeValidation)
		if raw.saved != nil {
			t.Fatal("a rejected write reached storage")
		}
	}
	revision, err := repo.Upsert(ctx, *row)
	if err != nil || revision != 42 || raw.saved == nil || !reflect.DeepEqual(raw.saved.Fields, want) {
		t.Fatalf("expected full replacement and returned revision, got %+v, %d, %v", raw.saved, revision, err)
	}
	schema.Fields[2].EnvVar = ""
	row, err = repo.Get(ctx, KindShipping, "flat_rate", "pl")
	if err != nil || row == nil || len(row.Fields) != 0 || row.StoreID != "pl" {
		t.Fatalf("Get with invalid schema: %+v, %v", row, err)
	}
	rows, err = repo.List(ctx, KindShipping)
	if err != nil || len(rows) != 3 || len(rows[0].Fields) != 0 || rows[2].Fields["label"] != "Other" {
		t.Fatalf("List with one invalid schema: %+v, %v", rows, err)
	}
	_, err = repo.Upsert(ctx, *row)
	requireAppError(t, err, apperror.CodeInternal)
}

func TestNormalizeFieldsReportsFirstInvalidKeyInOrder(t *testing.T) {
	settings := &Settings{Fields: map[string]any{"zz": true, "aa": true}}
	if _, err := (Schema{}).NormalizeFields(settings); err == nil || !strings.Contains(err.Error(), `"aa"`) {
		t.Fatalf("expected first invalid key to be aa, got %v", err)
	}
}

func TestSchemaRepositoryRejectsOversizeFieldsBeforeStorage(t *testing.T) {
	raw := &memoryRawSettings{}
	schema := Schema{}
	settings := Settings{Kind: KindShipping, Code: "flat_rate", Fields: map[string]any{}}
	for i := range 33 {
		key := fmt.Sprintf("field_%02d", i)
		schema.Fields = append(schema.Fields, FieldSpec{Key: key, Type: FieldTypeText, Scope: FieldScopeGlobal})
		settings.Fields[key] = strings.Repeat("x", 2000)
	}
	repo, err := NewSchemaRepository(raw, func(Kind, string) Schema { return schema })
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Upsert(context.Background(), settings)
	requireAppError(t, err, apperror.CodeValidation)
	if !strings.Contains(err.Error(), "64 KiB") || raw.saved != nil {
		t.Fatalf("expected size rejection before storage, got %v", err)
	}
}

func requireAppError(t *testing.T, err error, code apperror.Code) {
	t.Helper()
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != code {
		t.Fatalf("expected %s error, got %v", code, err)
	}
}
