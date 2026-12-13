package inventory

import "fmt"

// ConfigKeyZeroStockDisplay is the shop setting for showing a product with
// no stock (PR-1983): "hide", "out_of_stock" or "show_zero". Missing means
// out_of_stock (the behaviour before PR-1983).
const ConfigKeyZeroStockDisplay = "inventory.zero_stock_display"

// ZeroStockDisplay is how a product with no stock is shown. The empty value
// on a product follows the shop setting.
type ZeroStockDisplay string

const (
	ZeroStockInherit ZeroStockDisplay = ""
	// ZeroStockHide keeps the product out of listings, search and product
	// blocks. Its own page still opens and says "Out of stock".
	ZeroStockHide ZeroStockDisplay = "hide"
	// ZeroStockOutOfStock lists the product with an "Out of stock" label.
	ZeroStockOutOfStock ZeroStockDisplay = "out_of_stock"
	// ZeroStockShowZero lists the product with "0 in stock".
	ZeroStockShowZero ZeroStockDisplay = "show_zero"
)

// IsValid reports whether d is a known value (empty = inherit is valid).
func (d ZeroStockDisplay) IsValid() bool {
	switch d {
	case ZeroStockInherit, ZeroStockHide, ZeroStockOutOfStock, ZeroStockShowZero:
		return true
	}
	return false
}

// ValidateShopZeroStockDisplay rejects the empty value and unknown values.
func ValidateShopZeroStockDisplay(d ZeroStockDisplay) error {
	if d == ZeroStockInherit || !d.IsValid() {
		return fmt.Errorf("zero stock display must be %q, %q or %q", ZeroStockHide, ZeroStockOutOfStock, ZeroStockShowZero)
	}
	return nil
}

// ResolveZeroStockDisplay applies the product choice over the shop choice.
// An empty or unknown shop value is out_of_stock.
func ResolveZeroStockDisplay(shop ZeroStockDisplay, product ZeroStockDisplay) ZeroStockDisplay {
	if product != ZeroStockInherit && product.IsValid() {
		return product
	}
	if shop != ZeroStockInherit && shop.IsValid() {
		return shop
	}
	return ZeroStockOutOfStock
}

// HiddenAtZeroStock reports that a product with nothing to sell is left out
// of listings: the display is hide and backorders are not allowed (a
// product that allows backorders is never hidden).
func HiddenAtZeroStock(display ZeroStockDisplay, backorder BackorderPolicy) bool {
	return display == ZeroStockHide && !backorder.Allowed
}
