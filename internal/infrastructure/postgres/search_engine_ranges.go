package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/search"
)

const numericAttributePattern = `^-?[0-9]+(\.[0-9]+)?$`

type compiledProductFilter struct {
	joinClause  string
	whereClause string
	args        []interface{}
	hasText     bool
	tsQueryRef  string
}

// compileProductFilter builds the product FROM/WHERE used by Search.
// skipPrice omits the price bound so a price slider can keep the full span.
// skipRange omits one attribute range so that attribute's slider can do the same.
func compileProductFilter(query search.SearchQuery, skipPrice bool, skipRange string) compiledProductFilter {
	args := []interface{}{}
	argN := 0
	nextArg := func(v interface{}) string {
		argN++
		args = append(args, v)
		return fmt.Sprintf("$%d", argN)
	}

	wheres := []string{"p.status = 'active'", "p.search_vector IS NOT NULL"}
	joins := []string{}
	hasText := strings.TrimSpace(query.Text) != ""
	var tsQueryRef string
	if hasText {
		textArg := nextArg(query.Text)
		tsQueryRef = fmt.Sprintf("plainto_tsquery('english', %s)", textArg)
		wheres = append(wheres, fmt.Sprintf("p.search_vector @@ %s", tsQueryRef))
	}
	appendSharedProductFilters(query.Filters, nextArg, &joins, &wheres)
	// PR-1983b: the same live rule as the in_stock column of the results.
	if search.FilterBoolTrue(query.Filters[search.FilterInStock]) {
		wheres = append(wheres, searchInStockSQL("p"))
	}
	if !skipPrice {
		appendPriceFilter(query.Filters, nextArg, &joins, &wheres)
	}
	appendAttributeRangeFilters(query.Filters, nextArg, &wheres, skipRange)
	return compiledProductFilter{
		joinClause:  strings.Join(joins, " "),
		whereClause: strings.Join(wheres, " AND "),
		args:        args,
		hasText:     hasText,
		tsQueryRef:  tsQueryRef,
	}
}

func appendPriceFilter(filters map[string]interface{}, nextArg func(interface{}) string, joins, wheres *[]string) {
	if filters == nil {
		return
	}
	priceFilter, ok := filters["price"]
	if !ok {
		return
	}
	priceMap, ok := priceFilter.(map[string]interface{})
	if !ok {
		return
	}
	priceConds := []string{}
	if gt, ok := toInt64(priceMap["gt"]); ok {
		priceConds = append(priceConds, fmt.Sprintf("pr.amount > %s", nextArg(gt)))
	}
	if gte, ok := toInt64(priceMap["gte"]); ok {
		priceConds = append(priceConds, fmt.Sprintf("pr.amount >= %s", nextArg(gte)))
	}
	if lt, ok := toInt64(priceMap["lt"]); ok {
		priceConds = append(priceConds, fmt.Sprintf("pr.amount < %s", nextArg(lt)))
	}
	if lte, ok := toInt64(priceMap["lte"]); ok {
		priceConds = append(priceConds, fmt.Sprintf("pr.amount <= %s", nextArg(lte)))
	}
	if len(priceConds) == 0 {
		return
	}
	*joins = append(*joins, "INNER JOIN variants v ON v.product_id = p.id")
	*joins = append(*joins, "INNER JOIN prices pr ON pr.variant_id = v.id")
	*wheres = append(*wheres, priceConds...)
}

func appendAttributeRangeFilters(filters map[string]interface{}, nextArg func(interface{}) string, wheres *[]string, skipCode string) {
	if filters == nil {
		return
	}
	raw, ok := filters["ranges"]
	if !ok {
		return
	}
	ranges, ok := raw.(map[string]interface{})
	if !ok {
		return
	}
	codes := make([]string, 0, len(ranges))
	for code := range ranges {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		if code == skipCode || !search.AttributeCodeValid(code) || search.ReservedFacetKey(code) {
			continue
		}
		bound, ok := ranges[code].(map[string]interface{})
		if !ok {
			continue
		}
		gte, hasGte := rangeBoundString(bound["gte"])
		lte, hasLte := rangeBoundString(bound["lte"])
		if !hasGte && !hasLte {
			continue
		}
		codeArg := nextArg(code)
		clause := fmt.Sprintf("p.attributes->>%s ~ '%s'", codeArg, numericAttributePattern)
		if hasGte {
			clause += fmt.Sprintf(" AND (p.attributes->>%s)::numeric >= %s::numeric", codeArg, nextArg(gte))
		}
		if hasLte {
			clause += fmt.Sprintf(" AND (p.attributes->>%s)::numeric <= %s::numeric", codeArg, nextArg(lte))
		}
		*wheres = append(*wheres, clause)
	}
}

