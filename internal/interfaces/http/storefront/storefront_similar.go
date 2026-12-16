package storefront

import (
	"context"
	"net/http"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	catalogapp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
)

// WithSimilarProducts enables the similar-products block on the product page
// (PR-1979). The finder also carries the shop on/off switch.
func (h *StorefrontHandler) WithSimilarProducts(finder *catalogapp.SimilarProducts) *StorefrontHandler {
	h.similar = finder
	return h
}

// similarProductCards returns the cards for the similar-products block, or
// nil when the block is off or nothing qualifies. A read failure is logged
// and hides the block; it never fails the product page.
//
// Cache tags: every page carries RecommendationsTag so a switch change purges
// it. With the block on it also carries ListingTag (a product newly visible
// in the category, or a changed attribute, can change the list) and the
// product tag of each card (price, stock, visibility of a shown product).
func (h *StorefrontHandler) similarProductCards(r *http.Request, product *catalog.Product) []StorefrontProductCard {
	if h.similar == nil || product == nil {
		return nil
	}
	ctx := r.Context()
	cacheapp.AddPageTags(ctx, cacheapp.RecommendationsTag())
	on, err := h.similar.Enabled(ctx)
	if err != nil {
		h.logSimilarFailure(product.ID, err)
		return nil
	}
	if !on {
		return nil
	}
	cacheapp.AddPageTags(ctx, cacheapp.ListingTag())
	tree, err := h.cachedCategories(ctx)
	if err != nil {
		h.logSimilarFailure(product.ID, err)
		return nil
	}
	found, err := h.similar.Find(ctx, product, tree)
	if err != nil {
		h.logSimilarFailure(product.ID, err)
		return nil
	}
	cards, err := h.recommendationCards(ctx, found)
	if err != nil {
		h.logSimilarFailure(product.ID, err)
		return nil
	}
	return cards
}

// recommendationCards builds product cards for a recommendation block: the
// listing pipeline adds price and stock, each card's product tag goes on the
// page. Empty input returns nil.
func (h *StorefrontHandler) recommendationCards(ctx context.Context, products []catalog.Product) ([]StorefrontProductCard, error) {
	if len(products) == 0 {
		return nil, nil
	}
	ptrs := make([]*catalog.Product, len(products))
	for i := range products {
		ptrs[i] = &products[i]
		cacheapp.AddPageTags(ctx, cacheapp.ProductTag(products[i].ID))
	}
	listing := composition.NewListingContext(ptrs)
	listing.Ctx = ctx
	fillCompositionStore(ctx, &listing.StoreID, &listing.Currency, &listing.Country)
	if h.plp != nil {
		if err := h.plp.Execute(listing); err != nil {
			return nil, err
		}
	}
	cards := offerCards(h.text(ctx), storefrontLocale(ctx), listing.Products, listing.Currency, composition.PriceIndicationsFromMeta(listing.Meta), composition.OffersFromMeta(listing.Meta))
	return h.withCardImages(ctx, h.withCardShelfTax(ctx, cards, listing.Products)), nil
}

// offerCards builds product cards from listing offers (price and stock per
// product) instead of search hits. A product without an offer shows no price
// and no stock badge.
func offerCards(tx storefrontText, money locale.Formatter, products []*catalog.Product, currency string, indications map[string]map[string]interface{}, offers map[string]composition.PublicOffer) []StorefrontProductCard {
	out := make([]StorefrontProductCard, 0, len(products))
	for _, product := range products {
		if product == nil {
			continue
		}
		card := StorefrontProductCard{
			Name:     product.Name,
			Slug:     product.Slug,
			ImageURL: imageURLFromAttrs(product.Attributes),
			image:    productImageAttachment(product),
			TitleTag: "h3",
		}
		if offer, ok := offers[product.ID]; ok {
			if offer.Amount != nil {
				cur := offer.Currency
				if cur == "" {
					cur = currency
				}
				card.PriceText = formatStorefrontMoney(money, *offer.Amount, cur)
				card.priceAmount, card.priceCurrency = *offer.Amount, cur
			}
			card.StockKnown = true
			card.InStock = offer.InStock
			card.Availability = tx.T("Out of stock")
			if offer.InStock {
				card.Availability = tx.T("In stock")
			}
		}
		if data, ok := indications[product.ID]; ok && data != nil {
			if lowest, ok := data["lowest_30d_price"].(string); ok && lowest != "" {
				card.ShowOmnibus = true
				card.OmnibusLowest30d = lowest
				card.OmnibusCurrency, _ = data["currency"].(string)
				card.OmnibusText = omnibusText(money, lowest, card.OmnibusCurrency)
			}
		}
		out = append(out, card)
	}
	return out
}

func (h *StorefrontHandler) logSimilarFailure(productID string, err error) {
	if h.log == nil {
		return
	}
	h.log.Warn("storefront.similar_products.failed", map[string]interface{}{
		"product_id": productID,
		"error":      err.Error(),
	})
}
