package checkoutmethod

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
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

func (m *memoryRawSettings) ListForStoreRaw(_ context.Context, kind Kind, storeID string) ([]Settings, error) {
	var result []Settings
	for _, row := range m.rows {
		if row.Kind == kind && (row.StoreID == "" || row.StoreID == storeID) {
			result = append(result, row)
		}
	}
	return result, nil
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
	fixture := func(t *testing.T) (Repository, *memoryRawSettings) {
		t.Helper()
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
		}}
		repo, err := NewSchemaRepository(raw, func(_ Kind, code string) Schema {
			if code == "flat_rate" {
				return schema
			}
			return Schema{}
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return repo, raw
	}
	want := map[string]any{"amount": int64(700)}

	t.Run("projection", func(t *testing.T) {
		repo, _ := fixture(t)
		row, err := repo.Get(ctx, KindShipping, "flat_rate", "pl")
		if err != nil || row == nil || !reflect.DeepEqual(row.Fields, want) {
			t.Fatalf("Get: got %+v, %v", row, err)
		}
		rows, err := repo.List(ctx, KindShipping)
		if err != nil || len(rows) != 2 || !reflect.DeepEqual(rows[0].Fields, want) || len(rows[1].Fields) != 0 {
			t.Fatalf("List: got %+v, %v", rows, err)
		}
	})
	t.Run("copy independence", func(t *testing.T) {
		repo, raw := fixture(t)
		row, err := repo.Get(ctx, KindShipping, "flat_rate", "pl")
		if err != nil || row == nil || row.AllowedCountries == nil {
			t.Fatalf("Get: got %+v, %v", row, err)
		}
		rows, err := repo.List(ctx, KindShipping)
		if err != nil || len(rows) == 0 || rows[0].AllowedCountries == nil {
			t.Fatalf("List: got %+v, %v", rows, err)
		}
		(*row.AllowedCountries)[0] = "GB"
		(*rows[0].AllowedCountries)[0] = "DE"
		row.Fields["amount"] = int64(100)
		if got := (*raw.rows[0].AllowedCountries)[0]; got != "PL" {
			t.Fatalf("country lists share storage: %s", got)
		}
		if len(raw.rows[0].Fields) != 4 || raw.rows[0].Fields["amount"] != float64(700) {
			t.Fatal("projecting rows changed the underlying storage")
		}
	})
	t.Run("read miss", func(t *testing.T) {
		repo, _ := fixture(t)
		if row, err := repo.Get(ctx, KindShipping, "missing", ""); err != nil || row != nil {
			t.Fatalf("Get miss: got %+v, %v", row, err)
		}
	})
	t.Run("rejected deletes", func(t *testing.T) {
		repo, raw := fixture(t)
		for _, key := range []methodKey{{"bad", "flat_rate"}, {KindShipping, "BAD"}} {
			requireAppError(t, repo.Delete(ctx, key.kind, key.code, ""), apperror.CodeValidation)
		}
		if raw.deleteCalls != 0 {
			t.Fatal("invalid delete reached raw storage")
		}
	})
	t.Run("rejected writes", func(t *testing.T) {
		repo, raw := fixture(t)
		_, err := repo.Upsert(ctx, Settings{Kind: KindShipping, Code: "flat_rate", MinOrderTotal: ptr(int64(100))})
		requireAppError(t, err, apperror.CodeValidation)
		for _, fields := range []map[string]any{
			{"secret_key": "private"}, {"unknown_key": true}, {"label": "global only"}, {"amount": "700"},
		} {
			_, err := repo.Upsert(ctx, Settings{Kind: KindShipping, Code: "flat_rate", StoreID: "pl", Fields: fields})
			requireAppError(t, err, apperror.CodeValidation)
		}
		if raw.saved != nil {
			t.Fatal("a rejected write reached storage")
		}
	})
	t.Run("replacement returns revision", func(t *testing.T) {
		repo, raw := fixture(t)
		row, err := repo.Get(ctx, KindShipping, "flat_rate", "pl")
		if err != nil || row == nil {
			t.Fatalf("Get: got %+v, %v", row, err)
		}
		revision, err := repo.Upsert(ctx, *row)
		if err != nil || revision != 42 || raw.saved == nil || !reflect.DeepEqual(raw.saved.Fields, want) {
			t.Fatalf("expected full replacement and returned revision, got %+v, %d, %v", raw.saved, revision, err)
		}
	})
}

