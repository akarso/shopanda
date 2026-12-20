package postgres

import "fmt"

// searchPriceSQL is the product list price used by search: the cheapest
// price of any variant, store price first, then the global price (empty
// store_id). currencyExpr limits rows to one currency ("" = any currency).
// storeIDExpr names the preferred store ("" = no preference; a NULL value
// orders the same as no preference). No row → 0.
//
// Shared by the Postgres driver at query time (SearchEngine.Search) and by
// SearchProductSource at index time (Meilisearch documents, PR-1955).
func searchPriceSQL(productIDExpr, currencyExpr, storeIDExpr string) string {
	where := "v.product_id = " + productIDExpr
	if currencyExpr != "" {
		where += " AND pr.currency = " + currencyExpr
	}
	order := "CASE WHEN pr.store_id = '' THEN 0 ELSE 1 END"
	if storeIDExpr != "" {
		order = fmt.Sprintf("CASE WHEN pr.store_id = %s THEN 0 WHEN pr.store_id = '' THEN 1 ELSE 2 END", storeIDExpr)
	}
	return fmt.Sprintf(`COALESCE(
				(
					SELECT pr.amount
					FROM variants v
					INNER JOIN prices pr ON pr.variant_id = v.id
					WHERE %s
					ORDER BY %s, pr.amount ASC, pr.created_at ASC
					LIMIT 1
				),
				0
			)`, where, order)
}

// searchInStockSQL is the search in_stock flag for the product row alias
// (needs alias.id, alias.type, alias.stock_mode). Shared by the Postgres
// driver and SearchProductSource (PR-1955). A product whose stock is not
// tracked is in stock once it has a variant (PR-1982b).
func searchInStockSQL(alias string) string {
	return fmt.Sprintf(`CASE
				WHEN %[1]s.type = 'grouped' THEN FALSE
				WHEN %[1]s.type = 'bundle' AND %[1]s.stock_mode = 'dynamic' THEN
					%[2]s
				WHEN %[3]s THEN EXISTS(SELECT 1 FROM variants v WHERE v.product_id = %[1]s.id)
				ELSE EXISTS(
					-- stock.quantity is the sellable quantity: a reservation
					-- already lowered it (D4, PR-1951), so holds are not
					-- subtracted again.
					SELECT 1
					FROM variants v
					JOIN stock s ON s.variant_id = v.id
					WHERE v.product_id = %[1]s.id
					  AND s.quantity > 0
				)
			END`, alias, dynamicBundleQuantityPositiveSQL(alias+".id"), productUntrackedSQL(alias+".id"))
}
