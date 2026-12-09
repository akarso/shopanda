package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/migrate"
	"github.com/jackc/pgx/v5/pgconn"
)

func checkoutSettingPtr[T any](value T) *T { return &value }

func newSchemaCheckoutRepo(t *testing.T, db *sql.DB, lookup func(checkoutmethod.Kind, string) checkoutmethod.Schema) (checkoutmethod.Repository, error) {
	t.Helper()
	raw, err := postgres.NewCheckoutMethodSettingsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	return checkoutmethod.NewSchemaRepository(raw, lookup, nil)
}

func TestCheckoutMethodSettingsRepo_NilDB(t *testing.T) {
	if _, err := postgres.NewCheckoutMethodSettingsRepo(nil); err == nil {
		t.Fatal("expected an error for nil DB")
	}
}

func TestCheckoutMethodSettingsRepo(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kind := checkoutmethod.KindShipping
	code := "phase20_checkout_test"
	storeID := "phase20-checkout-test"
	schema := checkoutmethod.Schema{Fields: []checkoutmethod.FieldSpec{
		{Key: "amount", Type: checkoutmethod.FieldTypeMoney, Scope: checkoutmethod.FieldScopeStore, Default: int64(500)},
		{Key: "note", Type: checkoutmethod.FieldTypeText, Scope: checkoutmethod.FieldScopeGlobal},
		{Key: "secret_key", Type: checkoutmethod.FieldTypeString, Scope: checkoutmethod.FieldScopeGlobal, Secret: true, EnvVar: "SHIPPING_KEY"},
	}}
	repo, err := newSchemaCheckoutRepo(t, db, func(k checkoutmethod.Kind, c string) checkoutmethod.Schema {
		if k == kind && c == code {
			return schema
		}
		return checkoutmethod.Schema{}
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM checkout_method_settings WHERE kind = $1 AND code = $2", kind, code)
		mustExec(t, db, "DELETE FROM stores WHERE id = $1", storeID)
	})
	get := func(store string) *checkoutmethod.Settings {
		t.Helper()
		got, err := repo.Get(ctx, kind, code, store)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	save := func(settings checkoutmethod.Settings) int64 {
		t.Helper()
		revision, err := repo.Upsert(ctx, settings)
		if err != nil {
			t.Fatal(err)
		}
		return revision
	}
	if got := get(""); got != nil {
		t.Fatalf("expected a miss, got %+v", got)
	}
	global := checkoutmethod.Settings{
		Kind: kind, Code: code, Enabled: checkoutSettingPtr(false), Title: checkoutSettingPtr("  Kurier "),
		SortOrder: checkoutSettingPtr(0), AllowedCountries: checkoutSettingPtr([]string{" pl"}),
		Fields: map[string]any{"amount": int64(9007199254740993), "note": "x"},
	}
	insertedRevision := save(global)
	got := get("")
	if got == nil || got.UpdatedAt.IsZero() || got.Revision <= 0 || got.Revision != insertedRevision {
		t.Fatalf("expected saved row with timestamp, got %+v", got)
	}
	want := global
	want.Title = checkoutSettingPtr("Kurier")
	want.AllowedCountries = checkoutSettingPtr([]string{"PL"})
	firstRevision := got.Revision
	want.Revision = firstRevision
	want.UpdatedAt = got.UpdatedAt
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("got %+v, want %+v", *got, want)
	}

	if gotAmount := checkoutmethod.Resolve(schema, got, nil).Fields["amount"]; gotAmount != int64(9007199254740993) {
		t.Fatalf("expected exact int64 money amount after PostgreSQL round trip, got %v (%T)", gotAmount, gotAmount)
	}
	assertCheckViolation := func(query string, args ...any) {
		t.Helper()
		_, err := db.Exec(query, args...)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Fatalf("expected PostgreSQL check violation, got %v", err)
		}
	}
	assertCheckViolation("UPDATE checkout_method_settings SET min_order_total = 1 WHERE kind = $1 AND code = $2", kind, code)
	assertCheckViolation("UPDATE checkout_method_settings SET fields = 'null'::jsonb WHERE kind = $1 AND code = $2", kind, code)
	assertCheckViolation("UPDATE checkout_method_settings SET fields = '[]'::jsonb WHERE kind = $1 AND code = $2", kind, code)

	// Simulate an import bypassing repository write validation.
	mustExec(t, db, "UPDATE checkout_method_settings SET fields = fields || $3::jsonb WHERE kind = $1 AND code = $2", kind, code, `{"secret_key":"imported","unknown_key":true,"note":false}`)
	publicFields := map[string]any{"amount": int64(9007199254740993)}
	imported := get("")
	if imported == nil || !reflect.DeepEqual(imported.Fields, publicFields) {
		t.Fatalf("Get exposed invalid or private imported settings: %+v", imported)
	}
	importedList, err := repo.List(ctx, kind)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range importedList {
		if row.Code == code && !reflect.DeepEqual(row.Fields, publicFields) {
			t.Fatalf("List exposed invalid or private imported settings: %+v", row)
		}
	}

	replacementRevision := save(checkoutmethod.Settings{Kind: kind, Code: code, Title: checkoutSettingPtr("Flat")})
	got = get("")
	if got == nil || got.Revision <= firstRevision || got.Revision != replacementRevision || got.Title == nil || *got.Title != "Flat" || got.Enabled != nil || got.SortOrder != nil ||
		got.AllowedCountries != nil || got.MinOrderTotal != nil || got.MaxOrderTotal != nil || len(got.Fields) != 0 {
		t.Fatalf("expected a replacement row, got %+v", got)
	}

	mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,'Phase 20 test','PLN','PL')", storeID)
	save(checkoutmethod.Settings{Kind: kind, Code: code, StoreID: storeID, AllowedCountries: checkoutSettingPtr([]string{}), MinOrderTotal: checkoutSettingPtr(int64(0)), MaxOrderTotal: checkoutSettingPtr(int64(1500))})
	got = get(storeID)
	if got == nil || got.AllowedCountries == nil || *got.AllowedCountries == nil || len(*got.AllowedCountries) != 0 {
		t.Fatalf("expected explicit empty list, got %+v", got)
	}
	if got.MinOrderTotal == nil || *got.MinOrderTotal != 0 || got.MaxOrderTotal == nil || *got.MaxOrderTotal != 1500 {
		t.Fatalf("expected store order total limits, got %+v", got)
	}

	assertCheckViolation("UPDATE checkout_method_settings SET min_order_total = -1 WHERE store_id = $1", storeID)
	assertCheckViolation("UPDATE checkout_method_settings SET min_order_total = 2000 WHERE store_id = $1", storeID)
	if _, err := repo.Upsert(ctx, checkoutmethod.Settings{Kind: kind, Code: code, StoreID: storeID, Fields: map[string]any{"note": "global-only"}}); err == nil {
		t.Fatal("expected write to reject the global-only field")
	}

	list, err := repo.List(ctx, kind)
	if err != nil {
		t.Fatal(err)
	}
	var scopes []string
	for _, row := range list {
		if row.Code == code {
			if row.Revision <= firstRevision {
				t.Fatalf("missing new revision: %+v", row)
			}
			scopes = append(scopes, row.StoreID)
		}
	}
	if !reflect.DeepEqual(scopes, []string{"", storeID}) {
		t.Fatalf("unexpected scope order: %v", scopes)
	}

	mustExec(t, db, "DELETE FROM stores WHERE id = $1", storeID)
	if get(storeID) != nil || get("") == nil {
		t.Fatal("store deletion must remove only its override")
	}
	for range 2 {
		if err := repo.Delete(ctx, kind, code, ""); err != nil {
			t.Fatal(err)
		}
		if get("") != nil {
			t.Fatal("expected global row to be deleted")
		}
	}
	save(global)
	if recreated := get(""); recreated == nil || recreated.Revision <= got.Revision {
		t.Fatalf("expected a fresh revision after delete and recreate, got %+v", recreated)
	}
}

