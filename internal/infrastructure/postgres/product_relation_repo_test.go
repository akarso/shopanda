package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

func TestProductRelationRepo_ReplaceListAndCascade(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	productRepo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := postgres.NewProductRelationRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := productRepoAdminCtx()
	mk := func(name string) catalog.Product {
		p := mustNewProduct(t, name, name+"-"+id.New())
		if err := productRepo.Create(ctx, &p); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		return p
	}
	main, a, b, c := mk("main"), mk("a"), mk("b"), mk("c")

	if err := repo.ReplaceRelated(ctx, main.ID, catalog.RelationUpsell, []string{b.ID, a.ID}); err != nil {
		t.Fatalf("replace upsell: %v", err)
	}
	if err := repo.ReplaceRelated(ctx, main.ID, catalog.RelationCrossSell, []string{c.ID}); err != nil {
		t.Fatalf("replace cross-sell: %v", err)
	}
	got, err := repo.ListRelated(ctx, main.ID, catalog.RelationUpsell)
	if err != nil || len(got) != 2 || got[0] != b.ID || got[1] != a.ID {
		t.Fatalf("upsell = %v, %v; want [b a]", got, err)
	}

	// Replace reorders and drops; the other kind stays.
	if err := repo.ReplaceRelated(ctx, main.ID, catalog.RelationUpsell, []string{a.ID}); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.ListRelated(ctx, main.ID, catalog.RelationUpsell)
	if len(got) != 1 || got[0] != a.ID {
		t.Fatalf("after replace upsell = %v", got)
	}
	many, err := repo.ListRelatedForProducts(ctx, []string{main.ID, a.ID}, catalog.RelationCrossSell)
	if err != nil || len(many) != 1 || len(many[main.ID]) != 1 || many[main.ID][0] != c.ID {
		t.Fatalf("cross-sell batch = %v, %v", many, err)
	}

	// Unknown product id is a not-found, nothing written.
	err = repo.ReplaceRelated(ctx, main.ID, catalog.RelationUpsell, []string{id.New()})
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("unknown related: err = %v, want not found", err)
	}
	got, _ = repo.ListRelated(ctx, main.ID, catalog.RelationUpsell)
	if len(got) != 1 || got[0] != a.ID {
		t.Fatalf("failed replace must keep old list, got %v", got)
	}

	if _, err := db.ExecContext(ctx, `DELETE FROM products WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = repo.ListRelated(ctx, main.ID, catalog.RelationUpsell)
	if len(got) != 0 {
		t.Fatalf("deleted product must unlink, got %v", got)
	}
}
