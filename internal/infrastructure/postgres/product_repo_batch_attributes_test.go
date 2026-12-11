package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

var _ catalog.ProductAttributeBatchWriter = (*postgres.ProductRepo)(nil)

func TestProductRepo_SetAttributes_MergesOnlyGivenKeys(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()

	a := mustNewProduct(t, "A", "batch-a")
	a.Attributes = map[string]interface{}{"color": "red", "material": "wool"}
	b := mustNewProduct(t, "B", "batch-b")
	for _, p := range []*catalog.Product{&a, &b} {
		if err := repo.Create(ctx, p); err != nil {
			t.Fatalf("Create: %v", err)
		}
	}

	if err := repo.SetAttributes(ctx, []string{a.ID, b.ID}, map[string]interface{}{"color": "blue", "size": "M"}); err != nil {
		t.Fatalf("SetAttributes: %v", err)
	}

	gotA, err := repo.FindByID(ctx, a.ID)
	if err != nil || gotA == nil {
		t.Fatalf("FindByID a: %v", err)
	}
	if gotA.Attributes["color"] != "blue" || gotA.Attributes["size"] != "M" || gotA.Attributes["material"] != "wool" {
		t.Errorf("a attributes = %v, want color=blue size=M material=wool", gotA.Attributes)
	}
	gotB, err := repo.FindByID(ctx, b.ID)
	if err != nil || gotB == nil {
		t.Fatalf("FindByID b: %v", err)
	}
	if gotB.Attributes["color"] != "blue" || gotB.Attributes["size"] != "M" || len(gotB.Attributes) != 2 {
		t.Errorf("b attributes = %v, want color=blue size=M", gotB.Attributes)
	}
	if !gotA.UpdatedAt.After(a.UpdatedAt) {
		t.Errorf("updated_at not bumped: before %v after %v", a.UpdatedAt, gotA.UpdatedAt)
	}
}

func TestProductRepo_SetAttributes_AllOrNothing(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	repo, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatalf("NewProductRepo: %v", err)
	}
	ctx := productRepoAdminCtx()

	a := mustNewProduct(t, "A", "batch-none-a")
	a.Attributes = map[string]interface{}{"color": "red"}
	if err := repo.Create(ctx, &a); err != nil {
		t.Fatalf("Create: %v", err)
	}

	err = repo.SetAttributes(ctx, []string{a.ID, id.New()}, map[string]interface{}{"color": "blue"})
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("SetAttributes err = %v, want NotFound", err)
	}
	got, err := repo.FindByID(ctx, a.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Attributes["color"] != "red" {
		t.Errorf("color = %v, want red (nothing written)", got.Attributes["color"])
	}
}