func TestSchemaRepositoryInvalidSchema(t *testing.T) {
	const code = "shared_code"
	fixture := func(t *testing.T, report func(context.Context, Kind, string, error)) (Repository, *memoryRawSettings) {
		t.Helper()
		raw := &memoryRawSettings{rows: []Settings{
			{Kind: KindShipping, Code: code, StoreID: "pl", Fields: map[string]any{"secret_key": "imported"}},
			{Kind: KindPayment, Code: code, Fields: map[string]any{"label": "Payment"}},
		}}
		repo, err := NewSchemaRepository(raw, func(kind Kind, _ string) Schema {
			if kind == KindShipping {
				return Schema{Fields: []FieldSpec{{Key: "secret_key", Type: FieldTypeString, Scope: FieldScopeGlobal, Secret: true}}}
			}
			return Schema{Fields: []FieldSpec{{Key: "label", Type: FieldTypeString, Scope: FieldScopeGlobal}}}
		}, report)
		if err != nil {
			t.Fatal(err)
		}
		return repo, raw
	}
	t.Run("reads preserve common settings and report once", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var reports atomic.Int32
		repo, _ := fixture(t, func(gotContext context.Context, kind Kind, gotCode string, err error) {
			reports.Add(1)
			if gotContext != ctx || kind != KindShipping || gotCode != code {
				t.Errorf("wrong report context or method: %v, %s/%s", gotContext, kind, gotCode)
			}
			var appErr *apperror.Error
			if !errors.As(err, &appErr) || appErr.Code != apperror.CodeInternal {
				t.Errorf("unexpected report error: %v", err)
			}
		})
		var reads sync.WaitGroup
		for range 8 {
			reads.Go(func() {
				row, err := repo.Get(ctx, KindShipping, code, "pl")
				if err != nil || row == nil || len(row.Fields) != 0 || row.StoreID != "pl" {
					t.Errorf("Get with invalid schema: %+v, %v", row, err)
				}
				rows, err := repo.List(ctx, KindShipping)
				if err != nil || len(rows) != 2 || len(rows[0].Fields) != 0 || rows[1].Fields["label"] != "Payment" {
					t.Errorf("List with one invalid schema: %+v, %v", rows, err)
				}
			})
		}
		reads.Wait()
		if got := reports.Load(); got != 1 {
			t.Fatalf("expected one report across requests, got %d", got)
		}
	})
	t.Run("writes fail before storage", func(t *testing.T) {
		repo, raw := fixture(t, nil)
		_, err := repo.Upsert(context.Background(), Settings{Kind: KindShipping, Code: code, StoreID: "pl"})
		requireAppError(t, err, apperror.CodeInternal)
		if raw.saved != nil {
			t.Fatal("an invalid schema reached storage")
		}
	})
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
	repo, err := NewSchemaRepository(raw, func(Kind, string) Schema { return schema }, nil)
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

func TestSchemaRepositoryCachesIndependentSchemaPerMethod(t *testing.T) {
	ctx := context.Background()
	schema := Schema{Fields: []FieldSpec{{Key: "carrier", Type: FieldTypeSelect, Scope: FieldScopeStore, Options: []string{"dpd"}}}}
	raw := &memoryRawSettings{rows: []Settings{
		{Kind: KindShipping, Code: "shared_code", Fields: map[string]any{"carrier": "dpd"}},
		{Kind: KindPayment, Code: "shared_code", Fields: map[string]any{"carrier": "dpd"}},
	}}
	lookups := map[methodKey]int{}
	repo, err := NewSchemaRepository(raw, func(kind Kind, code string) Schema {
		lookups[methodKey{kind, code}]++
		return schema
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.List(ctx, KindShipping); err != nil {
		t.Fatal(err)
	}
	schema.Fields[0].Options[0] = "changed"
	schema.Fields[0].Key = "changed"
	for range 3 {
		for _, kind := range []Kind{KindShipping, KindPayment} {
			row, err := repo.Get(ctx, kind, "shared_code", "")
			if err != nil || row == nil || row.Fields["carrier"] != "dpd" {
				t.Fatalf("%s Get: %+v, %v", kind, row, err)
			}
		}
		if _, err := repo.List(ctx, KindShipping); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(lookups, map[methodKey]int{{KindShipping, "shared_code"}: 1, {KindPayment, "shared_code"}: 1}) {
		t.Fatalf("unexpected schema lookup counts: %v", lookups)
	}
}
