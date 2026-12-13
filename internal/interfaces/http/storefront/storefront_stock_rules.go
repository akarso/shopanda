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
}

// WithStockRules enables the "Available on backorder" note on cart lines.
// The product page reads the backorder flag from the catalog offer.
func (h *StorefrontHandler) WithStockRules(stock inventory.StockRepository, backorders appinventory.BackorderPolicyReader) *StorefrontHandler {
	h.stockRules = storefrontStockRules{stock: stock, backorders: backorders}
	return h
}

// cartLineOnBackorder reports a cart line above stock on hand whose product
// sells the rest on backorder. A read failure shows no note: the cart and
// checkout gates still decide whether the line can be bought.
func (h *StorefrontHandler) cartLineOnBackorder(ctx context.Context, productID, variantID string, qty int) bool {
	rules := h.stockRules
	if rules.stock == nil || rules.backorders == nil {
		return false
	}
	policy, err := rules.backorders.BackorderPolicy(ctx, productID)
	if err != nil || !policy.Allowed {
		return false
	}
	entry, err := rules.stock.GetStock(ctx, variantID)
	if err != nil {
		return false
	}
	return entry.Quantity < qty
}
