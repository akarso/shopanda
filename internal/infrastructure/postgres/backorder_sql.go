package postgres

import (
	"fmt"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

// variantSellableSQL is true when a variant of product productIDExpr with
// stock quantity qtyExpr can sell at least one unit (PR-1982): quantity
// above zero, or the product's backorder rule allows it and the quantity is
// still above the backorder floor. The product's own rule
// (product_stock_settings.backorders) wins over the shop setting
// (config inventory.backorders); missing both refuses. Keep it in line with
// inventory.ResolveBackorderPolicy and BackorderPolicy.Sellable.
func variantSellableSQL(productIDExpr, qtyExpr string) string {
	return fmt.Sprintf(`(%[2]s > 0 OR EXISTS (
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
		-inventory.UnlimitedBackorderFloor)
}
