package postgres

import (
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/search"
)

func TestCompileProductFilter_PriceSpanKeepsAttributeRange(t *testing.T) {
	query := search.SearchQuery{
		Text: "lamp",
		Filters: map[string]interface{}{
			"price": map[string]interface{}{"gte": int64(1000), "lte": int64(5000)},
			"ranges": map[string]interface{}{
				"weight_g": map[string]interface{}{"gte": "100", "lte": "400"},
			},
		},
	}

	full := compileProductFilter(query, false, "")
	if !strings.Contains(full.whereClause, "pr.amount >=") || !strings.Contains(full.whereClause, "::numeric") {
		t.Fatalf("where = %s", full.whereClause)
	}
	if !containsArg(full.args, "weight_g") || !containsArg(full.args, int64(1000)) {
		t.Fatalf("args = %#v", full.args)
	}

	priceSpan := compileProductFilter(query, true, "")
	if strings.Contains(priceSpan.whereClause, "pr.amount") || strings.Contains(priceSpan.joinClause, "prices pr") {
		t.Fatalf("price span still bounds price: %s %s", priceSpan.joinClause, priceSpan.whereClause)
	}
	if !strings.Contains(priceSpan.whereClause, "::numeric") || !containsArg(priceSpan.args, "weight_g") {
		t.Fatalf("price span dropped the weight bound: %s %#v", priceSpan.whereClause, priceSpan.args)
	}

	weightSpan := compileProductFilter(query, false, "weight_g")
	if containsArg(weightSpan.args, "weight_g") || containsArg(weightSpan.args, "100") {
		t.Fatalf("weight span still filters weight: %#v", weightSpan.args)
	}
	if !strings.Contains(weightSpan.whereClause, "pr.amount >=") {
		t.Fatalf("weight span dropped the price bound: %s", weightSpan.whereClause)
	}
}

func TestTrimDecimal(t *testing.T) {
	if got := trimDecimal("10.50"); got != "10.5" {
		t.Fatalf("trimDecimal = %q", got)
	}
	if got := trimDecimal("217.0"); got != "217" {
		t.Fatalf("trimDecimal = %q", got)
	}
}

func containsArg(args []interface{}, want interface{}) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}
