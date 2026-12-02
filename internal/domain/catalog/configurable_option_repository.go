package catalog

import "context"

// ConfigurableOptionRepository persists shopper-facing choices for a
// configurable product. Rows do not select a variant and do not change
// price or stock.
//
// Codes are the stable key. Replace drops the previous rows, so option and
// value UUIDs must not be used as foreign keys.
//
// Transaction binding is not part of this port. WithTx is implemented on the
// postgres adapter only and is used by ConfigurableOptionService.Replace and
// the admin type-change guard. The postgres Replace refuses to run unless
// that adapter is already bound to a transaction.
type ConfigurableOptionRepository interface {
	// ListByProductID returns options for productID ordered by position,
	// each with its values ordered by position. The slice is non-nil when
	// the query succeeds.
	ListByProductID(ctx context.Context, productID string) ([]ConfigurableOption, error)

	// CountByProductID returns how many option rows belong to the product.
	CountByProductID(ctx context.Context, productID string) (int, error)

	// Replace deletes the product's options and inserts the given set.
	// An empty set clears the product. The caller supplies ids and positions.
	// The postgres adapter must already be bound with WithTx. An unbound call
	// returns an error and does not write.
	Replace(ctx context.Context, productID string, options []ConfigurableOption) error
}
