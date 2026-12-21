package order

import (
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// OrderStatus represents the lifecycle state of an order.
type OrderStatus string

const (
	OrderStatusPending   OrderStatus = "pending"
	OrderStatusConfirmed OrderStatus = "confirmed"
	OrderStatusPaid      OrderStatus = "paid"
	OrderStatusCancelled OrderStatus = "cancelled"
	OrderStatusFailed    OrderStatus = "failed"
)

// IsValid returns true if s is a recognised order status.
func (s OrderStatus) IsValid() bool {
	switch s {
	case OrderStatusPending, OrderStatusConfirmed, OrderStatusPaid,
		OrderStatusCancelled, OrderStatusFailed:
		return true
	}
	return false
}

// Order represents a finalised purchase snapshot.
type Order struct {
	ID           string
	CustomerID   string
	ContactEmail string
	status       OrderStatus
	Currency     string
	items        []Item
	// TotalAmount is the goods NET total: the sum of line totals after their
	// discounts (PR-1917, D6). Payable, the store-credit cap and the OSS base
	// build on it. Subtotal() is the gross amount before discounts.
	TotalAmount shared.Money
	// DiscountAmount is the sum of the line discounts (display/reporting).
	// It is already taken off TotalAmount, not subtracted again.
	DiscountAmount shared.Money
	// StoreCreditApplied is credit redeemed against this order total.
	StoreCreditApplied shared.Money
	// DestinationCountry is the ISO 3166-1 alpha-2 shipping country at checkout.
	DestinationCountry string
	// Language is the BCP 47 primary tag resolved at checkout (nullable in DB
	// for legacy rows). Empty → callers fall back to the store language for
	// order.line.display on email.
	Language string
	// TaxAmount is the VAT total applied at checkout (zero when unset). It
	// includes ShippingTaxAmount (OSS reports one tax total per order).
	TaxAmount shared.Money
	// ShippingAmount is the net shipping charge (PR-1913, D7). Zero when the
	// order ships nothing or the rate is free.
	ShippingAmount shared.Money
	// ShippingTaxAmount is the VAT on ShippingAmount at the order's main rate.
	// It is part of TaxAmount, not added on top of it.
	ShippingTaxAmount shared.Money
	// FeeAmount is the total of the fee adjustments plugin pricing steps
	// added (PR-1927): cart-level and line-level, as pricing FeesTotal. Core
	// tax does not tax fees; a tax a plugin adds for its fee is a tax
	// adjustment and already part of TaxAmount.
	FeeAmount shared.Money
	// CouponCode is the coupon whose use checkout consumed for this order
	// (PR-1912). Empty when the order used no coupon.
	CouponCode string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// NewOrder creates an Order in pending status with validation.
func NewOrder(id, customerID, contactEmail, currency string, items []Item) (Order, error) {
	if id == "" {
		return Order{}, errors.New("order: id must not be empty")
	}
	customerID = strings.TrimSpace(customerID)
	contactEmail = strings.ToLower(strings.TrimSpace(contactEmail))
	if customerID == "" {
		if contactEmail == "" {
			return Order{}, errors.New("order: contact email must not be empty for guest orders")
		}
		if _, err := mail.ParseAddress(contactEmail); err != nil {
			return Order{}, errors.New("order: invalid contact email")
		}
	} else if contactEmail != "" {
		if _, err := mail.ParseAddress(contactEmail); err != nil {
			return Order{}, errors.New("order: invalid contact email")
		}
	}
	if !shared.IsValidCurrency(currency) {
		return Order{}, errors.New("order: invalid currency code")
	}
	if len(items) == 0 {
		return Order{}, errors.New("order: must contain at least one item")
	}
	seen := make(map[string]struct{}, len(items))
	for i := range items {
		if _, dup := seen[items[i].VariantID]; dup {
			return Order{}, errors.New("order: duplicate variant id")
		}
		seen[items[i].VariantID] = struct{}{}
	}
	for i := range items {
		if items[i].UnitPrice.Currency() != currency {
			return Order{}, errors.New("order: item currency mismatch")
		}
	}

	total, err := computeTotal(items, currency)
	if err != nil {
		return Order{}, err
	}
	discount, err := computeDiscount(items, currency)
	if err != nil {
		return Order{}, err
	}

	// Defensive copy of items slice.
	cp := make([]Item, len(items))
	copy(cp, items)

	taxZero, err := shared.Zero(currency)
	if err != nil {
		return Order{}, err
	}

	now := time.Now().UTC()
	return Order{
		ID:                 id,
		CustomerID:         customerID,
		ContactEmail:       contactEmail,
		status:             OrderStatusPending,
		Currency:           currency,
		items:              cp,
		TotalAmount:        total,
		DiscountAmount:     discount,
		StoreCreditApplied: taxZero,
		TaxAmount:          taxZero,
		ShippingAmount:     taxZero,
		ShippingTaxAmount:  taxZero,
		FeeAmount:          taxZero,
		CreatedAt:          now,
		UpdatedAt:          now,
	}, nil
}

// ApplyStoreCredit records redeemed store credit against the order total.
func (o *Order) ApplyStoreCredit(amount shared.Money) error {
	if amount.Currency() != o.Currency {
		return errors.New("order: store credit currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("order: store credit must be non-negative")
	}
	limit, err := o.StoreCreditLimit()
	if err != nil {
		return err
	}
	if amount.Amount() > limit.Amount() {
		return errors.New("order: store credit exceeds order total")
	}
	o.StoreCreditApplied = amount
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// Subtotal is TotalAmount + DiscountAmount: the goods before discounts,
// net of VAT. With tax-inclusive lines (PR-1913b) the discount still
// contains VAT, so Subtotal − DiscountAmount + TaxAmount stays the goods
// amount the shopper paid.
func (o Order) Subtotal() (shared.Money, error) {
	return o.TotalAmount.AddChecked(o.orZero(o.DiscountAmount))
}

// StoreCreditLimit is the most store credit the order accepts: the goods
// net total plus shipping plus fees. Tax stays payable.
func (o Order) StoreCreditLimit() (shared.Money, error) {
	return o.netBeforeTax()
}

// netBeforeTax is goods net total + shipping + fees.
func (o Order) netBeforeTax() (shared.Money, error) {
	sum, err := o.TotalAmount.AddChecked(o.orZero(o.ShippingAmount))
	if err != nil {
		return shared.Money{}, err
	}
	return sum.AddChecked(o.orZero(o.FeeAmount))
}

// GrandTotal is what the order costs before store credit: goods net total +
// shipping + fees + tax (tax already includes the shipping tax). The invoice
// total equals this amount.
func (o Order) GrandTotal() (shared.Money, error) {
	due, err := o.netBeforeTax()
	if err != nil {
		return shared.Money{}, err
	}
	return due.AddChecked(o.orZero(o.TaxAmount))
}

// PayableAmount returns the amount charged: GrandTotal minus store credit.
// Store credit covers goods, shipping and fees; tax remains payable.
func (o Order) PayableAmount() (shared.Money, error) {
	due, err := o.GrandTotal()
	if err != nil {
		return shared.Money{}, err
	}
	return due.Sub(o.orZero(o.StoreCreditApplied))
}

// SetShipping records the net shipping charge and its VAT (D7). Call it
// before ApplyStoreCredit (the credit limit includes shipping). The caller
// adds the shipping tax to the tax total passed to SetTaxSnapshot.
func (o *Order) SetShipping(amount, taxAmount shared.Money) error {
	if amount.Currency() != o.Currency || taxAmount.Currency() != o.Currency {
		return errors.New("order: shipping currency mismatch")
	}
	if amount.IsNegative() || taxAmount.IsNegative() {
		return errors.New("order: shipping amounts must be non-negative")
	}
	if amount.IsZero() && !taxAmount.IsZero() {
		return errors.New("order: shipping tax without a shipping amount")
	}
	o.ShippingAmount = amount
	o.ShippingTaxAmount = taxAmount
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// SetFees records the total of the pricing fee adjustments (PR-1927). Call
// it before ApplyStoreCredit (the credit limit includes fees).
func (o *Order) SetFees(amount shared.Money) error {
	if amount.Currency() != o.Currency {
		return errors.New("order: fee currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("order: fee amount must be non-negative")
	}
	o.FeeAmount = amount
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// orZero returns m, or zero in the order currency when m is the zero Money
// value (an Order built as a struct literal without that amount).
func (o Order) orZero(m shared.Money) shared.Money {
	if m.Currency() == "" {
		if zero, err := shared.Zero(o.TotalAmount.Currency()); err == nil {
			return zero
		}
	}
	return m
}

// SetTaxSnapshot records the shipping destination and VAT total for OSS reporting.
func (o *Order) SetTaxSnapshot(destinationCountry string, taxAmount shared.Money) error {
	normalized, err := ValidateDestinationCountry(destinationCountry)
	if err != nil {
		return err
	}
	if taxAmount.Currency() != o.Currency {
		return errors.New("order: tax amount currency mismatch")
	}
	if taxAmount.IsNegative() {
		return errors.New("order: tax amount must be non-negative")
	}
	o.DestinationCountry = normalized
	o.TaxAmount = taxAmount
	return nil
}

// ValidateDestinationCountry normalizes and validates an ISO 3166-1 alpha-2 code
// (ASCII A–Z). "UK" is canonicalized to "GB", matching store.NormalizeCountry,
// so OSS destination grouping and tax-ID ApplicableTo see the same country.
func ValidateDestinationCountry(code string) (string, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return "", errors.New("order: destination country must not be empty")
	}
	if len(code) != 2 {
		return "", errors.New("order: destination country must be a 2-letter ISO code")
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return "", errors.New("order: destination country must be a 2-letter ISO code")
		}
	}
	if code == "UK" {
		return "GB", nil
	}
	return code, nil
}

// Items returns a defensive copy of the order's line items.
func (o Order) Items() []Item {
	cp := make([]Item, len(o.items))
	copy(cp, o.items)
	return cp
}

// Status returns the current order status.
func (o Order) Status() OrderStatus {
	return o.status
}

// Confirm transitions the order from pending to confirmed.
func (o *Order) Confirm() error {
	if o.status != OrderStatusPending {
		return errors.New("order: can only confirm a pending order")
	}
	o.status = OrderStatusConfirmed
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// MarkPaid transitions the order from confirmed to paid.
func (o *Order) MarkPaid() error {
	if o.status != OrderStatusConfirmed {
		return errors.New("order: can only mark a confirmed order as paid")
	}
	o.status = OrderStatusPaid
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// SettlePayment transitions the order from pending or confirmed to paid.
// Use it when money settles (checkout payment, $0 checkout, payment
// webhook). MarkPaid stays the admin confirmed → paid transition.
func (o *Order) SettlePayment() error {
	if o.status != OrderStatusPending && o.status != OrderStatusConfirmed {
		return errors.New("order: can only settle payment on a pending or confirmed order")
	}
	o.status = OrderStatusPaid
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// Cancel transitions the order to cancelled.
// Only pending or confirmed orders may be cancelled.
func (o *Order) Cancel() error {
	if o.status != OrderStatusPending && o.status != OrderStatusConfirmed {
		return errors.New("order: can only cancel a pending or confirmed order")
	}
	o.status = OrderStatusCancelled
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// Fail transitions the order from pending to failed.
func (o *Order) Fail() error {
	if o.status != OrderStatusPending {
		return errors.New("order: can only fail a pending order")
	}
	o.status = OrderStatusFailed
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// ReopenForLatePayment transitions a failed order back to pending so a
// late payment can settle it (PR-1920). Use it only when the provider
// reports success for the order's failed payment and the order's stock and
// store credit were taken again; SettlePayment then moves it to paid.
func (o *Order) ReopenForLatePayment() error {
	if o.status != OrderStatusFailed {
		return errors.New("order: can only reopen a failed order for a late payment")
	}
	o.status = OrderStatusPending
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// SetStatusFromDB restores the status when loading from persistence.
func (o *Order) SetStatusFromDB(s string) error {
	status := OrderStatus(s)
	if !status.IsValid() {
		return errors.New("order: invalid status from db: " + s)
	}
	o.status = status
	return nil
}

// SetItemsFromDB sets the items when loading from persistence.
// Returns an error if the items net total (or, when the header carries one,
// the discount total) doesn't match the order header.
func (o *Order) SetItemsFromDB(items []Item) error {
	total, err := computeTotal(items, o.Currency)
	if err != nil {
		return err
	}
	if !total.Equal(o.TotalAmount) {
		return errors.New("order: items total does not match order header")
	}
	discount, err := computeDiscount(items, o.Currency)
	if err != nil {
		return err
	}
	if o.DiscountAmount.Currency() != "" && !discount.Equal(o.DiscountAmount) {
		return errors.New("order: items discount does not match order header")
	}
	o.DiscountAmount = discount
	cp := make([]Item, len(items))
	copy(cp, items)
	o.items = cp
	return nil
}

// LinkToCustomer associates a guest order with a customer after registration.
// Used in account-linking workflow to convert guest orders to authenticated.
func (o *Order) LinkToCustomer(customerID string) error {
	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return errors.New("order: customer id must not be empty")
	}
	if o.CustomerID != "" {
		return errors.New("order: already linked to a customer")
	}
	o.CustomerID = customerID
	o.UpdatedAt = time.Now().UTC()
	return nil
}

// computeDiscount sums the item discounts with overflow checking.
func computeDiscount(items []Item, currency string) (shared.Money, error) {
	total, err := shared.Zero(currency)
	if err != nil {
		return shared.Money{}, err
	}
	for i := range items {
		d := items[i].Discount()
		if d.Currency() != currency {
			return shared.Money{}, errors.New("order: item discount currency mismatch")
		}
		total, err = total.AddChecked(d)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}

// computeTotal sums item line (net) totals with overflow checking.
func computeTotal(items []Item, currency string) (shared.Money, error) {
	total, err := shared.Zero(currency)
	if err != nil {
		return shared.Money{}, err
	}
	for i := range items {
		lt, err := items[i].LineTotal()
		if err != nil {
			return shared.Money{}, err
		}
		total, err = total.AddChecked(lt)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}
