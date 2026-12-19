package cms_test

import (
	"context"
	"testing"
	"time"

	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/cms"
)

type stubCategoryRepo struct {
	byID map[string]*catalog.Category
}

func (s stubCategoryRepo) FindByID(_ context.Context, id string) (*catalog.Category, error) {
	return s.byID[id], nil
}

func (s stubCategoryRepo) FindBySlug(context.Context, string) (*catalog.Category, error) {
	return nil, nil
}
func (s stubCategoryRepo) FindByParentID(context.Context, *string) ([]catalog.Category, error) {
	return nil, nil
}
func (s stubCategoryRepo) FindAll(context.Context) ([]catalog.Category, error) { return nil, nil }
func (s stubCategoryRepo) Create(context.Context, *catalog.Category) error     { return nil }
func (s stubCategoryRepo) Update(context.Context, *catalog.Category) error     { return nil }
func (s stubCategoryRepo) Delete(context.Context, string) error                { return nil }

type stubPageRepo struct {
	byID map[string]*cms.Page
}

func (s stubPageRepo) FindByID(_ context.Context, id string) (*cms.Page, error) {
	return s.byID[id], nil
}
func (s stubPageRepo) FindBySlug(context.Context, string) (*cms.Page, error) { return nil, nil }
func (s stubPageRepo) FindActiveBySlug(context.Context, string) (*cms.Page, error) {
	return nil, nil
}
func (s stubPageRepo) List(context.Context, int, int) ([]*cms.Page, error) { return nil, nil }
func (s stubPageRepo) Create(context.Context, *cms.Page) error             { return nil }
func (s stubPageRepo) Update(context.Context, *cms.Page) error             { return nil }
func (s stubPageRepo) Delete(context.Context, string) error                { return nil }

func TestMenuResolverResolveTree(t *testing.T) {
	cat, _ := catalog.NewCategory("cat-1", "Headphones", "headphones")
	page, _ := cms.NewPage("page-1", "about", "About", "content")
	now := time.Now().UTC()

	resolver := cmsApp.NewMenuResolver(
		stubCategoryRepo{byID: map[string]*catalog.Category{"cat-1": &cat}},
		stubPageRepo{byID: map[string]*cms.Page{page.ID(): page}},
	)

	root, _ := cms.NewMenuItem("root", "menu-1", "", "Shop", cms.LinkTypeURL, "/shop", 0)
	childCat, _ := cms.NewMenuItem("child-cat", "menu-1", "root", "Headphones", cms.LinkTypeCategory, "cat-1", 1)
	childPage, _ := cms.NewMenuItem("child-page", "menu-1", "root", "About", cms.LinkTypePage, page.ID(), 2)
	inactive, _ := cms.NewMenuItem("inactive", "menu-1", "", "Hidden", cms.LinkTypeURL, "/hidden", 3)
	inactive = cms.NewMenuItemFromDB(
		inactive.ID(), inactive.MenuID(), inactive.ParentID(), inactive.Label(),
		inactive.LinkType(), inactive.LinkTarget(), inactive.Position(),
		false, now, now,
	)

	tree, err := resolver.ResolveTree(context.Background(), []*cms.MenuItem{root, childCat, childPage, inactive})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(tree) != 1 {
		t.Fatalf("expected one root, got %d", len(tree))
	}
	if tree[0].URL != "/shop" || len(tree[0].Children) != 2 {
		t.Fatalf("unexpected root: %+v", tree[0])
	}
	if tree[0].Children[0].URL != "/categories/headphones" {
		t.Fatalf("category url: %s", tree[0].Children[0].URL)
	}
	if tree[0].Children[1].URL != "/pages/about" {
		t.Fatalf("page url: %s", tree[0].Children[1].URL)
	}
}

func TestMenuResolverLoadsTargetsOnce(t *testing.T) {
	cat, _ := catalog.NewCategory("cat-1", "Headphones", "headphones")
	calls := 0
	categories := countingCategoryRepo{
		category: &cat,
		onFind:   func() { calls++ },
	}
	resolver := cmsApp.NewMenuResolver(categories, stubPageRepo{byID: map[string]*cms.Page{}})

	itemA, _ := cms.NewMenuItem("a", "menu-1", "", "A", cms.LinkTypeCategory, "cat-1", 0)
	itemB, _ := cms.NewMenuItem("b", "menu-1", "", "B", cms.LinkTypeCategory, "cat-1", 1)
	_, err := resolver.ResolveTree(context.Background(), []*cms.MenuItem{itemA, itemB})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if calls != 1 {
		t.Fatalf("FindByID calls = %d, want 1", calls)
	}
}

