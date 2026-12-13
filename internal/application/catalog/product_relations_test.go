package catalog_test

import (
	"context"
	"testing"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type memRelations struct {
	rows map[catalog.RelationKind]map[string][]string
}

func newMemRelations() *memRelations {
	return &memRelations{rows: map[catalog.RelationKind]map[string][]string{
		catalog.RelationUpsell: {}, catalog.RelationCrossSell: {},
	}}
}

func (m *memRelations) ListRelated(_ context.Context, productID string, kind catalog.RelationKind) ([]string, error) {
	return append([]string{}, m.rows[kind][productID]...), nil
}

func (m *memRelations) ListRelatedForProducts(_ context.Context, ids []string, kind catalog.RelationKind) (map[string][]string, error) {
	out := map[string][]string{}
	for _, id := range ids {
		if rows := m.rows[kind][id]; len(rows) > 0 {
			out[id] = rows
		}
	}
	return out, nil
}

func (m *memRelations) ReplaceRelated(_ context.Context, productID string, kind catalog.RelationKind, ids []string) error {
	m.rows[kind][productID] = append([]string{}, ids...)
	return nil
}

type memProducts map[string]*catalog.Product

func (m memProducts) ListByIDs(ctx context.Context, ids []string) (map[string]*catalog.Product, error) {
	out := map[string]*catalog.Product{}
	for _, id := range ids {
		p, ok := m[id]
		if !ok {
			continue
		}
		if p.Status != catalog.StatusActive && !catalog.IncludeNonActiveProducts(ctx) {
			continue
		}
		out[id] = p
	}
	return out, nil
}

func relProducts(ids ...string) memProducts {
	out := memProducts{}
	for _, id := range ids {
		out[id] = &catalog.Product{ID: id, Name: id, Slug: id, Status: catalog.StatusActive}
	}
	return out
}

func TestProductRelations_ReplaceValidates(t *testing.T) {
	ctx := context.Background()
	repo := newMemRelations()
	products := relProducts("main", "a", "b")
	svc := catalogapp.NewProductRelations(repo, products, nil)

	if err := svc.Replace(ctx, "main", catalog.RelationUpsell, []string{"b", " a ", "b"}); err != nil {
		t.Fatal(err)
	}
	if got := repo.rows[catalog.RelationUpsell]["main"]; len(got) != 2 || got[0] != "b" || got[1] != "a" {
		t.Fatalf("stored %v, want [b a]", got)
	}
	cases := []struct {
		name string
		kind catalog.RelationKind
		ids  []string
		code apperror.Code
	}{
		{"self", catalog.RelationUpsell, []string{"main"}, apperror.CodeValidation},
		{"unknown kind", "bogus", []string{"a"}, apperror.CodeValidation},
		{"missing product", catalog.RelationCrossSell, []string{"ghost"}, apperror.CodeNotFound},
	}
	for _, c := range cases {
		if err := svc.Replace(ctx, "main", c.kind, c.ids); !apperror.Is(err, c.code) {
			t.Fatalf("%s: err = %v, want %s", c.name, err, c.code)
		}
	}
	if err := svc.Replace(ctx, "ghost", catalog.RelationUpsell, nil); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("unknown owner: err = %v", err)
	}
}

func TestProductRelations_UpsellsInOrderVisibleOnly(t *testing.T) {
	ctx := context.Background()
	repo := newMemRelations()
	products := relProducts("main", "a", "b", "hidden", "draft")
	products["draft"].Status = catalog.StatusDraft
	repo.rows[catalog.RelationUpsell]["main"] = []string{"b", "hidden", "draft", "a"}
	svc := catalogapp.NewProductRelations(repo, products, nil).
		WithVisibility(denyFacts{hidden: map[string]bool{"hidden": true}}, catalog.VisibilityOptions{})

	got, err := svc.Upsells(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	if g := ids(got); len(g) != 2 || g[0] != "b" || g[1] != "a" {
		t.Fatalf("upsells = %v, want [b a]", g)
	}

	off := catalogapp.NewProductRelations(repo, products, mapConfig{catalogapp.ConfigKeyUpsellEnabled: false})
	if got, err := off.Upsells(ctx, "main"); err != nil || len(got) != 0 {
		t.Fatalf("switched off: %v, %v", ids(got), err)
	}
}

func TestProductRelations_CrossSellsForCart(t *testing.T) {
	ctx := context.Background()
	repo := newMemRelations()
	products := relProducts("shoe", "sock", "lace", "polish", "hat")
	repo.rows[catalog.RelationCrossSell]["shoe"] = []string{"sock", "hat", "lace"}
	repo.rows[catalog.RelationCrossSell]["hat"] = []string{"polish", "sock"}
	svc := catalogapp.NewProductRelations(repo, products, nil)

	// Cart order: shoe then hat. hat is in the cart, so it is not offered;
	// sock repeats and keeps its first place.
	got, err := svc.CrossSells(ctx, []string{"shoe", "hat"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sock", "lace", "polish"}
	if g := ids(got); len(g) != 3 || g[0] != want[0] || g[1] != want[1] || g[2] != want[2] {
		t.Fatalf("cross-sells = %v, want %v", g, want)
	}

	off := catalogapp.NewProductRelations(repo, products, mapConfig{catalogapp.ConfigKeyCrossSellEnabled: false})
	if got, err := off.CrossSells(ctx, []string{"shoe"}); err != nil || len(got) != 0 {
		t.Fatalf("switched off: %v, %v", ids(got), err)
	}
}

func TestProductRelations_AdminListKeepsDrafts(t *testing.T) {
	repo := newMemRelations()
	products := relProducts("main", "a", "draft")
	products["draft"].Status = catalog.StatusDraft
	repo.rows[catalog.RelationUpsell]["main"] = []string{"draft", "a"}
	svc := catalogapp.NewProductRelations(repo, products, nil)
	got, err := svc.List(context.Background(), "main", catalog.RelationUpsell)
	if err != nil {
		t.Fatal(err)
	}
	if g := ids(got); len(g) != 2 || g[0] != "draft" {
		t.Fatalf("admin list = %v, want [draft a]", g)
	}
}
