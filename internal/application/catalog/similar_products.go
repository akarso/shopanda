package catalog

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
)

// SimilarProductsLimit is the most products the block shows.
const SimilarProductsLimit = 8

// similarCandidatesPerCategory caps the rows read from one category.
const similarCandidatesPerCategory = 100

// SimilarProductsSource reads a product's categories and the products in a
// category. The postgres product repository implements both.
type SimilarProductsSource interface {
	ListCategoryIDsByProduct(ctx context.Context, productID string) ([]string, error)
	FindByCategoryID(ctx context.Context, categoryID string, offset, limit int) ([]catalog.Product, error)
}

// SimilarProducts picks products similar to a given product: products that
// share one of its categories, deepest category first, ranked inside a
// category by how many attribute values they share with the product.
// Products hidden from the catalog or not purchasable are left out.
type SimilarProducts struct {
	source SimilarProductsSource
	config ConfigGetter
	facts  catalog.VisibilityFactsSource
	opts   catalog.VisibilityOptions
}

// NewSimilarProducts creates the finder. A nil config means the switch is on.
func NewSimilarProducts(source SimilarProductsSource, config ConfigGetter) *SimilarProducts {
	if source == nil {
		panic("catalog.NewSimilarProducts: nil source")
	}
	return &SimilarProducts{source: source, config: config}
}

// WithVisibility applies the catalog visibility gates (nil facts = gates off,
// the same as storefront listings).
func (s *SimilarProducts) WithVisibility(facts catalog.VisibilityFactsSource, opts catalog.VisibilityOptions) *SimilarProducts {
	s.facts = facts
	s.opts = opts
	return s
}

// Enabled reports the shop switch. Unset means on.
func (s *SimilarProducts) Enabled(ctx context.Context) (bool, error) {
	return RecommendationSwitchOn(ctx, s.config, ConfigKeySimilarProductsEnabled)
}

// Find returns up to SimilarProductsLimit products similar to product.
// tree is the full category list; it only orders the product's categories
// by depth (a category missing from tree counts as a root).
func (s *SimilarProducts) Find(ctx context.Context, product *catalog.Product, tree []catalog.Category) ([]catalog.Product, error) {
	if product == nil || product.ID == "" {
		return nil, nil
	}
	categoryIDs, err := s.source.ListCategoryIDsByProduct(ctx, product.ID)
	if err != nil {
		return nil, fmt.Errorf("similar products: categories: %w", err)
	}
	categoryIDs = deepestFirst(categoryIDs, tree)

	seen := map[string]bool{product.ID: true}
	out := make([]catalog.Product, 0, SimilarProductsLimit)
	for _, categoryID := range categoryIDs {
		if len(out) >= SimilarProductsLimit {
			break
		}
		rows, err := s.source.FindByCategoryID(ctx, categoryID, 0, similarCandidatesPerCategory)
		if err != nil {
			return nil, fmt.Errorf("similar products: category %s: %w", categoryID, err)
		}
		fresh := make([]catalog.Product, 0, len(rows))
		for i := range rows {
			if seen[rows[i].ID] {
				continue
			}
			seen[rows[i].ID] = true
			fresh = append(fresh, rows[i])
		}
		fresh, err = s.visible(ctx, fresh)
		if err != nil {
			return nil, err
		}
		for _, p := range rankByEqualAttributes(product, fresh) {
			if len(out) >= SimilarProductsLimit {
				break
			}
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *SimilarProducts) visible(ctx context.Context, products []catalog.Product) ([]catalog.Product, error) {
	for _, surface := range []catalog.VisibilitySurface{catalog.VisibilitySurfaceCatalog, catalog.VisibilitySurfacePurchasable} {
		var err error
		products, err = catalog.FilterWithFacts(ctx, products, surface, s.facts, s.opts)
		if err != nil {
			return nil, fmt.Errorf("similar products: visibility: %w", err)
		}
	}
	return products, nil
}

// rankByEqualAttributes orders candidates by the number of attribute values
// equal to product's, most first. Ties keep the source order (newest first).
func rankByEqualAttributes(product *catalog.Product, candidates []catalog.Product) []catalog.Product {
	scores := make(map[string]int, len(candidates))
	for i := range candidates {
		scores[candidates[i].ID] = equalAttributeCount(product.Attributes, candidates[i].Attributes)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return scores[candidates[i].ID] > scores[candidates[j].ID]
	})
	return candidates
}

// equalAttributeCount counts keys whose values are equal non-empty strings
// (trimmed, case-insensitive) or equal numbers. Other value kinds (lists,
// objects, booleans) do not count.
func equalAttributeCount(a, b map[string]interface{}) int {
	n := 0
	for key, av := range a {
		bv, ok := b[key]
		if ok && attributeValuesEqual(av, bv) {
			n++
		}
	}
	return n
}

func attributeValuesEqual(a, b interface{}) bool {
	if as, ok := a.(string); ok {
		bs, ok := b.(string)
		as, bs = strings.TrimSpace(as), strings.TrimSpace(bs)
		return ok && as != "" && strings.EqualFold(as, bs)
	}
	af, aok := attributeNumber(a)
	bf, bok := attributeNumber(b)
	return aok && bok && af == bf
}

func attributeNumber(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// deepestFirst sorts category ids by depth in tree, deepest first, then id.
func deepestFirst(ids []string, tree []catalog.Category) []string {
	parent := make(map[string]string, len(tree))
	for i := range tree {
		if tree[i].ParentID != nil {
			parent[tree[i].ID] = *tree[i].ParentID
		}
	}
	depth := make(map[string]int, len(ids))
	for _, id := range ids {
		d := 0
		for cur, ok := parent[id]; ok && d <= len(tree); cur, ok = parent[cur] {
			d++
		}
		depth[id] = d
	}
	out := append([]string(nil), ids...)
	sort.SliceStable(out, func(i, j int) bool {
		if depth[out[i]] != depth[out[j]] {
			return depth[out[i]] > depth[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}