type countingCategoryRepo struct {
	category *catalog.Category
	onFind   func()
}

func (c countingCategoryRepo) FindByID(_ context.Context, id string) (*catalog.Category, error) {
	if c.onFind != nil {
		c.onFind()
	}
	if id == c.category.ID {
		return c.category, nil
	}
	return nil, nil
}
func (countingCategoryRepo) FindBySlug(context.Context, string) (*catalog.Category, error) {
	return nil, nil
}
func (countingCategoryRepo) FindByParentID(context.Context, *string) ([]catalog.Category, error) {
	return nil, nil
}
func (countingCategoryRepo) FindAll(context.Context) ([]catalog.Category, error) { return nil, nil }
func (countingCategoryRepo) Create(context.Context, *catalog.Category) error     { return nil }
func (countingCategoryRepo) Update(context.Context, *catalog.Category) error     { return nil }
func (countingCategoryRepo) Delete(context.Context, string) error                { return nil }

type treeCategoryRepo struct {
	stubCategoryRepo
	all      []catalog.Category
	findAllN int
}

func (s *treeCategoryRepo) FindAll(context.Context) ([]catalog.Category, error) {
	s.findAllN++
	return s.all, nil
}

func childCategory(id, parent, name, slug string, position int) catalog.Category {
	c, _ := catalog.NewCategory(id, name, slug)
	if parent != "" {
		p := parent
		c.ParentID = &p
	}
	c.Position = position
	return c
}

// PR-1977: a category item with "show category tree" lists its child
// categories as a submenu, at most three levels below the item.
func TestMenuResolverShowCategoryTree(t *testing.T) {
	root := childCategory("c0", "", "Shop", "shop", 0)
	all := []catalog.Category{
		root,
		childCategory("c1b", "c0", "Bags", "bags", 2),
		childCategory("c1a", "c0", "Shoes", "shoes", 1),
		childCategory("c2", "c1a", "Boots", "boots", 0),
		childCategory("c3", "c2", "Winter", "winter", 0),
		childCategory("c4", "c3", "Too deep", "too-deep", 0),
		childCategory("cx", "c1b", "No slug", " ", 0),
		childCategory("other", "", "Other", "other", 1),
	}
	repo := &treeCategoryRepo{
		stubCategoryRepo: stubCategoryRepo{byID: map[string]*catalog.Category{"c0": &all[0]}},
		all:              all,
	}
	resolver := cmsApp.NewMenuResolver(repo, stubPageRepo{})

	item, _ := cms.NewMenuItem("m1", "menu-1", "", "Shop", cms.LinkTypeCategory, "c0", 0)
	item.SetShowCategoryTree(true)
	manual, _ := cms.NewMenuItem("m2", "menu-1", "m1", "Sale", cms.LinkTypeURL, "/sale", 0)
	plain, _ := cms.NewMenuItem("m3", "menu-1", "", "Shop again", cms.LinkTypeCategory, "c0", 1)

	tree, err := resolver.ResolveTree(context.Background(), []*cms.MenuItem{item, manual, plain})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("roots = %d, want 2", len(tree))
	}
	shop := tree[0]
	if len(shop.Children) != 3 {
		t.Fatalf("shop children = %+v, want Sale, Shoes, Bags", shop.Children)
	}
	if shop.Children[0].Label != "Sale" || shop.Children[1].Label != "Shoes" || shop.Children[2].Label != "Bags" {
		t.Fatalf("shop children order = %+v", shop.Children)
	}
	shoes := shop.Children[1]
	if shoes.URL != "/categories/shoes" || len(shoes.Children) != 1 || shoes.Children[0].Label != "Boots" {
		t.Fatalf("shoes = %+v", shoes)
	}
	boots := shoes.Children[0]
	if len(boots.Children) != 1 || boots.Children[0].Label != "Winter" {
		t.Fatalf("boots = %+v", boots)
	}
	if len(boots.Children[0].Children) != 0 {
		t.Fatalf("level 4 must not render: %+v", boots.Children[0].Children)
	}
	if len(shop.Children[2].Children) != 0 {
		t.Fatalf("child without slug must be skipped: %+v", shop.Children[2])
	}
	if len(tree[1].Children) != 0 {
		t.Fatalf("item without the checkbox must not list children: %+v", tree[1])
	}
	if repo.findAllN != 1 {
		t.Fatalf("FindAll calls = %d, want 1", repo.findAllN)
	}
}

