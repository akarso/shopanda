package storefront

import (
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/search"
)

const (
	storefrontRangeMinPrefix = "range_min_"
	storefrontRangeMaxPrefix = "range_max_"
)

type storefrontRangeBound struct {
	Min string
	Max string
}

func storefrontRangeMinKey(code string) string { return storefrontRangeMinPrefix + code }
func storefrontRangeMaxKey(code string) string { return storefrontRangeMaxPrefix + code }

func storefrontPriceFilter(params storefrontListingParams) map[string]interface{} {
	price := map[string]interface{}{}
	if params.PriceMinSet {
		price["gte"] = params.PriceMinMinor
	}
	if params.PriceMaxSet {
		price["lte"] = params.PriceMaxMinor
	}
	return price
}

func storefrontNumberAttributeCodes(attrs []catalog.Attribute) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0)
	for _, attr := range attrs {
		if attr.Type != catalog.AttributeTypeNumber || !storefrontAttributeCodeValid(attr.Code) {
			continue
		}
		if _, ok := seen[attr.Code]; ok {
			continue
		}
		seen[attr.Code] = struct{}{}
		out = append(out, attr.Code)
	}
	sort.Strings(out)
	return out
}

func storefrontRangeFilters(params storefrontListingParams, attrs []catalog.Attribute, allowed map[string]struct{}) map[string]interface{} {
	types := make(map[string]catalog.AttributeType, len(attrs))
	for _, attr := range attrs {
		types[attr.Code] = attr.Type
	}
	out := map[string]interface{}{}
	for code, bound := range params.RangeFilters {
		if _, ok := allowed[code]; !ok || types[code] != catalog.AttributeTypeNumber {
			continue
		}
		entry := map[string]interface{}{}
		if bound.Min != "" {
			entry["gte"] = bound.Min
		}
		if bound.Max != "" {
			entry["lte"] = bound.Max
		}
		if len(entry) > 0 {
			out[code] = entry
		}
	}
	return out
}

func parseStorefrontRangeFilters(q url.Values) map[string]storefrontRangeBound {
	type acc struct {
		min    string
		max    string
		hasMin bool
		hasMax bool
	}
	found := map[string]*acc{}
	for key, values := range q {
		if len(values) == 0 {
			continue
		}
		var code string
		isMin := false
		switch {
		case strings.HasPrefix(key, storefrontRangeMinPrefix):
			code = strings.TrimPrefix(key, storefrontRangeMinPrefix)
			isMin = true
		case strings.HasPrefix(key, storefrontRangeMaxPrefix):
			code = strings.TrimPrefix(key, storefrontRangeMaxPrefix)
		default:
			continue
		}
		if !storefrontAttributeCodeValid(code) {
			continue
		}
		raw := strings.TrimSpace(values[0])
		if !storefrontDecimalString(raw) {
			continue
		}
		item := found[code]
		if item == nil {
			item = &acc{}
			found[code] = item
		}
		if isMin {
			item.min = raw
			item.hasMin = true
		} else {
			item.max = raw
			item.hasMax = true
		}
	}
	if len(found) == 0 {
		return nil
	}
	out := make(map[string]storefrontRangeBound, len(found))
	for code, item := range found {
		if item.hasMin && item.hasMax && decimalLess(item.max, item.min) {
			item.min, item.max = item.max, item.min
		}
		bound := storefrontRangeBound{}
		if item.hasMin {
			bound.Min = item.min
		}
		if item.hasMax {
			bound.Max = item.max
		}
		out[code] = bound
	}
	return out
}

func storefrontPriceFilterGroup(tx storefrontText, r *http.Request, params storefrontListingParams, result search.SearchResult, currency string) *StorefrontFilterGroup {
	if !result.HasPriceRange || result.PriceMin >= result.PriceMax {
		return nil
	}
	boundMin := locale.MajorUnits(result.PriceMin, currency)
	boundMax := locale.MajorUnits(result.PriceMax, currency)
	valueMin := boundMin
	valueMax := boundMax
	if params.PriceMinSet {
		valueMin = locale.MajorUnits(params.PriceMinMinor, currency)
	}
	if params.PriceMaxSet {
		valueMax = locale.MajorUnits(params.PriceMaxMinor, currency)
	}
	valueMin = clampDecimal(valueMin, boundMin, boundMax)
	valueMax = clampDecimal(valueMax, boundMin, boundMax)
	name := tx.T("Price")
	if currency != "" {
		name = "Price · " + currency
	}
	omit := map[string]struct{}{"price_min": {}, "price_max": {}}
	return &StorefrontFilterGroup{
		Name: name,
		Range: &StorefrontFilterRange{
			Action:   r.URL.Path,
			MinName:  "price_min",
			MaxName:  "price_max",
			MinLabel: tx.T("Minimum price"),
			MaxLabel: tx.T("Maximum price"),
			BoundMin: boundMin,
			BoundMax: boundMax,
			ValueMin: valueMin,
			ValueMax: valueMax,
			Step:     locale.MajorUnits(1, currency), // one minor unit: 0.01, 1 (JPY), 0.001 (KWD)
			Active:   params.PriceMinSet || params.PriceMaxSet,
			ClearURL: storefrontURL(r, params, map[string]string{"price_min": "", "price_max": "", "page": "1"}),
			Fields:   storefrontFilterFields(params, omit),
		},
	}
}

