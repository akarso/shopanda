package storefront

import (
	"net/http"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/domain/catalog"
)

// WithProductRelations enables upsells on the product page and cross-sells
// in the cart (PR-1980). The service also carries both shop switches.
func (h *StorefrontHandler) WithProductRelations(relations *catalogapp.ProductRelations) *StorefrontHandler {
	h.relations = relations
	return h
}

// upsellCards returns the upsell cards for product, or nil when the switch
// is off or nothing qualifies. A failure is logged and hides the block.
// The page carries RecommendationsTag (switch changes) and the product tag
// of each card; a relations save publishes product.updated for product.
func (h *StorefrontHandler) upsellCards(r *http.Request, product *catalog.Product) []StorefrontProductCard {
	if h.relations == nil || product == nil {
		return nil
	}
	ctx := r.Context()
	cacheapp.AddPageTags(ctx, cacheapp.RecommendationsTag())
	found, err := h.relations.Upsells(ctx, product.ID)
	if err == nil {
		var cards []StorefrontProductCard
		cards, err = h.recommendationCards(ctx, found)
		if err == nil {
			return cards
		}
	}
	h.logRelationsFailure("storefront.upsells.failed", err, map[string]interface{}{"product_id": product.ID})
	return nil
}

// crossSellCards returns cross-sell cards for the products in the cart (in
// line order), or nil. The cart page is never full-page cached.
func (h *StorefrontHandler) crossSellCards(r *http.Request, items []StorefrontCartItem) []StorefrontProductCard {
	if h.relations == nil || len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if item.productID == "" || seen[item.productID] {
			continue
		}
		seen[item.productID] = true
		ids = append(ids, item.productID)
	}
	found, err := h.relations.CrossSells(r.Context(), ids)
	if err == nil {
		var cards []StorefrontProductCard
		cards, err = h.recommendationCards(r.Context(), found)
		if err == nil {
			return cards
		}
	}
	h.logRelationsFailure("storefront.cross_sells.failed", err, nil)
	return nil
}

func (h *StorefrontHandler) logRelationsFailure(event string, err error, fields map[string]interface{}) {
	if h.log == nil || err == nil {
		return
	}
	if fields == nil {
		fields = map[string]interface{}{}
	}
	fields["error"] = err.Error()
	h.log.Warn(event, fields)
}
