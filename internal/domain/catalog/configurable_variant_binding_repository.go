package catalog

import "context"

// ConfigurableVariantBindingRepository persists which variant a full
// option combination sells. Transaction binding is not part of this port.
// WithTx is implemented on the postgres adapter only.
type ConfigurableVariantBindingRepository interface {
	// ListByProductID returns the product's bindings. The slice is non-nil
	// when the query succeeds. A row whose stored combination does not match
	// its values is an error.
	ListByProductID(ctx context.Context, productID string) ([]ConfigurableVariantBinding, error)

	// CountByProductID returns how many bindings belong to the product.
	CountByProductID(ctx context.Context, productID string) (int, error)

	// FindByProductIDAndCombinationKey returns the variant id for one
	// combination. A missing row returns an empty id and no error.
	FindByProductIDAndCombinationKey(ctx context.Context, productID, combinationKey string) (string, error)

	// Replace deletes the product's bindings and inserts the given set.
	// An empty set clears the product. The postgres adapter must already
	// be bound with WithTx.
	Replace(ctx context.Context, productID string, bindings []ConfigurableVariantBinding) error
}
