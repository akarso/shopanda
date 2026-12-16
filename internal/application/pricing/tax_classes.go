package pricing

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// LineTaxClass is one cart/checkout line used by EnsureTaxClasses.
type LineTaxClass struct {
	VariantID   string
	ProductType catalog.Type
	// RequiredComponentTypes is the type of each required component of a
	// bundle. Nil means that list was not loaded. An empty non-nil slice
	// means there are no required components. Ignored for every non-bundle.
	// Order creation may still replace the parent with leaf lines. That
	// split is not a class input, and the leaves are not taxed again.
	RequiredComponentTypes []catalog.Type
	// ProductTaxClass is the product's own class (PR-1913e); "" = the type
	// rule with the store default. When set it wins over both, bundles
	// included.
	ProductTaxClass string
}

// EnsureTaxClasses normalizes Meta["tax_classes"] (variantID → class) for
// cart recalculate and checkout ValidateCartStep.
//
// Existing keys are preserved (hooks / explicit overrides). Missing keys are
// filled from catalog.LineTaxClassCode. A bundle, exploded or not, uses
// RequiredComponentTypes; a nil list is a validation error and is not
// guessed as standard. An empty non-nil slice is standard.
// BundleTaxClass does not see optional rows, so a kit with no required
// component and a missing or downloadable optional product is refused by
// the component loader before this function runs. A caller that passes an
// empty slice skips that refuse. Empty-string overrides and unknown class
// codes are rejected. map[string]interface{} with string values is coerced;
// any other type is an error.
func EnsureTaxClasses(meta map[string]interface{}, lines []LineTaxClass) error {
	return EnsureTaxClassesWithDefault(meta, lines, tax.TaxClassStandard)
}

// EnsureTaxClassesWithDefault is EnsureTaxClasses with the store's default
// class (tax.DefaultClass): a line whose type gives "standard" (nothing more
// specific applies) gets defaultClass instead. Digital lines and explicit
// overrides are unchanged. A line whose product sets its own class
// (LineTaxClass.ProductTaxClass, PR-1913e) gets that class. defaultClass
// must be a known class.
func EnsureTaxClassesWithDefault(meta map[string]interface{}, lines []LineTaxClass, defaultClass string) error {
	if !tax.IsKnownClass(defaultClass) {
		return apperror.Validation(fmt.Sprintf("tax_classes: unknown default class %q", defaultClass))
	}
	if meta == nil {
		return apperror.Validation("tax_classes: meta must not be nil")
	}
	classes, err := coerceTaxClasses(meta["tax_classes"])
	if err != nil {
		return err
	}
	if classes == nil {
		classes = make(map[string]string, len(lines))
	}
	for vid, class := range classes {
		if class == "" {
			return apperror.Validation(fmt.Sprintf(
				"tax_classes: empty class for variant %q is not a valid override", vid,
			))
		}
		if !tax.IsKnownClass(class) {
			return apperror.Validation(fmt.Sprintf(
				"tax_classes: unknown class %q for variant %q", class, vid,
			))
		}
	}
	for _, line := range lines {
		if line.VariantID == "" {
			continue
		}
		if _, ok := classes[line.VariantID]; ok {
			continue
		}
		if line.ProductTaxClass != "" {
			if !tax.IsKnownClass(line.ProductTaxClass) {
				return apperror.Validation(fmt.Sprintf(
					"tax_classes: unknown product class %q for variant %q", line.ProductTaxClass, line.VariantID,
				))
			}
			classes[line.VariantID] = line.ProductTaxClass
			continue
		}
		class, err := catalog.LineTaxClassCode(line.ProductType, line.RequiredComponentTypes)
		if err != nil {
			return apperror.Wrap(apperror.CodeValidation, fmt.Sprintf(
				"tax_classes: variant %q: %s", line.VariantID, err.Error(),
			), err)
		}
		if class == tax.TaxClassStandard {
			class = defaultClass
		}
		classes[line.VariantID] = class
	}
	meta["tax_classes"] = classes
	return nil
}

// StoreDefaultTaxClass reads the default tax class of the request's store
// (store.FromContext; shop-wide when there is none). Nil cfg is standard.
func StoreDefaultTaxClass(ctx context.Context, cfg tax.ConfigGetter) (string, error) {
	storeID := ""
	if st := store.FromContext(ctx); st != nil {
		storeID = st.ID
	}
	return tax.DefaultClass(ctx, cfg, storeID)
}

// TaxClassesFromMeta returns the coerced tax_classes map when present and
// well-typed, or nil when absent / unreadable. Callers use this to skip
// catalog lookups for variants that already have an override; validation
// still happens in EnsureTaxClasses.
func TaxClassesFromMeta(meta map[string]interface{}) map[string]string {
	if meta == nil {
		return nil
	}
	classes, err := coerceTaxClasses(meta["tax_classes"])
	if err != nil || classes == nil {
		return nil
	}
	return classes
}

func coerceTaxClasses(raw interface{}) (map[string]string, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case map[string]string:
		out := make(map[string]string, len(v))
		for k, val := range v {
			out[k] = val
		}
		return out, nil
	case map[string]interface{}:
		out := make(map[string]string, len(v))
		for k, val := range v {
			s, ok := val.(string)
			if !ok {
				return nil, apperror.Validation(fmt.Sprintf(
					"tax_classes: value for variant %q must be a string, got %T", k, val,
				))
			}
			out[k] = s
		}
		return out, nil
	default:
		return nil, apperror.Validation(fmt.Sprintf(
			"tax_classes: must be map[string]string, got %T", raw,
		))
	}
}
