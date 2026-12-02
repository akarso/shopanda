package catalog

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// RequiredComponentTypes returns the product type of each required component
// of bundleProductID. The slice is non-nil when the list was loaded, including
// when the bundle has no required components. Optional components are omitted.
// A missing required component product, an inactive one, a non-leaf type,
// or an optional component with no required component is a validation
// error when that optional product is missing or downloadable.
// Inactive rows are loaded on purpose so the error names the inactive
// product instead of reporting it missing. That inactive error still applies
// when the caller has included inactive products for another lookup.
func RequiredComponentTypes(
	ctx context.Context,
	products catalog.ProductRepository,
	components catalog.BundleComponentRepository,
	bundleProductID string,
) ([]catalog.Type, error) {
	if products == nil || components == nil {
		return nil, apperror.Validation("bundle tax class requires products and components")
	}
	bundleProductID = strings.TrimSpace(bundleProductID)
	if bundleProductID == "" {
		return nil, apperror.Validation("bundle tax class requires a product id")
	}
	rows, err := components.ListByBundleID(ctx, bundleProductID)
	if err != nil {
		return nil, fmt.Errorf("bundle %s tax class: %w", bundleProductID, err)
	}
	return RequiredComponentTypesFromRows(ctx, products, bundleProductID, rows)
}

// RequiredComponentTypesFromRows is RequiredComponentTypes for component rows
// the caller already loaded. rows nil is an empty loaded list, not a missing
// list: the returned slice is non-nil. An unexploded kit with no required
// component is a validation error when an optional product is missing or
// downloadable.
// A component that is not active is a validation error even when ctx includes
// inactive products; the inactive row is loaded so the error can name it.
func RequiredComponentTypesFromRows(
	ctx context.Context,
	products catalog.ProductRepository,
	bundleProductID string,
	rows []catalog.BundleComponent,
) ([]catalog.Type, error) {
	if products == nil {
		return nil, apperror.Validation("bundle tax class requires products and components")
	}
	byID, err := BundleComponentProducts(ctx, products, rows)
	if err != nil {
		return nil, fmt.Errorf("bundle %s tax class: %w", bundleProductID, err)
	}
	return RequiredComponentTypesFromProducts(bundleProductID, rows, byID)
}

// RequiredComponentTypesFromProducts is RequiredComponentTypes for component
// rows and products the caller already loaded. byID nil is treated as no
// products found. Leaf types match Type.IsBundleComponentLeafType, the same
// set BundleTaxClass accepts.
func RequiredComponentTypesFromProducts(
	bundleProductID string,
	rows []catalog.BundleComponent,
	byID map[string]*catalog.Product,
) ([]catalog.Type, error) {
	bundleProductID = strings.TrimSpace(bundleProductID)
	if bundleProductID == "" {
		return nil, apperror.Validation("bundle tax class requires a product id")
	}
	ids := requiredComponentIDs(rows)
	if len(ids) == 0 {
		if err := rejectOptionalWithoutRequired(bundleProductID, rows, byID); err != nil {
			return nil, err
		}
		return []catalog.Type{}, nil
	}
	types := make([]catalog.Type, 0, len(ids))
	for _, id := range ids {
		p := byID[id]
		if p == nil {
			return nil, apperror.Validation(fmt.Sprintf(
				"bundle %s tax class: component %s was not found", bundleProductID, id,
			))
		}
		if p.Status != catalog.StatusActive {
			return nil, apperror.Validation(fmt.Sprintf(
				"bundle %s tax class: component %s is not active", bundleProductID, id,
			))
		}
		if !p.Type.IsBundleComponentLeafType() {
			return nil, apperror.Wrap(apperror.CodeValidation, fmt.Sprintf(
				"bundle %s tax class: component %s type %q is not a leaf", bundleProductID, id, p.Type,
			), catalog.ErrBundleTaxTypeNotLeaf)
		}
		types = append(types, p.Type)
	}
	return types, nil
}

func rejectOptionalWithoutRequired(bundleProductID string, rows []catalog.BundleComponent, byID map[string]*catalog.Product) error {
	for _, row := range rows {
		if row.Required {
			continue
		}
		id := strings.TrimSpace(row.ComponentProductID)
		p := byID[id]
		if p == nil {
			return apperror.Validation(fmt.Sprintf(
				"bundle %s tax class: component %s was not found", bundleProductID, id,
			))
		}
		if p.Type == catalog.TypeDownloadable {
			return apperror.Validation(fmt.Sprintf(
				"bundle %s tax class: optional downloadable %s with no required component", bundleProductID, id,
			))
		}
	}
	return nil
}
