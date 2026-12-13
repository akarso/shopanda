package catalog_test

import (
	"context"
	"errors"
	"testing"

	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

type similarSource struct {
	categoriesOf map[string][]string
	byCategory   map[string][]catalog.Product
	err          error
}

func (s similarSource) ListCategoryIDsByProduct(_ context.Context, productID string) ([]string, error) {
	return s.categoriesOf[productID], s.err
}

func (s similarSource) FindByCategoryID(_ context.Context, categoryID string, offset, limit int) ([]catalog.Product, error) {
	if s.err != nil {
		return nil, s.err
	}
	rows := s.byCategory[categoryID]
	if offset >= len(rows) {
		return nil, nil
	}
	rows = rows[offset:]
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, nil
}

type mapConfig map[string]interface{}

func (m mapConfig) Get(_ context.Context, key string) (interface{}, error) { return m[key], nil }

type denyFacts struct{ hidden map[string]bool }

func (f denyFacts) LoadMany(_ context.Context, ids []string) (map[string]catalog.VisibilitySnapshot, error) {
	out := map[string]catalog.VisibilitySnapshot{}
	for _, id := range ids {
		if f.hidden[id] {
			continue
		}
		out[id] = catalog.VisibilitySnapshot{Status: catalog.StatusActive, Modes: catalog.VisibilityAxes{
			Catalog: catalog.VisibilityModeVisible, Search: catalog.VisibilityModeVisible,
			Individually: catalog.VisibilityModeVisible, Purchasable: catalog.VisibilityModeVisible,
		}}
	}
	return out, nil
}

func prod(id string, attrs map[string]interface{}) catalog.Product {
	return catalog.Product{ID: id, Name: id, Slug: id, Status: catalog.StatusActive, Attributes: attrs}
}

func ids(products []catalog.Product) []string {
	out := make([]string, len(products))
	for i := range products {
		out[i] = products[i].ID
	}
	return out
}

func strPtr(s string) *string { return &s }

func TestSimilarProducts_DeepestCategoryFirstRankedByEqualAttributes(t *testing.T) {
	self := prod("self", map[string]interface{}{"brand": "acme", "color": "red", "size": 42.0})
	src := similarSource{
		categoriesOf: map[string][]string{"self": {"root", "shoes"}},
		byCategory: map[string][]catalog.Product{
			// root is shallower: its own products come after every shoes match.
			"root": {prod("r-match-all", map[string]interface{}{"brand": "acme", "color": "red", "size": 42.0}), prod("s-two", nil)},
			"shoes": {
				self,
				prod("s-none", map[string]interface{}{"brand": "other"}),
				prod("s-one", map[string]interface{}{"brand": "acme"}),
				prod("s-two", map[string]interface{}{"brand": "acme", "size": 42.0}),
			},
		},
	}
	tree := []catalog.Category{{ID: "root"}, {ID: "shoes", ParentID: strPtr("root")}}
	svc := catalogapp.NewSimilarProducts(src, nil)
	got, err := svc.Find(context.Background(), &self, tree)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"s-two", "s-one", "s-none", "r-match-all"}
	if g := ids(got); len(g) != len(want) || g[0] != want[0] || g[1] != want[1] || g[2] != want[2] || g[3] != want[3] {
		t.Fatalf("order = %v, want %v", g, want)
	}
}

func TestSimilarProducts_SkipsHiddenAndCapsAtEight(t *testing.T) {
	self := prod("self", nil)
	var rows []catalog.Product
	for _, id := range []string{"a", "b", "hidden", "c", "d", "e", "f", "g", "h", "i"} {
		rows = append(rows, prod(id, nil))
	}
	src := similarSource{categoriesOf: map[string][]string{"self": {"cat"}}, byCategory: map[string][]catalog.Product{"cat": rows}}
	svc := catalogapp.NewSimilarProducts(src, nil).WithVisibility(denyFacts{hidden: map[string]bool{"hidden": true}}, catalog.VisibilityOptions{})
	got, err := svc.Find(context.Background(), &self, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != catalogapp.SimilarProductsLimit {
		t.Fatalf("len = %d, want %d", len(got), catalogapp.SimilarProductsLimit)
	}
	for _, p := range got {
		if p.ID == "hidden" || p.ID == "self" {
			t.Fatalf("unexpected %q in %v", p.ID, ids(got))
		}
	}
}

func TestSimilarProducts_NoCategoryNoProducts(t *testing.T) {
	self := prod("self", nil)
	got, err := catalogapp.NewSimilarProducts(similarSource{}, nil).Find(context.Background(), &self, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", ids(got), err)
	}
}

func TestSimilarProducts_SourceError(t *testing.T) {
	self := prod("self", nil)
	_, err := catalogapp.NewSimilarProducts(similarSource{err: errors.New("db down")}, nil).Find(context.Background(), &self, nil)
	if err == nil {
		t.Fatal("want error")
	}
}

func TestSimilarProducts_EnabledSwitch(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		cfg  mapConfig
		want bool
	}{
		{"unset defaults on", mapConfig{}, true},
		{"on", mapConfig{catalogapp.ConfigKeySimilarProductsEnabled: true}, true},
		{"off", mapConfig{catalogapp.ConfigKeySimilarProductsEnabled: false}, false},
		{"off as string", mapConfig{catalogapp.ConfigKeySimilarProductsEnabled: "false"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := catalogapp.NewSimilarProducts(similarSource{}, c.cfg).Enabled(ctx)
			if err != nil || got != c.want {
				t.Fatalf("Enabled = %v, %v; want %v", got, err, c.want)
			}
		})
	}
	if on, err := catalogapp.NewSimilarProducts(similarSource{}, nil).Enabled(ctx); err != nil || !on {
		t.Fatalf("nil config: %v, %v", on, err)
	}
}
