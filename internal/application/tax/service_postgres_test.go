package taxapp_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	taxapp "github.com/akarso/shopanda/internal/application/tax"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/migrate"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type noStoreLookup struct{}

func (noStoreLookup) FindByID(context.Context, string) (*store.Store, error) {
	return nil, nil
}

func TestServiceSave_PostgresMirror(t *testing.T) {
	dsn := os.Getenv("SHOPANDA_TEST_DSN")
	if dsn == "" {
		t.Skip("SHOPANDA_TEST_DSN not set")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	const cleanup = `DELETE FROM tax_rates WHERE country IN ('QZ','QY','QX','QW','QV')`
	if _, err := db.Exec(cleanup); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(cleanup) })

	repo, err := postgres.NewTaxRateRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	svc := taxapp.NewService(repo, noStoreLookup{})
	ctx := context.Background()

	if _, err := svc.Save(ctx, "qz", tax.TaxClassStandard, "", 1900); err != nil {
		t.Fatal(err)
	}
	assertStored(t, repo, "QZ", tax.TaxClassStandard, "", 1900)
	assertStored(t, repo, "QZ", tax.TaxClassDigital, "", 1900)

	if _, err := svc.Save(ctx, "qy", tax.TaxClassDigital, "", 500); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, "qy", tax.TaxClassStandard, "", 2100); err != nil {
		t.Fatal(err)
	}
	assertStored(t, repo, "QY", tax.TaxClassStandard, "", 2100)
	assertStored(t, repo, "QY", tax.TaxClassDigital, "", 500)

	if _, err := svc.Save(ctx, "qx", tax.TaxClassDigital, "", 2000); err != nil {
		t.Fatal(err)
	}
	assertStored(t, repo, "QX", tax.TaxClassDigital, "", 2000)
	assertAbsent(t, repo, "QX", tax.TaxClassStandard, "")

	if _, err := db.Exec(`INSERT INTO tax_rates (id, country, class, store_id, rate) VALUES (gen_random_uuid(), 'QW', 'digital', '', 0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, "qw", tax.TaxClassStandard, "", 1800); err != nil {
		t.Fatal(err)
	}
	assertStored(t, repo, "QW", tax.TaxClassStandard, "", 1800)
	assertStored(t, repo, "QW", tax.TaxClassDigital, "", 0)

	_, notices, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !hasNotice(notices, "QW", "", taxapp.NoticeDigitalZero) {
		t.Fatalf("notices = %#v", notices)
	}

	if _, err := svc.Save(ctx, "qv", tax.TaxClassReduced, "", 700); err != nil {
		t.Fatal(err)
	}
	assertStored(t, repo, "QV", tax.TaxClassReduced, "", 700)
	assertAbsent(t, repo, "QV", tax.TaxClassDigital, "")

	standard, err := repo.FindByCountryClassAndStore(ctx, "QZ", tax.TaxClassStandard, "")
	if err != nil || standard == nil {
		t.Fatalf("QZ standard: %v %+v", err, standard)
	}
	if err := svc.Delete(ctx, standard.ID); err != nil {
		t.Fatal(err)
	}
	assertAbsent(t, repo, "QZ", tax.TaxClassStandard, "")
	assertStored(t, repo, "QZ", tax.TaxClassDigital, "", 1900)
}

func assertStored(t *testing.T, repo *postgres.TaxRateRepo, country, class, storeID string, want int) {
	t.Helper()
	got, err := repo.FindByCountryClassAndStore(context.Background(), country, class, storeID)
	if err != nil {
		t.Fatalf("%s %s: %v", country, class, err)
	}
	if got == nil || got.Rate != want {
		t.Fatalf("%s %s = %+v, want %d", country, class, got, want)
	}
}

func assertAbsent(t *testing.T, repo *postgres.TaxRateRepo, country, class, storeID string) {
	t.Helper()
	got, err := repo.FindByCountryClassAndStore(context.Background(), country, class, storeID)
	if err != nil {
		t.Fatalf("%s %s: %v", country, class, err)
	}
	if got != nil {
		t.Fatalf("%s %s = %+v, want none", country, class, got)
	}
}

func hasNotice(notices []taxapp.Notice, country, storeID, code string) bool {
	for _, n := range notices {
		if n.Country == country && n.StoreID == storeID && n.Code == code {
			return true
		}
	}
	return false
}