func TestCheckoutMethodSettingsRepo_RejectsInvalid(t *testing.T) {
	// An unopened DB ensures invalid settings are rejected before reaching SQL.
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := checkoutmethod.Schema{Fields: []checkoutmethod.FieldSpec{
		{Key: "amount", Type: checkoutmethod.FieldTypeMoney, Scope: checkoutmethod.FieldScopeStore},
		{Key: "secret_key", Type: checkoutmethod.FieldTypeString, Scope: checkoutmethod.FieldScopeGlobal, Secret: true, EnvVar: "TOKEN"},
	}}
	repo, err := newSchemaCheckoutRepo(t, db, func(checkoutmethod.Kind, string) checkoutmethod.Schema { return schema })
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.Upsert(context.Background(), checkoutmethod.Settings{Kind: checkoutmethod.KindShipping, Code: "Bad-Code"})
	if err == nil || !strings.Contains(err.Error(), "invalid checkout method code") {
		t.Fatalf("expected code validation error, got %v", err)
	}
	if _, err := repo.Get(context.Background(), checkoutmethod.KindShipping, "Bad-Code", ""); err == nil || !strings.Contains(err.Error(), "invalid checkout method code") {
		t.Fatalf("expected code validation error on get, got %v", err)
	}
	if err := repo.Delete(context.Background(), "other", "valid_code", ""); err == nil || !strings.Contains(err.Error(), "invalid checkout method kind") {
		t.Fatalf("expected kind validation error on delete, got %v", err)
	}
	for _, fields := range []map[string]any{
		{"amount": "abc"}, {"amount": -1}, {"secret_key": "private"}, {"unknown_key": true},
	} {
		_, err := repo.Upsert(context.Background(), checkoutmethod.Settings{Kind: checkoutmethod.KindShipping, Code: "valid_code", Fields: fields})
		if err == nil || !strings.Contains(err.Error(), "checkout method field") {
			t.Fatalf("expected validation before SQL, got %v", err)
		}
	}
}