func rangeBoundString(raw interface{}) (string, bool) {
	switch v := raw.(type) {
	case string:
		v = strings.TrimSpace(v)
		if v == "" {
			return "", false
		}
		return v, true
	default:
		return "", false
	}
}

func (e *SearchEngine) fillRangeStats(ctx context.Context, query search.SearchQuery, result *search.SearchResult) error {
	priceFilter := compileProductFilter(query, true, "")
	minAmount, maxAmount, ok, err := e.queryPriceSpan(ctx, priceFilter, query.StoreID, query.Currency)
	if err != nil {
		return err
	}
	if ok {
		result.HasPriceRange = true
		result.PriceMin = minAmount
		result.PriceMax = maxAmount
	}
	if len(query.RangeAttributes) == 0 {
		return nil
	}
	spans := make(map[string]search.AttributeRange, len(query.RangeAttributes))
	for _, code := range query.RangeAttributes {
		if !search.AttributeCodeValid(code) || search.ReservedFacetKey(code) {
			continue
		}
		compiled := compileProductFilter(query, false, code)
		minValue, maxValue, ok, err := e.queryAttributeSpan(ctx, compiled, code)
		if err != nil {
			return err
		}
		if !ok || minValue == "" || maxValue == "" {
			continue
		}
		spans[code] = search.AttributeRange{Min: minValue, Max: maxValue}
	}
	if len(spans) > 0 {
		result.AttributeRanges = spans
	}
	return nil
}

func (e *SearchEngine) queryPriceSpan(ctx context.Context, compiled compiledProductFilter, storeID, currency string) (int64, int64, bool, error) {
	args := append([]interface{}{}, compiled.args...)
	argN := len(args)
	next := func(v interface{}) string {
		argN++
		args = append(args, v)
		return fmt.Sprintf("$%d", argN)
	}
	extra := []string{}
	order := "p.id, pr.amount ASC"
	if currency != "" {
		extra = append(extra, fmt.Sprintf("pr.currency = %s", next(currency)))
	}
	if storeID != "" {
		storeArg := next(storeID)
		extra = append(extra, fmt.Sprintf("(pr.store_id = %s OR pr.store_id = '')", storeArg))
		order = fmt.Sprintf("p.id, CASE WHEN pr.store_id = %s THEN 0 WHEN pr.store_id = '' THEN 1 ELSE 2 END, pr.amount ASC", storeArg)
	}
	where := compiled.whereClause
	if len(extra) > 0 {
		where += " AND " + strings.Join(extra, " AND ")
	}
	q := fmt.Sprintf(
		`SELECT MIN(amount), MAX(amount) FROM (
			SELECT DISTINCT ON (p.id) pr.amount AS amount
			FROM products p %s
			INNER JOIN variants v ON v.product_id = p.id
			INNER JOIN prices pr ON pr.variant_id = v.id
			WHERE %s
			ORDER BY %s
		) price_span`,
		compiled.joinClause, where, order)
	var minAmount, maxAmount sql.NullInt64
	if err := e.db.QueryRowContext(ctx, q, args...).Scan(&minAmount, &maxAmount); err != nil {
		return 0, 0, false, fmt.Errorf("search_engine: price span: %w", err)
	}
	if !minAmount.Valid || !maxAmount.Valid {
		return 0, 0, false, nil
	}
	return minAmount.Int64, maxAmount.Int64, true, nil
}

func (e *SearchEngine) queryAttributeSpan(ctx context.Context, compiled compiledProductFilter, code string) (string, string, bool, error) {
	args := append([]interface{}{}, compiled.args...)
	args = append(args, code)
	codeArg := fmt.Sprintf("$%d", len(args))
	q := fmt.Sprintf(
		`SELECT MIN(n)::text, MAX(n)::text FROM (
			SELECT (p.attributes->>%s)::numeric AS n
			FROM products p %s
			WHERE %s
			  AND p.attributes->>%s ~ '%s'
		) attribute_span`,
		codeArg, compiled.joinClause, compiled.whereClause, codeArg, numericAttributePattern)
	var minValue, maxValue sql.NullString
	if err := e.db.QueryRowContext(ctx, q, args...).Scan(&minValue, &maxValue); err != nil {
		return "", "", false, fmt.Errorf("search_engine: attribute span %q: %w", code, err)
	}
	if !minValue.Valid || !maxValue.Valid {
		return "", "", false, nil
	}
	return trimDecimal(minValue.String), trimDecimal(maxValue.String), true, nil
}

func trimDecimal(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, ".") {
		return raw
	}
	raw = strings.TrimRight(raw, "0")
	raw = strings.TrimRight(raw, ".")
	if raw == "" || raw == "-" {
		return "0"
	}
	return raw
}
