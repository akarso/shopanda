package storefront

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
)

// ProductAttributeLister supplies catalog attribute definitions so product
// properties can use the merchant label instead of the storage code.
type ProductAttributeLister interface {
	ListAttributes(ctx context.Context, groupCode string) ([]catalog.Attribute, error)
}

// WithProductAttributes enables specification labels on the product page.
func (h *StorefrontHandler) WithProductAttributes(lister ProductAttributeLister) *StorefrontHandler {
	h.productAttrs = lister
	return h
}

// StorefrontProductProperty is one row in the product specification list.
type StorefrontProductProperty struct {
	Label string
	Value string
}

var storefrontHiddenProductAttrs = map[string]struct{}{
	"image_url":      {},
	"image_asset_id": {},
	"gallery_images": {},
	"image_size":     {},
}

// storefrontProductProperties turns product attributes into labeled rows.
// Image fields stay on the gallery. Unknown codes are shown with a readable label.
func storefrontProductProperties(tx storefrontText, attrs map[string]interface{}, defs []catalog.Attribute) []StorefrontProductProperty {
	if len(attrs) == 0 {
		return nil
	}
	labels := make(map[string]string, len(defs))
	selects := make(map[string]catalog.Attribute, len(defs))
	order := make([]string, 0, len(defs))
	for _, def := range defs {
		code := strings.TrimSpace(def.Code)
		if code == "" {
			continue
		}
		if _, skip := storefrontHiddenProductAttrs[code]; skip {
			continue
		}
		labels[code] = def.Label
		if def.Type == catalog.AttributeTypeSelect {
			selects[code] = def
		}
		order = append(order, code)
	}
	seen := map[string]struct{}{}
	out := make([]StorefrontProductProperty, 0, len(attrs))
	add := func(code string) {
		if _, skip := storefrontHiddenProductAttrs[code]; skip {
			return
		}
		if _, ok := seen[code]; ok {
			return
		}
		value, ok := storefrontPropertyValue(tx, attrs[code])
		if !ok {
			return
		}
		if def, isSelect := selects[code]; isSelect {
			value = def.OptionLabel(value, tx.language())
		}
		seen[code] = struct{}{}
		label := strings.TrimSpace(labels[code])
		if label == "" {
			label = storefrontHumanizeAttrCode(code)
		}
		out = append(out, StorefrontProductProperty{Label: label, Value: value})
	}
	for _, code := range order {
		if _, ok := attrs[code]; ok {
			add(code)
		}
	}
	rest := make([]string, 0, len(attrs))
	for code := range attrs {
		if _, ok := seen[code]; ok {
			continue
		}
		rest = append(rest, code)
	}
	sort.Strings(rest)
	for _, code := range rest {
		add(code)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func storefrontPropertyValue(tx storefrontText, v interface{}) (string, bool) {
	switch typed := v.(type) {
	case nil:
		return "", false
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return "", false
		}
		return text, true
	case bool:
		if typed {
			return tx.T("Yes"), true
		}
		return "No", true
	case float64:
		if typed == math.Trunc(typed) {
			return strconv.FormatInt(int64(typed), 10), true
		}
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	default:
		text := strings.TrimSpace(fmt.Sprint(typed))
		if text == "" || text == "<nil>" {
			return "", false
		}
		return text, true
	}
}

func storefrontHumanizeAttrCode(code string) string {
	parts := strings.Split(code, "_")
	words := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			continue
		}
		words = append(words, strings.ToUpper(part[:1])+part[1:])
	}
	return strings.Join(words, " ")
}

// withStorefrontProductWeight adds a h.T(r.Context(), "Weight") row when the product ships by
// weight and has a weight entered (PR-1992), in the store's weight unit and
// format locale: "1.25 kg", "1,25 kg", "1.5 lb", "8 oz" (PR-2213).
func withStorefrontProductWeight(tx storefrontText, f locale.Formatter, props []StorefrontProductProperty, p *catalog.Product) []StorefrontProductProperty {
	if p == nil || !p.ShipsByWeight() || p.WeightGrams == nil {
		return props
	}
	return append(props, StorefrontProductProperty{Label: tx.T("Weight"), Value: f.Weight(*p.WeightGrams)})
}
