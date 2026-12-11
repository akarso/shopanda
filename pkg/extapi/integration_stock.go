package extapi

import (
	"context"
	"errors"
)

// Integration stock sync error codes for structured logging and plugin handling.
const (
	IntegrationErrorStockUnknownSKU      = "stock.unknown_sku"
	IntegrationErrorStockInvalidQuantity = "stock.invalid_quantity"
)

var (
	// ErrIntegrationStockUnknownSKU indicates a warehouse SKU is not in catalog.
	ErrIntegrationStockUnknownSKU = errors.New("integration stock unknown sku")
)

// StockLevelUpdate is one stock level keyed by variant SKU.
type StockLevelUpdate struct {
	SKU string `json:"sku"`
	// Quantity is the units not yet sold (the warehouse count). The store
	// subtracts the units it holds for open checkouts and unpaid orders, not
	// below 0.
	Quantity int `json:"quantity"`
}

// StockSyncResult summarizes a warehouse stock pull upsert run.
type StockSyncResult struct {
	Updated     int      `json:"updated"`
	Skipped     int      `json:"skipped"`
	UnknownSKUs []string `json:"unknown_skus,omitempty"`
	// RejectedSKUs are known SKUs that were not written because the product
	// cannot hold its own stock (a dynamic bundle). They are also counted in
	// Skipped. UpsertBySKU does not fail the batch for these rows.
	RejectedSKUs []string `json:"rejected_skus,omitempty"`
}

// IntegrationStockSyncer sets stock levels by SKU from a warehouse sync.
// Each Quantity is units not yet sold; see StockLevelUpdate.
type IntegrationStockSyncer interface {
	UpsertBySKU(ctx context.Context, updates []StockLevelUpdate) (StockSyncResult, error)
}
