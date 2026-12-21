package catalog

import "context"

// VariantRepository defines persistence operations for variants.
type VariantRepository interface {
	// FindByID returns a variant by its ID.
	// Returns a nil variant and no error when the variant does not exist.
	FindByID(ctx context.Context, id string) (*Variant, error)

	// FindBySKU returns a variant by its SKU.
	// Returns a nil variant and no error when no variant matches the SKU.
	FindBySKU(ctx context.Context, sku string) (*Variant, error)

	// FindBySKUs returns variants keyed by SKU for the given SKUs.
	// Missing SKUs are omitted; empty skus returns an empty map and no error.
	FindBySKUs(ctx context.Context, skus []string) (map[string]*Variant, error)

	// ListByProductID returns variants for the given product.
	// offset must be >= 0, limit must be > 0. The implementation may cap limit.
	ListByProductID(ctx context.Context, productID string, offset, limit int) ([]Variant, error)

	// ListByProductIDs returns variants grouped by product ID, ordered by created_at asc
	// within each product. Empty productIDs returns nil and no error. limitPerProduct
	// must be > 0; implementations may cap it.
	ListByProductIDs(ctx context.Context, productIDs []string, limitPerProduct int) (map[string][]Variant, error)

	// Create persists a new variant.
	Create(ctx context.Context, v *Variant) error

	// Update persists changes to an existing variant.
	Update(ctx context.Context, v *Variant) error
}

// ProductSKUs is the first SKUs of one product's variants, in variant order
// (created_at, then id), and how many variants it has in all (PR-1958).
type ProductSKUs struct {
	SKUs  []string
	Count int
}

// VariantSKUReader reads list-sized SKU summaries for many products at once.
type VariantSKUReader interface {
	// ListSKUsByProductIDs returns, per product ID with at least one
	// variant, up to limitPerProduct SKUs and the full variant count.
	// Products without variants are absent. Empty productIDs returns nil and
	// no error. limitPerProduct must be > 0; implementations may cap it.
	ListSKUsByProductIDs(ctx context.Context, productIDs []string, limitPerProduct int) (map[string]ProductSKUs, error)
}
