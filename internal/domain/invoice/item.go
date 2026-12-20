package invoice

import (
	"errors"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Item represents a snapshot of a line item on an invoice or credit note.
type Item struct {
	VariantID string
	SKU       string
	Name      string
	Quantity  int
	// UnitPrice is the gross unit price (before the line discount).
	UnitPrice shared.Money
	// DiscountAmount is the line discount copied from the order line
	// (PR-1917). The zero value means no discount.
	DiscountAmount shared.Money
	// IncludedTaxAmount is the VAT inside UnitPrice and DiscountAmount when
	// the order line was priced tax-inclusive (PR-1913b). LineTotal takes it
	// out, so the invoice subtotal stays net. The zero value means the line
	// was priced exclusive (VAT on top), as every invoice before PR-1913b.
	IncludedTaxAmount shared.Money
}

// validateItemFields checks the basic field constraints shared by NewItem and Validate.
func validateItemFields(variantID, sku, name string, quantity int, unitPrice shared.Money) error {
	if variantID == "" {
		return errors.New("invoice item: variant id must not be empty")
	}
	if sku == "" {
		return errors.New("invoice item: sku must not be empty")
	}
	if name == "" {
		return errors.New("invoice item: name must not be empty")
	}
	if quantity <= 0 {
		return errors.New("invoice item: quantity must be positive")
	}
	if unitPrice.IsNegative() {
		return errors.New("invoice item: unit price must be non-negative")
	}
	return nil
}

// NewItem creates an Item with validation.
func NewItem(variantID, sku, name string, quantity int, unitPrice shared.Money) (Item, error) {
	if err := validateItemFields(variantID, sku, name, quantity, unitPrice); err != nil {
		return Item{}, err
	}
	return Item{
		VariantID: variantID,
		SKU:       sku,
		Name:      name,
		Quantity:  quantity,
		UnitPrice: unitPrice,
	}, nil
}

// Validate checks that the item's fields are well-formed and that its
// currency matches the expected currency. It runs the same checks as NewItem
// plus currency matching, and is intended for validating items hydrated from
// persistence where NewItem was not called.
func (it Item) Validate(currency string) error {
	if err := validateItemFields(it.VariantID, it.SKU, it.Name, it.Quantity, it.UnitPrice); err != nil {
		return err
	}
	if it.UnitPrice.Currency() != currency {
		return errors.New("invoice item: currency mismatch")
	}
	if err := it.validateDiscount(it.Discount()); err != nil {
		return err
	}
	_, err := it.LineTotal()
	return err
}

// SetIncludedTax records the VAT already inside the line price. It must be
// in the unit price currency, non-negative and not above the discounted
// line.
func (it *Item) SetIncludedTax(amount shared.Money) error {
	next := *it
	next.IncludedTaxAmount = amount
	if _, err := next.LineTotal(); err != nil {
		return err
	}
	it.IncludedTaxAmount = amount
	return nil
}

// IncludedTax returns the VAT inside the line price, or zero in the unit
// price currency.
func (it Item) IncludedTax() shared.Money {
	if it.IncludedTaxAmount.Currency() == "" {
		if zero, err := shared.Zero(it.UnitPrice.Currency()); err == nil {
			return zero
		}
	}
	return it.IncludedTaxAmount
}

// SetDiscount records the line discount. It must be in the unit price
// currency, non-negative and not above the gross line total.
func (it *Item) SetDiscount(amount shared.Money) error {
	if err := it.validateDiscount(amount); err != nil {
		return err
	}
	it.DiscountAmount = amount
	return nil
}

// GrossTotal returns unit_price * quantity (the line before its discount).
func (it Item) GrossTotal() (shared.Money, error) {
	return it.UnitPrice.MulChecked(int64(it.Quantity))
}

// Discount returns the line discount, or zero in the unit price currency.
func (it Item) Discount() shared.Money {
	if it.DiscountAmount.Currency() == "" {
		if zero, err := shared.Zero(it.UnitPrice.Currency()); err == nil {
			return zero
		}
	}
	return it.DiscountAmount
}

// LineTotal returns the line net: GrossTotal minus Discount minus the
// included VAT. The invoice subtotal is the sum of line nets.
func (it Item) LineTotal() (shared.Money, error) {
	gross, err := it.GrossTotal()
	if err != nil {
		return shared.Money{}, err
	}
	if err := it.validateDiscount(it.Discount()); err != nil {
		return shared.Money{}, err
	}
	net, err := gross.Sub(it.Discount())
	if err != nil {
		return shared.Money{}, err
	}
	included := it.IncludedTax()
	if included.Currency() != it.UnitPrice.Currency() {
		return shared.Money{}, errors.New("invoice item: included tax currency mismatch")
	}
	if included.IsNegative() {
		return shared.Money{}, errors.New("invoice item: included tax must be non-negative")
	}
	if included.Amount() > net.Amount() {
		return shared.Money{}, errors.New("invoice item: included tax exceeds line total")
	}
	return net.Sub(included)
}

func (it Item) validateDiscount(amount shared.Money) error {
	if amount.Currency() != it.UnitPrice.Currency() {
		return errors.New("invoice item: discount currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("invoice item: discount must be non-negative")
	}
	gross, err := it.GrossTotal()
	if err != nil {
		return err
	}
	if amount.Amount() > gross.Amount() {
		return errors.New("invoice item: discount exceeds line total")
	}
	return nil
}

// ShippingVariantID marks the invoice line that carries the order's net
// shipping charge (PR-1913). Real variant ids are UUIDs, so it cannot clash.
const ShippingVariantID = "shipping"

// NewShippingItem returns the invoice line for a positive net shipping
// charge. Its VAT is part of the invoice tax amount.
func NewShippingItem(amount shared.Money) (Item, error) {
	if !amount.IsPositive() {
		return Item{}, errors.New("invoice item: shipping amount must be positive")
	}
	return NewItem(ShippingVariantID, "SHIPPING", "Shipping", 1, amount)
}

// IsShipping reports whether the line is the shipping charge.
func (it Item) IsShipping() bool {
	return it.VariantID == ShippingVariantID
}

// FeesVariantID marks the invoice line that carries the order's pricing fee
// total (PR-1927). Real variant ids are UUIDs, so it cannot clash.
const FeesVariantID = "fees"

// NewFeesItem returns the invoice line for a positive fee total. Core tax
// does not tax fees; a plugin's tax on its fee is part of the invoice tax
// amount.
func NewFeesItem(amount shared.Money) (Item, error) {
	if !amount.IsPositive() {
		return Item{}, errors.New("invoice item: fee amount must be positive")
	}
	return NewItem(FeesVariantID, "FEES", "Fees", 1, amount)
}

// IsFees reports whether the line is the pricing fee total.
func (it Item) IsFees() bool {
	return it.VariantID == FeesVariantID
}
