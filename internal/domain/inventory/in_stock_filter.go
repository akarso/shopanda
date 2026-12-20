package inventory

import "fmt"

// ConfigKeyInStockFilter is the shop setting for the storefront "In stock
// only" filter (PR-1983c): "show", "hide" or "on". Missing or unknown
// means show.
const ConfigKeyInStockFilter = "inventory.in_stock_filter"

// InStockFilterMode is how storefront listings offer the "In stock only"
// filter.
type InStockFilterMode string

const (
	// InStockFilterShow shows the filter, off until the shopper turns it on.
	InStockFilterShow InStockFilterMode = "show"
	// InStockFilterHide leaves the filter out; listings show every product.
	InStockFilterHide InStockFilterMode = "hide"
	// InStockFilterOn shows the filter, on until the shopper turns it off.
	InStockFilterOn InStockFilterMode = "on"
)

// ResolveInStockFilter reads a stored mode: anything but hide or on is show.
func ResolveInStockFilter(stored string) InStockFilterMode {
	switch m := InStockFilterMode(stored); m {
	case InStockFilterHide, InStockFilterOn:
		return m
	}
	return InStockFilterShow
}

// ValidateInStockFilter refuses an unknown mode.
func ValidateInStockFilter(m InStockFilterMode) error {
	switch m {
	case InStockFilterShow, InStockFilterHide, InStockFilterOn:
		return nil
	}
	return fmt.Errorf(`in stock filter must be "show", "hide" or "on"`)
}