func TestCheckoutMethodSettingsRepo_FieldsSize(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	const code = "phase20_size_test"
	kind := checkoutmethod.KindShipping
	ctx := context.Background()
	schema := checkoutmethod.Schema{}
	fields := make(map[string]any)
	for i := range 33 {
		key := fmt.Sprintf("field_%02d", i)
		schema.Fields = append(schema.Fields, checkoutmethod.FieldSpec{Key: key, Type: checkoutmethod.FieldTypeText, Scope: checkoutmethod.FieldScopeGlobal})
		fields[key] = ""
	}
	empty, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	remaining := 64*1024 - len(empty)
	for i := range 33 {
		size := min(remaining, 2000)
		fields[fmt.Sprintf("field_%02d", i)] = strings.Repeat("x", size)
		remaining -= size
	}
	if remaining != 0 {
		t.Fatal("test could not construct 64 KiB of valid fields")
	}
	repo, err := newSchemaCheckoutRepo(t, db, func(checkoutmethod.Kind, string) checkoutmethod.Schema { return schema })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mustExec(t, db, "DELETE FROM checkout_method_settings WHERE kind=$1 AND code=$2", kind, code) })
	settings := checkoutmethod.Settings{Kind: kind, Code: code, Fields: fields}
	if _, err := repo.Upsert(ctx, settings); err != nil {
		t.Fatalf("exactly 64 KiB must be accepted: %v", err)
	}
	fields["field_32"] = fields["field_32"].(string) + "x"
	if _, err := repo.Upsert(ctx, settings); err == nil || !strings.Contains(err.Error(), "exceed 64 KiB") {
		t.Fatalf("expected size rejection at 64 KiB + 1 byte, got %v", err)
	}
}

