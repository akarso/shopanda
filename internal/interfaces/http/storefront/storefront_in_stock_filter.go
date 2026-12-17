package storefront

import (
	"net/http"

	"github.com/akarso/shopanda/internal/domain/search"
)

// storefrontInStockParam is the listing URL parameter of the "In stock
// only" filter (PR-1983b).
const storefrontInStockParam = "in_stock"

// storefrontInStockFilterGroup is the Availability group: one chip that
// turns the "In stock only" filter on or off (back to page 1). It is left
// out of a listing with no products, unless the filter is what emptied it.
// The chip has no count when off: search does not count in-stock products
// separately.
func storefrontInStockFilterGroup(tx storefrontText, r *http.Request, params storefrontListingParams, result search.SearchResult) *StorefrontFilterGroup {
	if result.Total == 0 && !params.InStockOnly {
		return nil
	}
	value := StorefrontFilterValue{
		Label:    tx.T("In stock only"),
		URL:      storefrontURL(r, params, map[string]string{storefrontInStockParam: "1", "page": "1"}),
		Selected: params.InStockOnly,
	}
	if params.InStockOnly {
		value.URL = storefrontURL(r, params, map[string]string{storefrontInStockParam: "", "page": "1"})
		value.Count = result.Total
	}
	return &StorefrontFilterGroup{Name: tx.T("Availability"), Values: []StorefrontFilterValue{value}}
}
