package extapi

import "context"

// PromotionPricingItem is a stable view of a pricing line item for promotion evaluators.
type PromotionPricingItem struct {
	VariantID   string
	Quantity    int
	UnitAmount  int64
	TotalAmount int64
	Currency    string
}

// CatalogConditionHandler evaluates a catalog promotion condition for one line item.
type CatalogConditionHandler func(ctx context.Context, config []byte, item *PromotionPricingItem) (bool, error)

// CatalogActionHandler computes a catalog promotion discount for one line item.
// The core caps the result at the line value left after earlier
// (higher-priority) promotions on that line.
type CatalogActionHandler func(ctx context.Context, config []byte, item *PromotionPricingItem) (discountAmount int64, err error)

// CartConditionHandler evaluates a cart promotion condition against the cart subtotal
// (the cart value after line discounts, before cart discounts).
type CartConditionHandler func(ctx context.Context, config []byte, subtotalAmount int64, currency string) (bool, error)

// CartActionHandler computes a cart promotion discount from the cart subtotal.
// subtotalAmount is the cart value left after line discounts and earlier
// (higher-priority) cart discounts; the core caps the result at it.
type CartActionHandler func(ctx context.Context, config []byte, subtotalAmount int64, currency string) (discountAmount int64, err error)
