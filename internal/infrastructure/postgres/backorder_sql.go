package postgres

import (
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// variantSellableSQL is true when a variant of product productIDExpr with
// stock quantity qtyExpr can sell at least one unit (PR-1982): quantity
// above zero, or the product's backorder rule allows it and the quantity is
// still above the backorder floor, or the product's stock is not tracked
// (PR-1982b). The product's own rule
// (product_stock_settings.backorders) wins over the shop setting
// (config inventory.backorders); missing both refuses. Keep it in line with
// inventory.ResolveBackorderPolicy and BackorderPolicy.Sellable.
func variantSellableSQL(productIDExpr, qtyExpr string) string {
	return fmt.Sprintf(`(%[2]s > 0 OR %[7]s OR EXISTS (
					SELECT 1
					FROM (SELECT 1) one
					LEFT JOIN product_stock_settings pss ON pss.product_id = %[1]s
					WHERE COALESCE(
							pss.backorders,
							(SELECT c.value #>> '{}' FROM config c WHERE c.key = '%[3]s'),
							'%[4]s'
						) = '%[5]s'
						AND %[2]s > -COALESCE(pss.backorder_limit, %[6]d)
				))`,
		productIDExpr, qtyExpr,
		inventory.ConfigKeyBackorders,
		string(inventory.BackorderRefuse), string(inventory.BackorderAllow),
		-inventory.UnlimitedBackorderFloor,
		productUntrackedSQL(productIDExpr))
}

// variantStockUntrackedSQL is true when the stock rows of the product at
// alias (needs alias.id, alias.type, alias.stock_mode) are not counted
// (PR-1982b). Grouped products and dynamic-stock bundles have no stock of
// their own, so they are never untracked. The inventory grid and the
// dashboard low-stock count use it (PR-1982c).
func variantStockUntrackedSQL(alias string) string {
	return fmt.Sprintf(`(%[1]s.type <> 'grouped' AND NOT (%[1]s.type = 'bundle' AND %[1]s.stock_mode = 'dynamic') AND %[2]s)`,
		alias, productUntrackedSQL(alias+".id"))
}

// productUntrackedSQL is true when the stock of product productIDExpr is
// not counted (PR-1982b): product_stock_settings.track_stock, then the shop
// setting inventory.track_stock, then on. Keep it in line with
// inventory.ResolveTrackStock and StockRules.Shop (only "off" stops
// tracking).
func productUntrackedSQL(productIDExpr string) string {
	return fmt.Sprintf(`(COALESCE(
					(SELECT tss.track_stock FROM product_stock_settings tss WHERE tss.product_id = %[1]s),
					(SELECT c.value #>> '{}' FROM config c WHERE c.key = '%[2]s'),
					'%[3]s'
				) = '%[4]s')`,
		productIDExpr, inventory.ConfigKeyTrackStock, inventory.TrackStockOn, inventory.TrackStockOff)
}

// zeroStockHiddenSQL is true when the product at alias (needs alias.id,
// alias.type, alias.stock_mode) is left out of listings at zero stock
// (PR-1983): its zero stock display (product, then shop setting
// inventory.zero_stock_display, then out_of_stock) is "hide", it does not
// allow backorders (product, then shop), and search would show it out of
// stock. Grouped, virtual and downloadable products are never hidden: they
// are not sold from their own stock rows.
func zeroStockHiddenSQL(alias string) string {
	return fmt.Sprintf(`(%[1]s.type NOT IN ('grouped', 'virtual', 'downloadable')
		AND EXISTS (
			SELECT 1 FROM (SELECT 1) one
			LEFT JOIN product_stock_settings zss ON zss.product_id = %[1]s.id
			WHERE COALESCE(zss.zero_stock_display,
					(SELECT c.value #>> '{}' FROM config c WHERE c.key = '%[2]s'),
					'%[3]s') = '%[4]s'
			  AND COALESCE(zss.backorders,
					(SELECT c.value #>> '{}' FROM config c WHERE c.key = '%[5]s'),
					'%[6]s') <> '%[7]s'
		)
		AND NOT (%[8]s))`,
		alias,
		inventory.ConfigKeyZeroStockDisplay, inventory.ZeroStockOutOfStock, inventory.ZeroStockHide,
		inventory.ConfigKeyBackorders, inventory.BackorderRefuse, inventory.BackorderAllow,
		searchInStockSQL(alias))
}

// productStockFilterSQL is the WHERE term of a product list stock filter
// (PR-1983d) for the product row alias (needs alias.id, alias.type,
// alias.stock_mode). The states do not overlap: untracked first (the
// Inventory screen's rule), then search's in_stock, then backorder (a
// variant with own stock that variantSellableSQL still sells; a missing
// stock row counts as 0), else out. Grouped products match none: they
// have no stock of their own. An untracked product with a variant is in
// stock for search, so backorder needs no untracked check.
func productStockFilterSQL(alias string, f catalog.StockFilter) string {
	untracked := variantStockUntrackedSQL(alias)
	own := fmt.Sprintf(`%s.type <> 'grouped'`, alias)
	inStock := searchInStockSQL(alias)
	backorder := fmt.Sprintf(`(NOT (%[1]s.type = 'bundle' AND %[1]s.stock_mode = 'dynamic') AND EXISTS (
			SELECT 1 FROM variants bv
			LEFT JOIN stock bs ON bs.variant_id = bv.id
			WHERE bv.product_id = %[1]s.id AND %[2]s))`,
		alias, variantSellableSQL(alias+".id", "COALESCE(bs.quantity, 0)"))
	switch f {
	case catalog.StockFilterUntracked:
		return untracked
	case catalog.StockFilterInStock:
		return fmt.Sprintf(`(%s AND NOT %s AND %s)`, own, untracked, inStock)
	case catalog.StockFilterBackorder:
		return fmt.Sprintf(`(%s AND NOT %s AND %s)`, own, inStock, backorder)
	case catalog.StockFilterOut:
		return fmt.Sprintf(`(%s AND NOT %s AND NOT %s AND NOT %s)`, own, untracked, inStock, backorder)
	}
	return ""
}
