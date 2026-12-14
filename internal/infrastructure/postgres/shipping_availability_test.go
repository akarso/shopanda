package postgres_test

import (
	"context"
	"testing"

	app "github.com/akarso/shopanda/internal/application/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

func TestShippingAvailability_PostgresStoreOverride(t *testing.T) {
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	const storeID = "phase20-shipping-availability"
	mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,'Shipping test','PLN','PL')", storeID)
	t.Cleanup(func() { mustExec(t, db, "DELETE FROM stores WHERE id=$1", storeID) })
	registry := shipping.NewProviderRegistry()
	if err := registry.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	repo, err := newSchemaCheckoutRepo(t, db, func(_ checkoutmethod.Kind, code string) checkoutmethod.Schema {
		schema, _ := registry.Schema(shipping.ShippingMethod(code))
		return schema
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := store.WithStore(context.Background(), &store.Store{ID: storeID, Currency: "PLN"})
	_, err = repo.Upsert(ctx, checkoutmethod.Settings{Kind: checkoutmethod.KindShipping, Code: "flat_rate", StoreID: storeID, Title: checkoutSettingPtr("Kurier"),
		AllowedCountries: checkoutSettingPtr([]string{"PL"}), MinOrderTotal: checkoutSettingPtr(int64(10000)), Fields: map[string]any{"amount": int64(1500)}})
	if err != nil {
		t.Fatal(err)
	}

	const otherStore = "phase20-shipping-other-store"
	mustExec(t, db, "INSERT INTO stores (id, code, name, currency, country) VALUES ($1,$1,'Other store','EUR','DE')", otherStore)
	t.Cleanup(func() { mustExec(t, db, "DELETE FROM stores WHERE id=$1", otherStore) })
	if _, err := repo.Upsert(ctx, checkoutmethod.Settings{Kind: checkoutmethod.KindShipping, Code: "flat_rate", StoreID: otherStore, Fields: map[string]any{"amount": int64(900)}}); err != nil {
		t.Fatal(err)
	}
	scopes, err := repo.ListForStore(ctx, checkoutmethod.KindShipping, storeID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range scopes {
		if row.StoreID != "" && row.StoreID != storeID {
			t.Fatalf("unexpected store scope: %q", row.StoreID)
		}
	}
	globals, err := repo.ListForStore(ctx, checkoutmethod.KindShipping, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range globals {
		if row.StoreID != "" {
			t.Fatalf("global query returned store %q", row.StoreID)
		}
	}
	availability := app.NewAvailability(registry, repo, nil)
	total := shared.MustNewMoney(10000, "PLN")
	options, err := availability.Shipping(ctx, app.QueryFromContext(ctx, "PL", "PLN", &total))
	if err != nil || len(options) != 1 {
		t.Fatalf("options=%+v, error=%v", options, err)
	}
	quote, err := options[0].Quote(ctx, shipping.QuoteRequest{CartID: "cart", Currency: "PLN", ItemCount: 1})
	if err != nil || quote.Cost.Amount() != 1500 || quote.Label != "Kurier" {
		t.Fatalf("quote=%+v, error=%v", quote, err)
	}
	options, err = availability.Shipping(ctx, app.QueryFromContext(ctx, "DE", "PLN", &total))
	if err != nil || len(options) != 0 {
		t.Fatalf("unexpected DE options=%+v, error=%v", options, err)
	}
}
