package cms_test

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/cms"
)

func TestValidMenuCode(t *testing.T) {
	if !cms.ValidMenuCode("header") || !cms.ValidMenuCode("footer") {
		t.Fatal("expected header and footer to be valid menu codes")
	}
	if cms.ValidMenuCode("sidebar") {
		t.Fatal("expected unknown code to be invalid")
	}
}

func TestNewMenuItemValidation(t *testing.T) {
	_, err := cms.NewMenuItem("item-1", "menu-1", "", "Home", cms.LinkTypeURL, "", 0)
	if err == nil {
		t.Fatal("expected url target required")
	}
	_, err = cms.NewMenuItem("item-1", "menu-1", "", "Home", cms.LinkTypeCategory, "", 0)
	if err == nil {
		t.Fatal("expected category target required")
	}
	item, err := cms.NewMenuItem("item-1", "menu-1", "", "Home", cms.LinkTypeURL, "/", 0)
	if err != nil || item.Label() != "Home" {
		t.Fatalf("unexpected item: %v err=%v", item, err)
	}
}

func TestValidateMenuItemsCycle(t *testing.T) {
	a, _ := cms.NewMenuItem("a", "menu-1", "", "A", cms.LinkTypeURL, "/", 0)
	b, _ := cms.NewMenuItem("b", "menu-1", "a", "B", cms.LinkTypeURL, "/b", 1)
	c, _ := cms.NewMenuItem("c", "menu-1", "b", "C", cms.LinkTypeURL, "/c", 2)
	aCycle := cms.NewMenuItemFromDB("a", "menu-1", "c", "A", cms.LinkTypeURL, "/", 0, true, a.CreatedAt(), a.UpdatedAt())
	if err := cms.ValidateMenuItems([]*cms.MenuItem{aCycle, b, c}); err == nil {
		t.Fatal("expected cycle error")
	}
	if err := cms.ValidateMenuItems([]*cms.MenuItem{a, b, c}); err != nil {
		t.Fatalf("valid tree rejected: %v", err)
	}
}

func TestValidateMenuItemsDuplicateID(t *testing.T) {
	a, _ := cms.NewMenuItem("dup", "menu-1", "", "A", cms.LinkTypeURL, "/", 0)
	b, _ := cms.NewMenuItem("dup", "menu-1", "", "B", cms.LinkTypeURL, "/b", 1)
	if err := cms.ValidateMenuItems([]*cms.MenuItem{a, b}); err == nil {
		t.Fatal("expected duplicate id error")
	}
}

func TestValidateMenuItemsUnknownParent(t *testing.T) {
	item, _ := cms.NewMenuItem("a", "menu-1", "missing", "A", cms.LinkTypeURL, "/", 0)
	if err := cms.ValidateMenuItems([]*cms.MenuItem{item}); err == nil {
		t.Fatal("expected unknown parent error")
	}
}

func TestMenuItemShowCategoryTree_OnlyCategoryLinks(t *testing.T) {
	cat, _ := cms.NewMenuItem("c", "menu-1", "", "Shoes", cms.LinkTypeCategory, "cat-1", 0)
	cat.SetShowCategoryTree(true)
	if !cat.ShowCategoryTree() {
		t.Fatal("category item: expected show category tree on")
	}
	link, _ := cms.NewMenuItem("u", "menu-1", "", "Home", cms.LinkTypeURL, "/", 1)
	link.SetShowCategoryTree(true)
	if link.ShowCategoryTree() {
		t.Fatal("url item: show category tree must stay off")
	}
}

