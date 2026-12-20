package cms

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	domaincms "github.com/akarso/shopanda/internal/domain/cms"
)

// ResolvedMenuItem is a menu entry with a resolved storefront URL.
type ResolvedMenuItem struct {
	Label    string
	URL      string
	Children []ResolvedMenuItem
}

// MenuResolver resolves menu item targets to URLs.
type MenuResolver struct {
	categories catalog.CategoryRepository
	pages      domaincms.PageRepository
}

type resolveTargets struct {
	categories map[string]*catalog.Category
	pages      map[string]*domaincms.Page
	// childCategories holds child categories by parent ID ("" for top-level
	// categories), sorted by position then name. Loaded only when an item
	// shows a category tree.
	childCategories map[string][]catalog.Category
}

// MaxCategoryTreeDepth is how many category levels a "show category tree"
// item lists below itself.
const MaxCategoryTreeDepth = 3

// NewMenuResolver creates a MenuResolver.
func NewMenuResolver(categories catalog.CategoryRepository, pages domaincms.PageRepository) *MenuResolver {
	return &MenuResolver{categories: categories, pages: pages}
}

// ResolveTree builds a nested menu from flat active items.
func (r *MenuResolver) ResolveTree(ctx context.Context, items []*domaincms.MenuItem) ([]ResolvedMenuItem, error) {
	active := make([]*domaincms.MenuItem, 0, len(items))
	for _, item := range items {
		if item != nil && item.IsActive() {
			active = append(active, item)
		}
	}
	if len(active) == 0 {
		return nil, nil
	}
	targets, err := r.loadTargets(ctx, active)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*domaincms.MenuItem, len(active))
	children := make(map[string][]*domaincms.MenuItem)
	var roots []*domaincms.MenuItem
	for _, item := range active {
		byID[item.ID()] = item
	}
	for _, item := range active {
		parentID := item.ParentID()
		if parentID == "" {
			roots = append(roots, item)
			continue
		}
		if _, ok := byID[parentID]; !ok {
			continue
		}
		children[parentID] = append(children[parentID], item)
	}
	sortMenuItems(roots)
	for id := range children {
		sortMenuItems(children[id])
	}
	out := make([]ResolvedMenuItem, 0, len(roots))
	for _, root := range roots {
		resolved, err := r.resolveItem(root, children, targets)
		if err != nil {
			return nil, err
		}
		if resolved != nil {
			out = append(out, *resolved)
		}
	}
	return out, nil
}

func (r *MenuResolver) loadTargets(ctx context.Context, items []*domaincms.MenuItem) (*resolveTargets, error) {
	targets := &resolveTargets{
		categories: make(map[string]*catalog.Category),
		pages:      make(map[string]*domaincms.Page),
	}
	categoryIDs := make(map[string]struct{})
	pageIDs := make(map[string]struct{})
	for _, item := range items {
		switch item.LinkType() {
		case domaincms.LinkTypeCategory:
			categoryIDs[item.LinkTarget()] = struct{}{}
		case domaincms.LinkTypePage:
			pageIDs[item.LinkTarget()] = struct{}{}
		}
	}
	if r.categories != nil {
		for id := range categoryIDs {
			category, err := r.categories.FindByID(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("menu resolver: category %q: %w", id, err)
			}
			if category != nil {
				targets.categories[id] = category
			}
		}
	}
	if r.categories != nil && anyShowsCategoryTree(items) {
		all, err := r.categories.FindAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("menu resolver: category tree: %w", err)
		}
		targets.childCategories = groupChildCategories(all)
	}
	if r.pages != nil {
		for id := range pageIDs {
			page, err := r.pages.FindByID(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("menu resolver: page %q: %w", id, err)
			}
			if page != nil {
				targets.pages[id] = page
			}
		}
	}
	return targets, nil
}

