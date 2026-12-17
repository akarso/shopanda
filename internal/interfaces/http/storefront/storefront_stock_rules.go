package storefront

import (
	"context"

	appinventory "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// storefrontStockRules are the reads behind the storefront backorder notes
// (PR-1982). Both are nil until WithStockRules.
type storefrontStockRules struct {
	stock      inventory.StockRepository
	backorders appinventory.BackorderPolicyReader
	// zeroStock resolves the zero stock display (PR-1983); nil shows
	// "Out of stock" as before.
	zeroStock zeroStockDisplayReader
}

// zeroStockDisplayReader is what the storefront needs from
// appinventory.StockRules for zero stock labels.
type zeroStockDisplayReader interface {
	ZeroStockDisplays(ctx context.Context, productIDs []string) (map[string]inventory.ZeroStockDisplay, error)
}

// storefrontZeroQuantityLabel is the English (msgid) of the stock text of a product with no stock
// whose zero stock display is show_zero (PR-1983).
const storefrontZeroQuantityLabel = "0 in stock"

// WithStockRules enables the "Available on backorder" note on cart lines.
// The product page reads the backorder flag from the catalog offer.
func (h *StorefrontHandler) WithStockRules(stock inventory.StockRepository, backorders appinventory.BackorderPolicyReader) *StorefrontHandler {
	h.stockRules.stock = stock
	h.stockRules.backorders = backorders
	return h
}

// WithZeroStockDisplay enables the "0 in stock" label for products whose
// zero stock display is show_zero (PR-1983). Hiding is done by the search
// filter and product blocks, not here.
func (h *StorefrontHandler) WithZeroStockDisplay(r zeroStockDisplayReader) *StorefrontHandler {
	h.stockRules.zeroStock = r
	return h
}

// withZeroStockLabels relabels out-of-stock cards of show_zero products.
// A read failure keeps "Out of stock".
func (h *StorefrontHandler) withZeroStockLabels(ctx context.Context, cards []StorefrontProductCard) []StorefrontProductCard {
	if h.stockRules.zeroStock == nil {
		return cards
	}
	ids := make([]string, 0, len(cards))
	for i := range cards {
		if cards[i].StockKnown && !cards[i].InStock && !cards[i].Backorder && cards[i].productID != "" {
			ids = append(ids, cards[i].productID)
		}
	}
	if len(ids) == 0 {
		return cards
	}
	displays, err := h.stockRules.zeroStock.ZeroStockDisplays(ctx, ids)
	if err != nil {
		return cards
	}
	for i := range cards {
		c := &cards[i]
		if c.StockKnown && !c.InStock && !c.Backorder && displays[c.productID] == inventory.ZeroStockShowZero {
			c.Availability = h.T(ctx, "0 in stock")
		}
	}
	return cards
}

// showsZeroQuantity reports that the product's zero stock display is
// show_zero.
func (h *StorefrontHandler) showsZeroQuantity(ctx context.Context, productID string) bool {
	if h.stockRules.zeroStock == nil {
		return false
	}
	displays, err := h.stockRules.zeroStock.ZeroStockDisplays(ctx, []string{productID})
	return err == nil && displays[productID] == inventory.ZeroStockShowZero
}

// cartLineOnBackorder reports a cart line above stock on hand whose product
// sells the rest on backorder. An untracked product (PR-1982b) never shows
// it. A read failure shows no note: the cart and
// checkout gates still decide whether the line can be bought.
func (h *StorefrontHandler) cartLineOnBackorder(ctx context.Context, productID, variantID string, qty int) bool {
	rules := h.stockRules
	if rules.stock == nil || rules.backorders == nil {
		return false
	}
	policy, err := rules.backorders.BackorderPolicy(ctx, productID)
	if err != nil || !policy.Allowed || policy.Untracked {
		return false
	}
	entry, err := rules.stock.GetStock(ctx, variantID)
	if err != nil {
		return false
	}
	return entry.Quantity < qty
}
