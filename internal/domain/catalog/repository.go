package catalog

import "context"

// ListFilter controls paginated product listing. Empty Type means all types
// (PR-1051 admin ?type= filter; other callers leave Type unset).
// By default only StatusActive rows are returned; set IncludeNonActive or use
// WithOperatorProductReadScope on ctx for admin/export/import/seed (PR-1054 +
// PR-1056: include non-active and bypass axis gates). Prefer the operator
// helper over setting IncludeNonActive alone when callers also use AllowProduct.
type ListFilter struct {
	Type             Type
	Offset           int
	Limit            int
	IncludeNonActive bool
	// WeightMissing keeps products that ship by weight but cannot be weighed:
	// no product weight, and no variant or some variant without its own
	// weight (PR-2115). Same rule as CartWeight.
	WeightMissing bool
	// Search keeps products whose name, slug or a variant SKU contains the
	// text, case-insensitive (admin pickers, PR-2112). Empty = no filter.
	Search string
	// SKU keeps products with a variant whose SKU contains the text; Name
	// keeps products whose name contains it. Case-insensitive; empty = no
	// filter (grid picker column filters, PR-1918).
	SKU  string
	Name string
	// CategoryID keeps products assigned to that category; NotInCategoryID
	// keeps products not assigned to it (PR-1918). Empty = no filter.
	CategoryID      string
	NotInCategoryID string
	// Types keeps products of any listed type (the bundle and grouped
	// pickers pass the leaf types, PR-1947). Empty = no filter; combines
	// with Type like every other field.
	Types []Type
	// Stock keeps products in one stock state (PR-1983d, admin product
	// list). Empty = no filter.
	Stock StockFilter
}

// StockFilter is a product's stock state for the admin product list
// (PR-1983d). The names match the Inventory screen's statuses. Grouped
// products have no stock of their own and match none.
type StockFilter string

const (
	// StockFilterInStock: tracked, with something to sell now (search
	// in_stock: stock above zero, or a dynamic bundle that can be made).
	StockFilterInStock StockFilter = "in_stock"
	// StockFilterOut: tracked, nothing to sell, no backorders.
	StockFilterOut StockFilter = "out"
	// StockFilterBackorder: tracked, nothing in stock, but a variant still
	// sells on backorder.
	StockFilterBackorder StockFilter = "backorder"
	// StockFilterUntracked: stock not tracked (PR-1982b).
	StockFilterUntracked StockFilter = "untracked"
)

// InvalidStockFilterMessage is the error for an unknown StockFilter.
const InvalidStockFilterMessage = "stock must be one of in_stock, out, backorder, untracked"

// IsValid reports whether f is empty or a known state.
func (f StockFilter) IsValid() bool {
	switch f {
	case "", StockFilterInStock, StockFilterOut, StockFilterBackorder, StockFilterUntracked:
		return true
	}
	return false
}

// ProductCounter counts the products a ListFilter matches, ignoring Offset
// and Limit (the grid picker's page indicator, PR-1918).
type ProductCounter interface {
	Count(ctx context.Context, filter ListFilter) (int, error)
}

// ProductRepository defines persistence operations for products.
type ProductRepository interface {
	// FindByID returns a product by its ID.
	// Returns a nil product and no error when the product does not exist or is
	// not visible under the current read scope (non-active unless ctx opts in).
	FindByID(ctx context.Context, id string) (*Product, error)

	// FindBySlug returns a product by its slug.
	// Returns a nil product and no error when no product matches the slug or
	// the match is not visible under the current read scope.
	FindBySlug(ctx context.Context, slug string) (*Product, error)

	// List returns a page of products ordered by created_at desc.
	// filter.Offset must be >= 0; implementations must return an error for negative values.
	// filter.Limit must be > 0; implementations must return an error for non-positive values.
	// Implementations should cap Limit to a reasonable maximum (e.g. 100).
	// When filter.Type is non-empty, implementations must reject invalid values
	// (same InvalidTypeMessage as Product.Validate); empty Type means all types.
	List(ctx context.Context, filter ListFilter) ([]Product, error)

	// FindByCategoryID returns products belonging to the given category,
	// ordered by created_at desc. Non-active products are omitted unless ctx
	// opts in via WithOperatorProductReadScope / WithIncludeNonActiveProducts
	// (PR-1054). Axis visibility is a separate gate (PR-1056); operator paths
	// that call AllowProduct should use WithOperatorProductReadScope.
	// offset must be >= 0; implementations must return an error for negative values.
	// limit must be > 0; implementations must return an error for non-positive values.
	// Implementations should cap limit to a reasonable maximum (e.g. 100).
	FindByCategoryID(ctx context.Context, categoryID string, offset, limit int) ([]Product, error)

	// Create persists a new product.
	Create(ctx context.Context, p *Product) error

	// Update persists changes to an existing product.
	Update(ctx context.Context, p *Product) error
}

// ProductBatchChange is what one batch edit writes onto every selected
// product (PR-1985, PR-1913j).
type ProductBatchChange struct {
	// Attributes are merged into each product's attributes; keys not in
	// the map stay as they are.
	Attributes map[string]interface{}
	// TaxClass, when not nil, replaces the product tax class ("" = shop
	// default). It must already be normalized (NormalizeProductTaxClass).
	TaxClass *string
	// AttributeGroup, when not nil, replaces the product's attribute group
	// ("" = none chosen, PR-2157b). It must already be checked
	// (ValidateChosenAttributeGroup). Attribute values are not touched.
	AttributeGroup *string
}

// ProductAttributeBatchWriter applies one change to many products at once
// (PR-1985 admin batch edit).
type ProductAttributeBatchWriter interface {
	// SetBatch writes change onto every product in ids. The write is
	// all-or-nothing: when any id has no product, nothing is written and a
	// NotFound error is returned.
	SetBatch(ctx context.Context, ids []string, change ProductBatchChange) error
}