func TestCheckoutMethodSettingsRepo_ConditionalWrites(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kind, code := checkoutmethod.KindShipping, "phase20_conditional"
	raw, err := postgres.NewCheckoutMethodSettingsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := checkoutmethod.NewConditionalSchemaRepository(raw, func(checkoutmethod.Kind, string) checkoutmethod.Schema {
		return checkoutmethod.Schema{}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM checkout_method_settings WHERE kind = $1 AND code = $2", kind, code)
	})
	row := checkoutmethod.Settings{Kind: kind, Code: code, Enabled: checkoutSettingPtr(true)}
	stale := func(err error) {
		t.Helper()
		if !apperror.Is(err, apperror.CodePreconditionFailed) {
			t.Fatalf("want precondition_failed, got %v", err)
		}
	}

	rev1, err := repo.UpsertIf(ctx, row, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpsertIf(ctx, row, 0)
	stale(err)
	rev2, err := repo.UpsertIf(ctx, row, rev1)
	if err != nil || rev2 <= rev1 {
		t.Fatalf("update: rev=%d err=%v", rev2, err)
	}
	_, err = repo.UpsertIf(ctx, row, rev1)
	stale(err)
	stale(repo.DeleteIf(ctx, kind, code, "", rev1))
	if err := repo.DeleteIf(ctx, kind, code, "", rev2); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpsertIf(ctx, row, 0); err != nil {
		t.Fatal(err)
	}
	stale(repo.DeleteIf(ctx, kind, code, "", rev2))
}

func TestCheckoutMethodSettingsRepo_ConcurrentWritesOneWinner(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kind, code := checkoutmethod.KindShipping, "phase20_race"
	raw, err := postgres.NewCheckoutMethodSettingsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := checkoutmethod.NewConditionalSchemaRepository(raw, func(checkoutmethod.Kind, string) checkoutmethod.Schema {
		return checkoutmethod.Schema{}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mustExec(t, db, "DELETE FROM checkout_method_settings WHERE kind = $1 AND code = $2", kind, code)
	})
	row := checkoutmethod.Settings{Kind: kind, Code: code, Enabled: checkoutSettingPtr(true)}

	race := func(name string, run func() error) {
		t.Helper()
		const n = 16
		results := make(chan error, n)
		start := make(chan struct{})
		for i := 0; i < n; i++ {
			go func() { <-start; results <- run() }()
		}
		close(start)
		wins := 0
		for i := 0; i < n; i++ {
			err := <-results
			switch {
			case err == nil:
				wins++
			case apperror.Is(err, apperror.CodePreconditionFailed):
			default:
				t.Fatalf("%s: unexpected error %v", name, err)
			}
		}
		if wins != 1 {
			t.Fatalf("%s: %d writers won, want exactly 1", name, wins)
		}
	}

	race("create", func() error { _, err := repo.UpsertIf(ctx, row, 0); return err })
	current, err := raw.GetRaw(ctx, kind, code, "")
	if err != nil || current == nil {
		t.Fatalf("row missing: %v", err)
	}
	race("update", func() error { _, err := repo.UpsertIf(ctx, row, current.Revision); return err })
	current, err = raw.GetRaw(ctx, kind, code, "")
	if err != nil || current == nil {
		t.Fatalf("row missing before mixed race: %v", err)
	}
	rev := current.Revision
	// Updates and deletes racing on one revision: exactly one of them wins.
	var n atomic.Int32
	race("mixed", func() error {
		if n.Add(1)%2 == 0 {
			return repo.DeleteIf(ctx, kind, code, "", rev)
		}
		_, err := repo.UpsertIf(ctx, row, rev)
		return err
	})
}

func TestCheckoutMethodSettingsRepo_ConditionalCreateForMissingStore(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	raw, err := postgres.NewCheckoutMethodSettingsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := checkoutmethod.NewConditionalSchemaRepository(raw, func(checkoutmethod.Kind, string) checkoutmethod.Schema {
		return checkoutmethod.Schema{}
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpsertIf(context.Background(), checkoutmethod.Settings{
		Kind: checkoutmethod.KindShipping, Code: "phase20_nostore", StoreID: "phase20-store-that-does-not-exist",
		Enabled: checkoutSettingPtr(true),
	}, 0)
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("want not_found, got %v", err)
	}
}