// PR-2123: a subcategory added by hand under a "show category tree" item is
// not listed a second time by the tree. The hand-added entry keeps its label
// and position; without children of its own it takes the tree's subcategories.
func TestMenuResolverCategoryTreeSkipsHandAddedChildren(t *testing.T) {
	all := []catalog.Category{
		childCategory("c0", "", "Shop", "shop", 0),
		childCategory("c1a", "c0", "Shoes", "shoes", 1),
		childCategory("c1b", "c0", "Bags", "bags", 2),
		childCategory("c1c", "c0", "Hats", "hats", 3),
		childCategory("c2", "c1a", "Boots", "boots", 0),
		childCategory("c2b", "c1b", "Totes", "totes", 0),
	}
	repo := &treeCategoryRepo{
		stubCategoryRepo: stubCategoryRepo{byID: map[string]*catalog.Category{"c0": &all[0], "c1a": &all[1]}},
		all:              all,
	}
	resolver := cmsApp.NewMenuResolver(repo, stubPageRepo{})

	item, _ := cms.NewMenuItem("m1", "menu-1", "", "Shop", cms.LinkTypeCategory, "c0", 0)
	item.SetShowCategoryTree(true)
	ourShoes, _ := cms.NewMenuItem("m2", "menu-1", "m1", "Our shoes", cms.LinkTypeCategory, "c1a", 0)
	bags, _ := cms.NewMenuItem("m3", "menu-1", "m1", "Bags", cms.LinkTypeURL, "/categories/bags/", 1)
	bagSale, _ := cms.NewMenuItem("m4", "menu-1", "m3", "Bag sale", cms.LinkTypeURL, "/sale/bags", 0)

	tree, err := resolver.ResolveTree(context.Background(), []*cms.MenuItem{item, ourShoes, bags, bagSale})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := tree[0].Children
	if len(got) != 3 || got[0].Label != "Our shoes" || got[1].Label != "Bags" || got[2].Label != "Hats" {
		t.Fatalf("children = %+v, want Our shoes, Bags, Hats (no tree duplicates)", got)
	}
	if len(got[0].Children) != 1 || got[0].Children[0].Label != "Boots" {
		t.Fatalf("hand-added Shoes without children takes the tree's subcategories: %+v", got[0])
	}
	if len(got[1].Children) != 1 || got[1].Children[0].Label != "Bag sale" {
		t.Fatalf("hand-added Bags keeps its own children: %+v", got[1])
	}
}

// PR-2154: the Categories link with "show category tree" lists every
// top-level category, three levels deep; without it, it is a plain link.
func TestMenuResolverCategoriesLinkTree(t *testing.T) {
	all := []catalog.Category{
		childCategory("b", "", "Bags", "bags", 2),
		childCategory("s", "", "Shoes", "shoes", 1),
		childCategory("s1", "s", "Boots", "boots", 0),
		childCategory("s2", "s1", "Winter", "winter", 0),
		childCategory("s3", "s2", "Too deep", "too-deep", 0),
		childCategory("n", "", "No slug", " ", 0),
	}
	repo := &treeCategoryRepo{all: all}
	resolver := cmsApp.NewMenuResolver(repo, stubPageRepo{})

	link, _ := cms.NewMenuItem("all", "menu-1", "", "Categories", cms.LinkTypeURL, "/categories/", 0)
	link.SetShowCategoryTree(true)
	tree, err := resolver.ResolveTree(context.Background(), []*cms.MenuItem{link})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if len(tree) != 1 || tree[0].URL != "/categories/" || tree[0].Label != "Categories" {
		t.Fatalf("tree = %+v", tree)
	}
	got := tree[0].Children
	if len(got) != 2 || got[0].Label != "Shoes" || got[0].URL != "/categories/shoes" || got[1].Label != "Bags" {
		t.Fatalf("top level = %+v, want Shoes, Bags (no slug skipped)", got)
	}
	if len(got[0].Children) != 1 || len(got[0].Children[0].Children) != 1 || got[0].Children[0].Children[0].Label != "Winter" {
		t.Fatalf("Shoes subtree = %+v", got[0])
	}
	if len(got[0].Children[0].Children[0].Children) != 0 {
		t.Fatal("a fourth level must not render")
	}

	plain, _ := cms.NewMenuItem("all", "menu-1", "", "Categories", cms.LinkTypeURL, "/categories", 0)
	tree, err = resolver.ResolveTree(context.Background(), []*cms.MenuItem{plain})
	if err != nil || len(tree) != 1 || len(tree[0].Children) != 0 {
		t.Fatalf("without the checkbox the link has no tree: %+v err=%v", tree, err)
	}
}