func storefrontNumberRangeGroup(r *http.Request, params storefrontListingParams, attr catalog.Attribute, spans map[string]search.AttributeRange) (StorefrontFilterGroup, bool) {
	if attr.Type != catalog.AttributeTypeNumber {
		return StorefrontFilterGroup{}, false
	}
	span, ok := spans[attr.Code]
	if !ok || span.Min == "" || span.Max == "" || span.Min == span.Max {
		return StorefrontFilterGroup{}, false
	}
	selected := params.RangeFilters[attr.Code]
	valueMin := span.Min
	valueMax := span.Max
	if selected.Min != "" {
		valueMin = selected.Min
	}
	if selected.Max != "" {
		valueMax = selected.Max
	}
	valueMin = clampDecimal(valueMin, span.Min, span.Max)
	valueMax = clampDecimal(valueMax, span.Min, span.Max)
	minKey := storefrontRangeMinKey(attr.Code)
	maxKey := storefrontRangeMaxKey(attr.Code)
	label := attr.Label
	if strings.TrimSpace(label) == "" {
		label = attr.Code
	}
	return StorefrontFilterGroup{
		Name: label,
		Range: &StorefrontFilterRange{
			Action:   r.URL.Path,
			MinName:  minKey,
			MaxName:  maxKey,
			MinLabel: "Minimum " + label,
			MaxLabel: "Maximum " + label,
			BoundMin: span.Min,
			BoundMax: span.Max,
			ValueMin: valueMin,
			ValueMax: valueMax,
			Step:     rangeStep(span.Min, span.Max),
			Active:   selected.Min != "" || selected.Max != "",
			ClearURL: storefrontURL(r, params, map[string]string{minKey: "", maxKey: "", "page": "1"}),
			Fields:   storefrontFilterFields(params, map[string]struct{}{minKey: {}, maxKey: {}}),
		},
	}, true
}

func storefrontFilterFields(params storefrontListingParams, omit map[string]struct{}) []StorefrontFilterField {
	fields := []StorefrontFilterField{
		{Name: "page", Value: "1"},
		{Name: "per_page", Value: strconv.Itoa(params.PerPage)},
		{Name: "sort", Value: params.Sort},
		{Name: "view", Value: params.View},
	}
	add := func(name, value string) {
		if value == "" {
			return
		}
		if _, skip := omit[name]; skip {
			return
		}
		fields = append(fields, StorefrontFilterField{Name: name, Value: value})
	}
	add("q", params.Query)
	add("category", params.CategoryID)
	add(storefrontInStockParam, inStockURLValue(params.InStockOnly, params.InStockDefaultOn))
	add("price_min", params.PriceMin)
	add("price_max", params.PriceMax)
	codes := make([]string, 0, len(params.AttributeFilters))
	for code := range params.AttributeFilters {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		add(storefrontAttributeQueryPrefix+code, params.AttributeFilters[code])
	}
	rangeCodes := make([]string, 0, len(params.RangeFilters))
	for code := range params.RangeFilters {
		rangeCodes = append(rangeCodes, code)
	}
	sort.Strings(rangeCodes)
	for _, code := range rangeCodes {
		bound := params.RangeFilters[code]
		add(storefrontRangeMinKey(code), bound.Min)
		add(storefrontRangeMaxKey(code), bound.Max)
	}
	return fields
}

// parseStorefrontMajorUnits parses a machine major amount ("12.5") with at
// most exp decimals into minor units; raw is returned trimmed.
func parseStorefrontMajorUnits(raw string, exp int) (int64, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "-") {
		return 0, "", false
	}
	parts := strings.Split(raw, ".")
	if len(parts) > 2 || parts[0] == "" && len(parts) == 1 {
		return 0, "", false
	}
	whole := parts[0]
	if whole == "" {
		whole = "0"
	}
	if !digitsOnly(whole) {
		return 0, "", false
	}
	frac := ""
	if len(parts) == 2 {
		if len(parts[1]) > exp || !digitsOnly(parts[1]) {
			return 0, "", false
		}
		frac = parts[1]
	}
	for len(frac) < exp {
		frac += "0"
	}
	major, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, "", false
	}
	scale := int64(1)
	for i := 0; i < exp; i++ {
		scale *= 10
	}
	var fraction int64
	if frac != "" {
		if fraction, err = strconv.ParseInt(frac, 10, 64); err != nil {
			return 0, "", false
		}
	}
	if major > (math.MaxInt64-fraction)/scale {
		return 0, "", false
	}
	return major*scale + fraction, raw, true
}

func storefrontDecimalString(raw string) bool {
	if raw == "" || strings.HasPrefix(raw, "+") {
		return false
	}
	body := raw
	if strings.HasPrefix(body, "-") {
		body = body[1:]
	}
	parts := strings.Split(body, ".")
	if len(parts) > 2 || body == "" || parts[0] == "" {
		return false
	}
	if !digitsOnly(parts[0]) {
		return false
	}
	return len(parts) == 1 || (parts[1] != "" && digitsOnly(parts[1]))
}

func digitsOnly(raw string) bool {
	if raw == "" {
		return false
	}
	for _, r := range raw {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func decimalLess(a, b string) bool {
	af, aok := strconv.ParseFloat(a, 64)
	bf, bok := strconv.ParseFloat(b, 64)
	return aok == nil && bok == nil && af < bf
}

func clampDecimal(value, lo, hi string) string {
	vf, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return lo
	}
	if lf, err := strconv.ParseFloat(lo, 64); err == nil && vf < lf {
		return lo
	}
	if hf, err := strconv.ParseFloat(hi, 64); err == nil && vf > hf {
		return hi
	}
	return value
}

func rangeStep(minValue, maxValue string) string {
	if storefrontWholeNumber(minValue) && storefrontWholeNumber(maxValue) {
		return "1"
	}
	return "any"
}

func storefrontWholeNumber(raw string) bool {
	if !storefrontDecimalString(raw) {
		return false
	}
	f, err := strconv.ParseFloat(raw, 64)
	return err == nil && f == math.Trunc(f)
}
