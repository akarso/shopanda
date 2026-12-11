package storefront

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/theme"
)

type headerMenuRepo struct{ data *cms.MenuWithItems }

func (headerMenuRepo) List(context.Context) ([]*cms.Menu, error) { return nil, nil }
func (headerMenuRepo) FindByID(context.Context, string) (*cms.MenuWithItems, error) {
	return nil, nil
}
func (m headerMenuRepo) FindByCode(_ context.Context, code string) (*cms.MenuWithItems, error) {
	if code != "header" {
		return nil, nil
	}
	return m.data, nil
}
func (headerMenuRepo) Save(context.Context, *cms.MenuWithItems) error { return nil }

type headerTreeCategories struct{ all []catalog.Category }

func (s headerTreeCategories) FindByID(_ context.Context, id string) (*catalog.Category, error) {
	for i := range s.all {
		if s.all[i].ID == id {
			c := s.all[i]
			return &c, nil
		}
	}
	return nil, nil
}
func (headerTreeCategories) FindBySlug(context.Context, string) (*catalog.Category, error) {
	return nil, nil
}
func (headerTreeCategories) FindByParentID(context.Context, *string) ([]catalog.Category, error) {
	return nil, nil
}
func (s headerTreeCategories) FindAll(context.Context) ([]catalog.Category, error) {
	return s.all, nil
}
func (headerTreeCategories) Create(context.Context, *catalog.Category) error { return nil }
func (headerTreeCategories) Update(context.Context, *catalog.Category) error { return nil }
func (headerTreeCategories) Delete(context.Context, string) error            { return nil }

// PR-1977: a header category item with "show category tree" renders its
// child categories as a submenu, and the page is tagged so a category
// edit purges it from the full-page cache.
func TestBuildPrimaryNav_ShowCategoryTree(t *testing.T) {
	shop, _ := catalog.NewCategory("c0", "Shop", "shop")
	shoes, _ := catalog.NewCategory("c1", "Shoes", "shoes")
	parent := "c0"
	shoes.ParentID = &parent
	categories := headerTreeCategories{all: []catalog.Category{shop, shoes}}

	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, shop.CreatedAt, shop.CreatedAt)
	withTree, _ := cms.NewMenuItem("m1", menu.ID(), "", "Shop", cms.LinkTypeCategory, "c0", 0)
	withTree.SetShowCategoryTree(true)

	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithMenus(headerMenuRepo{data: &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{withTree}}}, cmsApp.NewMenuResolver(categories, nil))

	ctx := cacheapp.ContextWithPageTagBag(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	nav := h.buildPrimaryNav(req, theme.StorefrontConfig{}, "/account")
	if len(nav) != 1 || len(nav[0].Children) != 1 || nav[0].Children[0].URL != "/categories/shoes" {
		t.Fatalf("nav = %+v", nav)
	}
	tagged := false
	for _, tag := range cacheapp.PageTags(req.Context()) {
		if tag == cacheapp.NavigationTag() {
			tagged = true
		}
	}
	if !tagged {
		t.Fatalf("tags = %v, want %q", cacheapp.PageTags(req.Context()), cacheapp.NavigationTag())
	}

	plain, _ := cms.NewMenuItem("m1", menu.ID(), "", "Shop", cms.LinkTypeCategory, "c0", 0)
	h = NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithMenus(headerMenuRepo{data: &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{plain}}}, cmsApp.NewMenuResolver(categories, nil))
	ctx = cacheapp.ContextWithPageTagBag(context.Background())
	req = httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	nav = h.buildPrimaryNav(req, theme.StorefrontConfig{}, "/account")
	if len(nav) != 1 || len(nav[0].Children) != 0 {
		t.Fatalf("plain nav = %+v", nav)
	}
	for _, tag := range cacheapp.PageTags(req.Context()) {
		if tag == cacheapp.NavigationTag() {
			t.Fatal("plain menu must not carry the navigation tag")
		}
	}
}