func (r *MenuResolver) resolveItem(item *domaincms.MenuItem, children map[string][]*domaincms.MenuItem, targets *resolveTargets) (*ResolvedMenuItem, error) {
	url, ok, err := r.resolveURL(item, targets)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	resolved := ResolvedMenuItem{Label: item.Label(), URL: url}
	for _, child := range children[item.ID()] {
		childResolved, err := r.resolveItem(child, children, targets)
		if err != nil {
			return nil, err
		}
		if childResolved != nil {
			resolved.Children = append(resolved.Children, *childResolved)
		}
	}
	if item.ShowCategoryTree() {
		// The Categories link lists every top-level category (PR-2154).
		parentID := item.LinkTarget()
		if item.IsCategoriesLink() {
			parentID = ""
		}
		// Since PR-2154 a menu with both the tree and items nested by hand
		// cannot be saved; one saved before keeps the PR-2123 merge here.
		resolved.Children = mergeCategoryTree(resolved.Children, categoryTree(targets.childCategories, parentID, MaxCategoryTreeDepth))
	}
	return &resolved, nil
}

// mergeCategoryTree appends the tree entries no hand-added child already
// links to. A hand-added duplicate keeps its label and position and, when it
// has no children of its own, takes the tree entry's subcategories.
func mergeCategoryTree(manual, tree []ResolvedMenuItem) []ResolvedMenuItem {
	byURL := make(map[string]int, len(manual))
	for i, child := range manual {
		key := menuURLKey(child.URL)
		if _, seen := byURL[key]; !seen {
			byURL[key] = i
		}
	}
	for _, entry := range tree {
		i, dup := byURL[menuURLKey(entry.URL)]
		if !dup {
			manual = append(manual, entry)
			continue
		}
		if len(manual[i].Children) == 0 {
			manual[i].Children = entry.Children
		}
	}
	return manual
}

func menuURLKey(url string) string {
	return strings.TrimSuffix(strings.TrimSpace(url), "/")
}

func anyShowsCategoryTree(items []*domaincms.MenuItem) bool {
	for _, item := range items {
		if item.ShowCategoryTree() {
			return true
		}
	}
	return false
}

func groupChildCategories(all []catalog.Category) map[string][]catalog.Category {
	children := make(map[string][]catalog.Category)
	for _, c := range all {
		parentID := ""
		if c.ParentID != nil {
			parentID = *c.ParentID
		}
		children[parentID] = append(children[parentID], c)
	}
	for id := range children {
		list := children[id]
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Position != list[j].Position {
				return list[i].Position < list[j].Position
			}
			return list[i].Name < list[j].Name
		})
	}
	return children
}

// categoryTree lists the children of parentID, depth levels deep. A
// category without a slug has no storefront URL, so it and its subtree
// are skipped.
func categoryTree(children map[string][]catalog.Category, parentID string, depth int) []ResolvedMenuItem {
	if depth <= 0 {
		return nil
	}
	var out []ResolvedMenuItem
	for _, c := range children[parentID] {
		slug := strings.TrimSpace(c.Slug)
		if slug == "" {
			continue
		}
		out = append(out, ResolvedMenuItem{
			Label:    c.Name,
			URL:      "/categories/" + slug,
			Children: categoryTree(children, c.ID, depth-1),
		})
	}
	return out
}

func (r *MenuResolver) resolveURL(item *domaincms.MenuItem, targets *resolveTargets) (string, bool, error) {
	switch item.LinkType() {
	case domaincms.LinkTypeURL:
		return item.LinkTarget(), true, nil
	case domaincms.LinkTypeCategory:
		if r.categories == nil {
			return "", false, nil
		}
		category := targets.categories[item.LinkTarget()]
		if category == nil {
			return "", false, nil
		}
		slug := strings.TrimSpace(category.Slug)
		if slug == "" {
			return "", false, nil
		}
		return "/categories/" + slug, true, nil
	case domaincms.LinkTypePage:
		if r.pages == nil {
			return "", false, nil
		}
		page := targets.pages[item.LinkTarget()]
		if page == nil || !page.IsActive() {
			return "", false, nil
		}
		slug := strings.TrimSpace(page.Slug())
		if slug == "" {
			return "", false, nil
		}
		return "/pages/" + slug, true, nil
	default:
		return "", false, nil
	}
}

func sortMenuItems(items []*domaincms.MenuItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Position() != items[j].Position() {
			return items[i].Position() < items[j].Position()
		}
		return items[i].Label() < items[j].Label()
	})
}
