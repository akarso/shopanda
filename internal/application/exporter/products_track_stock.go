package exporter

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// StockSettingsLister reads products' own stock rules.
// *postgres.ProductStockSettingsRepo implements it.
type StockSettingsLister interface {
	ListProductStockSettings(ctx context.Context, productIDs []string) (map[string]inventory.ProductStockSettings, error)
}

// WithStockSettings fills the track_stock column (PR-1982d). Without it the
// column stays empty.
func (exp *ProductExporter) WithStockSettings(stock StockSettingsLister) *ProductExporter {
	exp.stock = stock
	return exp
}

// trackStockCells returns the track_stock cell of each product with stored
// rules; it is empty when the product follows the shop.
func (exp *ProductExporter) trackStockCells(ctx context.Context, products []catalog.Product) (map[string]string, error) {
	out := map[string]string{}
	if exp.stock == nil {
		return out, nil
	}
	ids := make([]string, len(products))
	for i, p := range products {
		ids[i] = p.ID
	}
	stored, err := exp.stock.ListProductStockSettings(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("export: list stock settings: %w", err)
	}
	for productID, s := range stored {
		out[productID] = string(s.TrackStock)
	}
	return out, nil
}
