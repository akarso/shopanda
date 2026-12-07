package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

func checkoutSettingPtr[T any](value T) *T { return &value }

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
	repo, err := postgres.NewCheckoutMethodSettingsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	kind := checkoutmethod.KindShipping
	code := "phase20_checkout_test"
	storeID := "phase20-checkout-test"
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
	save := func(settings checkoutmethod.Settings) {
		t.Helper()
		if err := repo.Upsert(ctx, settings); err != nil {
			t.Fatal(err)
		}
	}
	if got := get(""); got != nil {
		t.Fatalf("expected a miss, got %+v", got)
	}
	global := checkoutmethod.Settings{
		Kind: kind, Code: code, Enabled: checkoutSettingPtr(false), Title: checkoutSettingPtr("  Kurier "),
		SortOrder: checkoutSettingPtr(0), AllowedCountries: checkoutSettingPtr([]string{" pl"}),

		Fields: map[string]any{"amount": int64(9007199254740993), "note": "x"},
	}
	save(global)
	got := get("")
	if got == nil || got.UpdatedAt.IsZero() {
		t.Fatalf("expected saved row with timestamp, got %+v", got)
	}
	want := global
	want.Title = checkoutSettingPtr("Kurier")
	want.AllowedCountries = checkoutSettingPtr([]string{"PL"})
	want.Fields = map[string]any{"amount": json.Number("9007199254740993"), "note": "x"}
	want.UpdatedAt = got.UpdatedAt
	if !reflect.DeepEqual(*got, want) {
		t.Fatalf("got %+v, want %+v", *got, want)
	}

	schema := checkoutmethod.Schema{Fields: []checkoutmethod.FieldSpec{
		{Key: "amount", Type: checkoutmethod.FieldTypeMoney, Scope: checkoutmethod.FieldScopeStore, Default: int64(500)},
	}}
	if gotAmount := checkoutmethod.Resolve(schema, got, nil).Fields["amount"]; gotAmount != int64(9007199254740993) {
		t.Fatalf("expected exact int64 money amount after PostgreSQL round trip, got %v (%T)", gotAmount, gotAmount)
	}
	if _, err := db.Exec("UPDATE checkout_method_settings SET min_order_total = 1 WHERE kind = $1 AND code = $2", kind, code); err == nil {
		t.Fatal("expected PostgreSQL to reject a global order total limit")
	}

	// Simulate a SQL import bypassing the future admin write validation.
	mustExec(t, db, "UPDATE checkout_method_settings SET fields = fields || $3::jsonb WHERE kind = $1 AND code = $2", kind, code, `{"secret_key":"imported","unknown_key":true}`)
	schema.Fields = append(schema.Fields, checkoutmethod.FieldSpec{
		Key: "secret_key", Type: checkoutmethod.FieldTypeString, Scope: checkoutmethod.FieldScopeGlobal, Secret: true, EnvVar: "SHIPPING_KEY",
	})
	imported := get("")
	if imported == nil {
		t.Fatal("expected imported settings")
	}
	if public := schema.PublicFields(imported.Fields, false); !reflect.DeepEqual(public, map[string]any{"amount": int64(9007199254740993)}) {
		t.Fatalf("unexpected public field projection: %v", public)
	}

	save(checkoutmethod.Settings{Kind: kind, Code: code, Title: checkoutSettingPtr("Flat")})
	got = get("")
	if got == nil || got.Title == nil || *got.Title != "Flat" || got.Enabled != nil || got.SortOrder != nil ||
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

	list, err := repo.List(ctx, kind)
	if err != nil {
		t.Fatal(err)
	}
	var scopes []string
	for _, row := range list {
		if row.Code == code {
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
}

func TestCheckoutMethodSettingsRepo_RejectsInvalid(t *testing.T) {
	// An unopened DB ensures invalid settings are rejected before reaching SQL.
	db, err := sql.Open("pgx", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo, err := postgres.NewCheckoutMethodSettingsRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	err = repo.Upsert(context.Background(), checkoutmethod.Settings{Kind: checkoutmethod.KindShipping, Code: "Bad-Code"})
	if err == nil || !strings.Contains(err.Error(), "invalid checkout method code") {
		t.Fatalf("expected code validation error, got %v", err)
	}
	if _, err := repo.Get(context.Background(), checkoutmethod.KindShipping, "Bad-Code", ""); err == nil || !strings.Contains(err.Error(), "invalid checkout method code") {
		t.Fatalf("expected code validation error on get, got %v", err)
	}
	if err := repo.Delete(context.Background(), "other", "valid_code", ""); err == nil || !strings.Contains(err.Error(), "invalid checkout method kind") {
		t.Fatalf("expected kind validation error on delete, got %v", err)
	}
	err = repo.Upsert(context.Background(), checkoutmethod.Settings{Kind: checkoutmethod.KindShipping, Code: "valid_code", Fields: map[string]any{"note": strings.Repeat("a", 64*1024)}})
	if err == nil || !strings.Contains(err.Error(), "exceed 64 KiB") {
		t.Fatalf("expected field size validation error, got %v", err)
	}

}
