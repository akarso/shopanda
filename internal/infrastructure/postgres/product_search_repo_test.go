package postgres_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-2112: admin product search by name, slug or variant SKU.
func TestProductRepo_ListSearch(t *testing.T) {
	db := testDB(t)
	ensureVariantsTable(t, db)
	products, err := postgres.NewProductRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	variants, err := postgres.NewVariantRepo(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := productRepoAdminCtx()
	tag := id.New()[:8]
	create := func(name, slug, sku string) string {
		t.Helper()
		p := mustNewProduct(t, name, slug)
		if err := products.Create(ctx, &p); err != nil {
			t.Fatalf("Create %s: %v", name, err)
		}
		if sku != "" {
			v := mustNewVariant(t, p.ID, sku)
			if err := variants.Create(ctx, &v); err != nil {
				t.Fatalf("variant %s: %v", sku, err)
			}
		}
		return p.ID
	}

	byName := create("Hiking Boot "+tag, "hb-"+tag, "")
	bySlug := create("Other "+tag, "trail-boot-"+tag, "")
	bySKU := create("Sock "+tag, "sock-"+tag, "SKU-BOOT-"+tag)
	percent := create("Sale 50% "+tag, "sale-"+tag, "")
	unrelated := create("Hat "+tag, "hat-"+tag, "")

	search := func(q string) map[string]bool {
		t.Helper()
		page, err := products.List(ctx, catalog.ListFilter{Offset: 0, Limit: 100, Search: q})
		if err != nil {
			t.Fatalf("List %q: %v", q, err)
		}
		got := map[string]bool{}
		for _, p := range page {
			got[p.ID] = true
		}
		return got
	}

	got := search("BOOT")
	for name, pid := range map[string]string{"name": byName, "slug": bySlug, "variant SKU": bySKU} {
		if !got[pid] {
			t.Errorf("search BOOT: product matched by %s not listed", name)
		}
	}
	if got[unrelated] || got[percent] {
		t.Errorf("search BOOT listed an unrelated product")
	}

	got = search("50% " + tag)
	if !got[percent] || len(got) != 1 {
		t.Errorf("search with %% = %v, want only the 50%% product", got)
	}
	if got := search("5_%"); len(got) != 0 {
		t.Errorf("LIKE wildcards must match literally; got %d products", len(got))
	}
	if got := search("hat " + tag); !got[unrelated] {
		t.Errorf("search is case-insensitive; hat not listed")
	}
}
