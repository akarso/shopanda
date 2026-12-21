package storefront

import (
	"context"
	"net/http"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/search"
)

// storefrontInStockParam is the listing URL parameter of the "In stock
// only" filter (PR-1983b).
const storefrontInStockParam = "in_stock"

// inStockFilterReader is the shop setting for the "In stock only" filter
// (PR-1983c). appinventory.StockRules implements it.
type inStockFilterReader interface {
	InStockFilter(ctx context.Context) (inventory.InStockFilterMode, error)
}

// WithInStockFilter reads the shop's "In stock only" setting (PR-1983c).
// Without it the filter is shown and off until turned on.
func (h *StorefrontHandler) WithInStockFilter(r inStockFilterReader) *StorefrontHandler {
	h.inStockFilter = r
	return h
}

// applyInStockFilterMode applies the shop setting to the parsed listing:
// hide ignores in_stock; on filters a listing without in_stock, and
// in_stock=0 (any value that is not true) turns it off. A read error
// keeps the filter shown and off (the PR-1983b behaviour).
func (h *StorefrontHandler) applyInStockFilterMode(ctx context.Context, params *storefrontListingParams) {
	mode := inventory.InStockFilterShow
	if h.inStockFilter != nil {
		if m, err := h.inStockFilter.InStockFilter(ctx); err == nil {
			mode = m
		}
	}
	switch mode {
	case inventory.InStockFilterHide:
		params.InStockHidden = true
		params.InStockOnly = false
	case inventory.InStockFilterOn:
		params.InStockDefaultOn = true
		if params.inStockRaw == "" {
			params.InStockOnly = true
		}
	}
}

// inStockURLValue is the in_stock URL value of a listing state: nothing
// when it matches the shop default, "1" to turn it on, "0" to turn it off.
func inStockURLValue(on, defaultOn bool) string {
	switch {
	case on && !defaultOn:
		return "1"
	case !on && defaultOn:
		return "0"
	}
	return ""
}

// storefrontInStockFilterGroup is the Availability group: one chip that
// turns the "In stock only" filter on or off (back to page 1). It is left
// out when the shop hides the filter, and of a listing with no products
// unless the filter is what emptied it. The chip has no count when off:
// search does not count in-stock products separately.
func storefrontInStockFilterGroup(tx storefrontText, r *http.Request, params storefrontListingParams, result search.SearchResult) *StorefrontFilterGroup {
	if params.InStockHidden || (result.Total == 0 && !params.InStockOnly) {
		return nil
	}
	toggled := inStockURLValue(!params.InStockOnly, params.InStockDefaultOn)
	value := StorefrontFilterValue{
		Label:    tx.T("In stock only"),
		URL:      storefrontURL(r, params, map[string]string{storefrontInStockParam: toggled, "page": "1"}),
		Selected: params.InStockOnly,
	}
	if params.InStockOnly {
		value.Count = result.Total
	}
	return &StorefrontFilterGroup{Name: tx.T("Availability"), Values: []StorefrontFilterValue{value}}
}
