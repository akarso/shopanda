package postgres_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1977: "show category tree" survives a save and a reload; PR-2154: on
// the Categories link too. Nothing is nested under a tree item (the rule).
func TestMenuRepo_SaveKeepsShowCategoryTree(t *testing.T) {
	db := testDB(t)
	ensureProductsTable(t, db)
	ctx := context.Background()
	repo, err := postgres.NewMenuRepo(db)
	if err != nil {
		t.Fatalf("NewMenuRepo: %v", err)
	}
	before, err := repo.FindByCode(ctx, "header")
	if err != nil || before == nil {
		t.Fatalf("FindByCode header: %v %v", before, err)
	}
	t.Cleanup(func() { _ = repo.Save(context.Background(), before) })

	menuID := before.Menu.ID()
	shop, _ := cms.NewMenuItem(id.New(), menuID, "", "Shop", cms.LinkTypeCategory, id.New(), 0)
	shop.SetShowCategoryTree(true)
	plain, _ := cms.NewMenuItem(id.New(), menuID, "", "Plain", cms.LinkTypeCategory, id.New(), 1)
	all, _ := cms.NewMenuItem(id.New(), menuID, "", "Categories", cms.LinkTypeURL, "/categories", 2)
	all.SetShowCategoryTree(true)
	if err := repo.Save(ctx, &cms.MenuWithItems{Menu: before.Menu, Items: []*cms.MenuItem{shop, plain, all}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := repo.FindByID(ctx, menuID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v %v", got, err)
	}
	show := map[string]bool{}
	for _, item := range got.Items {
		show[item.ID()] = item.ShowCategoryTree()
	}
	if !show[shop.ID()] || show[plain.ID()] || !show[all.ID()] {
		t.Fatalf("show_category_tree after reload = %v, want %s=true %s=false %s=true", show, shop.ID(), plain.ID(), all.ID())
	}
	nested, _ := cms.NewMenuItem(id.New(), menuID, shop.ID(), "Boots", cms.LinkTypeCategory, id.New(), 3)
	if err := repo.Save(ctx, &cms.MenuWithItems{Menu: before.Menu, Items: []*cms.MenuItem{shop, nested}}); err == nil {
		t.Fatal("Save must refuse an item nested under a tree item")
	}
}
