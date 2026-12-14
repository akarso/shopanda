package extapi

import "context"

// MethodFieldType is the value type of a checkout method setting.
type MethodFieldType string

const (
	MethodFieldString MethodFieldType = "string"
	MethodFieldText   MethodFieldType = "text" // multi-line text
	MethodFieldInt    MethodFieldType = "int"  // non-negative whole number
	MethodFieldMoney  MethodFieldType = "money"
	MethodFieldBool   MethodFieldType = "bool"
	MethodFieldSelect MethodFieldType = "select"
)

// MethodFieldScope says where a setting can be changed in the admin.
type MethodFieldScope string

const (
	// MethodScopeGlobal settings exist once for the whole shop.
	MethodScopeGlobal MethodFieldScope = "global"
	// MethodScopeStore settings can differ per store.
	MethodScopeStore MethodFieldScope = "store"
)

// MethodField is one admin-editable setting of a shipping or payment method.
// Money values are whole minor units (int64) in the store currency.
//
// A Secret field is never stored or shown: it must be Global, needs EnvVar (the
// environment variable the operator sets) and no Default. The admin only shows
// whether the variable is set.
type MethodField struct {
	Key         string
	Label       string
	Description string
	Type        MethodFieldType
	Options     []string // required for MethodFieldSelect
	Scope       MethodFieldScope
	Default     any
	Secret      bool
	EnvVar      string
}

// MethodSchema describes a method's defaults and its settings. The core adds the
// common settings (enabled, title, sort order, countries, order total limits).
type MethodSchema struct {
	DefaultTitle     string
	DefaultSortOrder int
	DefaultEnabled   bool
	Fields           []MethodField
}

// ShippingQuoteRequest carries the cart facts available when a shipping rate is
// quoted, before the order exists. Fields holds a copy of the method's resolved
// settings (secrets excluded; read them from the environment via EnvVar).
type ShippingQuoteRequest struct {
	CartID   string
	Currency string
	// ItemCount is the number of units in the cart (the sum of line quantities), not
	// the number of lines.
	ItemCount int
	// Country is the upper-case ISO 3166-1 alpha-2 destination code, or empty when
	// unknown. Only its shape is checked (two ASCII letters), not that the code is
	// assigned. It originates from user input: treat it as untrusted.
	// SubtotalMinor is the cart subtotal after discounts in minor units of Currency,
	// valid only when SubtotalKnown is true. When it is false (e.g. a rate preview
	// without a cart total) do not apply thresholds such as free shipping: 0 is not
	// a real zero then. Thresholds can also differ between the storefront preview and
	// checkout when the pricing preview is unavailable (the preview then uses a
	// pre-discount subtotal), so keep the rule simple and based on SubtotalKnown.
	Country       string
	SubtotalMinor int64
	SubtotalKnown bool
	// WeightGrams is the cart shipping weight in grams; lines marked "no
	// weight" (and virtual/downloadable products) are skipped. Trust it only
	// when WeightKnown is true: false means a line has no weight or the quote
	// has no cart (rate preview). Do not price an unknown weight as zero.
	WeightGrams int64
	WeightKnown bool
	Fields      map[string]any
}

// ShippingQuote is a plugin's rate. AmountMinor is the net charge in minor units
// of the request currency (zero is free shipping); checkout adds VAT.
type ShippingQuote struct {
	Ref         string // optional provider reference stored with the shipment
	AmountMinor int64
	Label       string // optional customer-facing label
}

// MaxShippingAmountMinor caps a quoted shipping amount (minor units). Larger values
// are rejected so downstream VAT arithmetic cannot overflow.
const MaxShippingAmountMinor int64 = 1_000_000_000_000

// Limits on plugin-supplied texts that are stored or shown to the shopper.
const (
	MaxMethodRefLen   = 128 // characters (runes); no control characters
	MaxMethodLabelLen = 120 // characters (runes); no control characters
)

// ShippingQuoteFunc quotes shipping for a cart. Return an error only for system
// failures; the method is then unavailable for that checkout. The call is
// bounded by a timeout (the checkout stops waiting even if the callback ignores ctx;
// the callback is then left to finish on its own) and a panic is turned into an
// error. Ref (<=128) and Label (<=120 characters) are plain text without control characters. At most 100 calls per method run at once; more fail at once, and a callback that never returns holds its slot until restart, so always honour ctx.
type ShippingQuoteFunc func(ctx context.Context, req ShippingQuoteRequest) (ShippingQuote, error)

// PaymentRequest describes the payment a plugin method must start. PaymentID is the
// idempotency key: pass it to the provider, because a timeout or an invalid result
// makes the core record a failure while the provider may already hold the payment.
// Requirement: do not enable a payment method whose provider call ignores PaymentID
// as an idempotency key until PR-2009 (a timed-out payment leaves only a log line).
type PaymentRequest struct {
	PaymentID   string
	OrderID     string
	AmountMinor int64
	Currency    string
	Fields      map[string]any // resolved settings; do not modify
}

// PaymentResult is the outcome of starting a payment. Approved and Pending are
// mutually exclusive: Approved settles the payment now, Pending waits for an
// external confirmation, neither is a decline. Pending needs a Ref (it is how the
// payment is matched to a later confirmation); ClientSecret is only for Pending.
type PaymentResult struct {
	Ref          string
	Approved     bool
	Pending      bool
	ClientSecret string
}

// PaymentInitiateFunc starts a payment. Return an error only for transport or
// system failures; a business decline is PaymentResult with neither flag set. The
// call is bounded by a timeout and a panic is turned into an error.
type PaymentInitiateFunc func(ctx context.Context, req PaymentRequest) (PaymentResult, error)

// PaymentView is a plugin's read model of one of its payments.
type PaymentView struct {
	ID          string
	OrderID     string
	Method      string
	Status      string // a PaymentStatus* value
	AmountMinor int64
	Currency    string
	ProviderRef string
}

// Payment status values of PaymentView.Status.
const (
	PaymentStatusPending   = "pending"
	PaymentStatusCompleted = "completed"
	PaymentStatusFailed    = "failed"
	PaymentStatusRefunded  = "refunded"
)
