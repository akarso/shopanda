package extapi

import (
	"context"
	"time"
)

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

// PromotionConditionType describes a condition a promotion rules tree can use
// (PR-1981). Register it in Init with Promotion().RegisterConditionType.
//
// Scope is "cart" or "line". A line condition is evaluated per cart line; at
// cart level it is true when at least one line matches.
//
// Operand is one of: number, money, text, bool, date, time, weekday,
// category, product, store, currency. Operators must be valid for it: eq,
// neq, gt, gte, lt, lte, between, contains, not_contains, in, not_in. The core
// checks the stored value against Operand and Operators before Eval runs.
type PromotionConditionType struct {
	ID        string
	Label     string
	Scope     string
	Operand   string
	Operators []string
	// KeyLabel, when set, means the condition needs a "key" (for example an
	// attribute code); it names the field in the editor.
	KeyLabel string
	// NeedsCatalog loads SKU, product, name, categories and attributes on
	// the cart lines before Eval runs.
	NeedsCatalog bool
	Eval         PromotionConditionHandler
}

// PromotionConditionHandler decides one condition. Most handlers read one
// value and return in.Compare(value).
type PromotionConditionHandler func(ctx context.Context, in PromotionConditionInput) (bool, error)

// PromotionConditionInput is one stored condition and the cart it is
// evaluated against. Line is nil for a cart-scope condition.
type PromotionConditionInput struct {
	Operator string
	Key      string
	Currency string
	Value    []byte
	Cart     PromotionCartView
	Line     *PromotionLineView
	// Compare applies the stored operator and value to actual (string,
	// number, bool or a list of those; a list matches when any element
	// does, the negative operators negate that).
	Compare func(actual interface{}) (bool, error)
}

// PromotionCartView is the cart as seen by a promotion condition.
type PromotionCartView struct {
	Currency       string
	SubtotalAmount int64
	TotalQuantity  int
	CustomerID     string
	StoreID        string
	StoreCode      string
	// Now is the evaluation time in the time zone of the cart's store
	// (locale.time_zone, PR-2210), so Weekday and Hour match the
	// built-in date and time conditions.
	Now time.Time
}

// PromotionLineView is one cart line as seen by a promotion condition.
// Product fields are empty unless the type sets NeedsCatalog.
type PromotionLineView struct {
	VariantID   string
	Quantity    int
	UnitAmount  int64
	TotalAmount int64
	ProductID   string
	SKU         string
	ProductName string
	CategoryIDs []string
	Attributes  map[string]interface{}
}
