package catalog

import (
	"errors"
	"fmt"
	"strings"
)

// TaxClassCode returns the tax class string used for rate-table lookup for a
// product type that is decided from the type alone.
//
//	downloadable → "digital"
//	virtual      → "standard" (ESS / electronically supplied virtual needs a
//	               future opt-in; do not force digital without merchant choice)
//	all others   → "standard"
//
// A bundle is not decided here. Cart and checkout call LineTaxClassCode
// with the required component types. Grouped and configurable parents stay
// on this function and return "standard".
//
// Uses string literals rather than importing domain/tax so catalog stays free
// of a tax dependency (and avoids import cycles with application wiring).
func TaxClassCode(t Type) string {
	switch t {
	case TypeDownloadable:
		return "digital"
	default:
		return "standard"
	}
}

// ErrBundleTaxTypesMissing means a bundle was classified without its
// required-component types. That includes a parent order creation will
// later replace with leaf lines. Callers must not guess standard.
var ErrBundleTaxTypesMissing = errors.New("bundle tax class requires the required-component types")

// ErrBundleTaxTypeNotLeaf means a required component is not a simple, virtual,
// or downloadable product. A nested bundle is not expanded, and it is not
// treated as standard.
var ErrBundleTaxTypeNotLeaf = errors.New("bundle tax class: required component type is not a leaf")

// BundleTaxClass returns the class for a bundle, whether or not order
// creation later replaces the parent with leaf lines. required nil means
// the component list was not loaded. An empty non-nil slice means the
// bundle has no required components and stays "standard". The sell path
// refuses that empty list when an optional component is missing or
// downloadable, so this function is not the place that catches a kit of
// optional files or a dangling optional link. Every required type
// downloadable, and at least one, returns "digital". A required simple or
// virtual type returns "standard". Any other required type, including a
// child bundle, returns ErrBundleTaxTypeNotLeaf. Leaf types are
// Type.IsBundleComponentLeafType. Optional components are omitted by the
// caller and do not change a non-empty required list. The Required flag is
// therefore a tax-class input for the parent, not only a fulfillment flag.
func BundleTaxClass(required []Type) (string, error) {
	if required == nil {
		return "", ErrBundleTaxTypesMissing
	}
	if len(required) == 0 {
		return "standard", nil
	}
	otherLeaf := false
	for _, t := range required {
		if !t.IsBundleComponentLeafType() {
			return "", fmt.Errorf("%w: %s", ErrBundleTaxTypeNotLeaf, t)
		}
		if t != TypeDownloadable {
			otherLeaf = true
		}
	}
	if otherLeaf {
		return "standard", nil
	}
	return "digital", nil
}

// LineTaxClassCode returns the class for one priced line.
// A bundle uses BundleTaxClass. Tax is calculated on that parent total
// before order creation replaces an exploded parent with leaf lines. Those
// leaves are not taxed again. Callers must not short-circuit on
// product.ExplodeOrderLines.
// Grouped and configurable parents use TaxClassCode and stay "standard".
func LineTaxClassCode(t Type, required []Type) (string, error) {
	if t != TypeBundle {
		return TaxClassCode(t), nil
	}
	return BundleTaxClass(required)
}

// ProductTaxClasses are the classes a product may set as its own
// (PR-1913e). They match tax.KnownClasses; catalog keeps its own list to
// stay free of a tax dependency.
var ProductTaxClasses = []string{"standard", "reduced", "zero", "digital"}

// ErrInvalidProductTaxClass is a product tax class outside ProductTaxClasses.
var ErrInvalidProductTaxClass = errors.New("tax class must be empty (shop default) or one of standard, reduced, zero, digital")

// NormalizeProductTaxClass trims and lower-cases a product tax class. ""
// (use the type rule and the store default) is allowed.
func NormalizeProductTaxClass(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", nil
	}
	for _, c := range ProductTaxClasses {
		if s == c {
			return s, nil
		}
	}
	return "", ErrInvalidProductTaxClass
}
