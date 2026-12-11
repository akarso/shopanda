package pricing

import "context"

// CurrencyRelabelScope selects the price rows checked against a store's
// currency: rows of StoreID, plus global rows (empty store_id) when
// IncludeGlobal is set (the default store). Currency is the store currency.
type CurrencyRelabelScope struct {
	StoreID       string
	Currency      string
	IncludeGlobal bool
}

// CurrencyMix counts price rows in one currency other than the store currency.
// Movable rows have no other price row for the same variant and store, so a
// relabel can change them without touching another row.
type CurrencyMix struct {
	Currency   string
	StoreRows  int
	GlobalRows int
	Movable    int
}

// RelabeledPrice is one price row whose currency label was changed.
// The amount is unchanged.
type RelabeledPrice struct {
	PriceID      string
	VariantID    string
	ProductID    string
	StoreID      string
	FromCurrency string
	Amount       int64
}

// CurrencyRelabelResult reports a relabel. Skipped rows kept their currency
// because the variant has another price row for the same store (one already in
// the target currency, or a second wrong one). SkippedSKUs lists a few of them.
type CurrencyRelabelResult struct {
	Moved       []RelabeledPrice
	Skipped     int
	SkippedSKUs []string
}

// CurrencyRelabeler finds and fixes price rows in the wrong currency.
// RelabelCurrency changes only the currency code (no conversion), in one
// transaction, and records a price history snapshot for each moved row.
type CurrencyRelabeler interface {
	CurrencyMix(ctx context.Context, scope CurrencyRelabelScope) ([]CurrencyMix, error)
	RelabelCurrency(ctx context.Context, scope CurrencyRelabelScope) (CurrencyRelabelResult, error)
}
