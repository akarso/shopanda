package catalog

import (
	"context"

	"github.com/akarso/shopanda/internal/domain/cart"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// CartWeight sums the shipping weight of the cart lines (PR-1992). Lines
// whose product does not ship by weight are skipped; a line that should count
// but has no weight, or cannot be loaded, makes the result Unknown. Lookup
// errors also return Unknown: a quote must not fail on weight alone.
// variantLookup / productLookup may be nil; when set they are tried first.
func CartWeight(
	ctx context.Context,
	c *cart.Cart,
	products catalog.ProductRepository,
	variants catalog.VariantRepository,
	variantLookup func(variantID string) *catalog.Variant,
	productLookup func(productID string) *catalog.Product,
) catalog.CartWeight {
	var w catalog.CartWeight
	if c == nil {
		w.Unknown = true
		return w
	}
	loaded := make(map[string]*catalog.Product)
	for _, item := range c.Items {
		var v *catalog.Variant
		if variantLookup != nil {
			v = variantLookup(item.VariantID)
		}
		if v == nil && variants != nil {
			v, _ = variants.FindByID(ctx, item.VariantID)
		}
		if v == nil {
			w.Unknown = true
			continue
		}
		p, ok := loaded[v.ProductID]
		if !ok {
			if productLookup != nil {
				p = productLookup(v.ProductID)
			}
			if p == nil && products != nil {
				p, _ = products.FindByID(ctx, v.ProductID)
			}
			loaded[v.ProductID] = p
		}
		w.Add(p, v, item.Quantity)
	}
	return w
}