// PR-2154: the Categories link (/categories) can show the tree too.
func TestMenuItem_CategoriesLinkCanShowTree(t *testing.T) {
	for _, target := range []string{"/categories", " /categories/ "} {
		link, _ := cms.NewMenuItem("all", "menu-1", "", "Categories", cms.LinkTypeURL, target, 0)
		if !link.IsCategoriesLink() || !link.CanShowCategoryTree() {
			t.Fatalf("%q: want the Categories link", target)
		}
		link.SetShowCategoryTree(true)
		if !link.ShowCategoryTree() {
			t.Fatalf("%q: show category tree must stay on", target)
		}
	}
	for _, target := range []string{"/categories/shoes", "/categoriesx", "https://example.com/categories"} {
		link, _ := cms.NewMenuItem("u", "menu-1", "", "X", cms.LinkTypeURL, target, 0)
		if link.IsCategoriesLink() || link.CanShowCategoryTree() {
			t.Fatalf("%q is not the Categories link", target)
		}
	}
	page, _ := cms.NewMenuItem("p", "menu-1", "", "Categories", cms.LinkTypePage, "/categories", 0)
	if page.IsCategoriesLink() || page.CanShowCategoryTree() {
		t.Fatal("a page link is never the Categories link")
	}
	cat, _ := cms.NewMenuItem("c", "menu-1", "", "Shoes", cms.LinkTypeCategory, "cat-1", 0)
	if cat.IsCategoriesLink() || !cat.CanShowCategoryTree() {
		t.Fatal("a category link can show the tree but is not the Categories link")
	}
}

// PR-2154: a link shows its generated tree or items nested by hand, never
// both; under a category or the Categories link only categories nest.
func TestValidateMenuItems_CategoryNesting(t *testing.T) {
	item := func(id, parent, label string, kind cms.LinkType, target string) *cms.MenuItem {
		it, err := cms.NewMenuItem(id, "menu-1", parent, label, kind, target, 0)
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	all := item("all", "", "Categories", cms.LinkTypeURL, "/categories")
	shoes := item("shoes", "", "Shoes", cms.LinkTypeCategory, "cat-shoes")
	about := item("about", "", "About", cms.LinkTypeURL, "/about")

	ok := [][]*cms.MenuItem{
		{all, shoes, item("boots", "all", "Boots", cms.LinkTypeCategory, "cat-boots")},
		{shoes, item("boots", "shoes", "Boots", cms.LinkTypeCategory, "cat-boots")},
		{about, item("team", "about", "Team", cms.LinkTypePage, "page-1"), item("blog", "about", "Blog", cms.LinkTypeURL, "/blog")},
		{about, item("c", "about", "Shoes", cms.LinkTypeCategory, "cat-shoes")},
	}
	for i, batch := range ok {
		if err := cms.ValidateMenuItems(batch); err != nil {
			t.Errorf("ok batch %d refused: %v", i, err)
		}
	}

	treeOn := item("tree", "", "Shop", cms.LinkTypeCategory, "cat-0")
	treeOn.SetShowCategoryTree(true)
	allTree := item("alltree", "", "Categories", cms.LinkTypeURL, "/categories/")
	allTree.SetShowCategoryTree(true)
	bad := []struct {
		batch []*cms.MenuItem
		want  string
	}{
		{[]*cms.MenuItem{all, item("x", "all", "About", cms.LinkTypeURL, "/about")}, `menu items: only categories can be nested under "Categories"; move "About" out`},
		{[]*cms.MenuItem{shoes, item("x", "shoes", "Terms", cms.LinkTypePage, "page-1")}, `menu items: only categories can be nested under "Shoes"; move "Terms" out`},
		{[]*cms.MenuItem{treeOn, item("x", "tree", "Boots", cms.LinkTypeCategory, "cat-boots")}, `menu items: "Shop" shows its category tree, so nothing can be nested under it; turn off Show category tree or move "Boots" out`},
		{[]*cms.MenuItem{allTree, item("x", "alltree", "Boots", cms.LinkTypeCategory, "cat-boots")}, `menu items: "Categories" shows its category tree, so nothing can be nested under it; turn off Show category tree or move "Boots" out`},
	}
	for i, c := range bad {
		err := cms.ValidateMenuItems(c.batch)
		if err == nil || err.Error() != c.want {
			t.Errorf("bad batch %d: got %v, want %q", i, err, c.want)
		}
	}
}
