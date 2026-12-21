package order

import (
	"errors"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Item represents a snapshot of a purchased line item.
// Once created, items are immutable — prices are captured at order time.
type Item struct {
	VariantID string
	SKU       string
	Name      string
	Quantity  int
	// UnitPrice is the shelf price per unit, before discounts. It contains
	// the VAT only when TaxIncluded.
	UnitPrice shared.Money
	// DiscountAmount is the line's discount: its catalog discounts plus its
	// share of cart-level discounts (PR-1917, D6). The zero value means no
	// discount. Use SetDiscount; NewOrder and SetItemsFromDB validate it.
	DiscountAmount shared.Money
	// TaxAmount is the VAT charged on the line net (PR-1926, D9), from the
	// pricing line's tax adjustments. The zero value means none recorded:
	// orders created before PR-1926 have no line VAT (see Order.LineTaxes).
	// Use SetTax.
	TaxAmount shared.Money
	// TaxIncluded is true when UnitPrice and DiscountAmount already contain
	// TaxAmount: the store priced tax-inclusive (PR-1913b). LineTotal then
	// takes the VAT out, so the line net and Order.TotalAmount stay net in
	// both modes and net + VAT equals what the shopper saw. False is the
	// exclusive case (VAT on top) and every order before PR-1913b.
	TaxIncluded bool
	// Restockable is snapshotted when the line is created. NewItem defaults
	// it to true, the physical case. Virtual and downloadable products (the
	// cart parent or an exploded leaf) are set false by checkout, as is a
	// non-exploded dynamic-stock bundle parent (stock was reserved on the
	// leaves). Receive trusts this flag and does not re-read the live product.
	Restockable bool
	// BackorderedQty is how many units of the line were sold below zero
	// stock (PR-1982), set by checkout. Zero means none.
	BackorderedQty int
	// VoucherCodesPerUnit / VoucherMaxRedemptions snapshot entitlement at
	// checkout for virtual voucher lines. Nil means not a voucher line;
	// order.paid issues from this snapshot, not live product settings.
	VoucherCodesPerUnit   *int
	VoucherMaxRedemptions *int
	CreatedAt             time.Time
}

// NewItem creates an Item with validation.
func NewItem(variantID, sku, name string, quantity int, unitPrice shared.Money) (Item, error) {
	if variantID == "" {
		return Item{}, errors.New("order item: variant id must not be empty")
	}
	if sku == "" {
		return Item{}, errors.New("order item: sku must not be empty")
	}
	if name == "" {
		return Item{}, errors.New("order item: name must not be empty")
	}
	if quantity <= 0 {
		return Item{}, errors.New("order item: quantity must be positive")
	}
	if unitPrice.IsNegative() {
		return Item{}, errors.New("order item: unit price must be non-negative")
	}
	return Item{
		VariantID:   variantID,
		SKU:         sku,
		Name:        name,
		Quantity:    quantity,
		UnitPrice:   unitPrice,
		Restockable: true,
		CreatedAt:   time.Now().UTC(),
	}, nil
}

// SetDiscount records the line discount. It must be in the unit price
// currency, non-negative and not above the gross line total.
func (i *Item) SetDiscount(amount shared.Money) error {
	if err := i.validateDiscount(amount); err != nil {
		return err
	}
	i.DiscountAmount = amount
	return nil
}

// SetTax records the line VAT. It must be in the unit price currency and
// non-negative.
func (i *Item) SetTax(amount shared.Money) error {
	if amount.Currency() != i.UnitPrice.Currency() {
		return errors.New("order item: tax currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("order item: tax must be non-negative")
	}
	i.TaxAmount = amount
	return nil
}

// Tax returns the line VAT, or zero in the unit price currency when none is
// set.
func (i Item) Tax() shared.Money {
	if i.TaxAmount.Currency() == "" {
		if zero, err := shared.Zero(i.UnitPrice.Currency()); err == nil {
			return zero
		}
	}
	return i.TaxAmount
}

// GrossTotal returns unit_price * quantity (the line before discounts).
func (i Item) GrossTotal() (shared.Money, error) {
	return i.UnitPrice.MulChecked(int64(i.Quantity))
}

// Discount returns the line discount, or zero in the unit price currency
// when none is set.
func (i Item) Discount() shared.Money {
	if i.DiscountAmount.Currency() == "" {
		if zero, err := shared.Zero(i.UnitPrice.Currency()); err == nil {
			return zero
		}
	}
	return i.DiscountAmount
}

// LineTotal returns the line net amount: GrossTotal minus Discount, minus
// the line VAT when TaxIncluded. This is what the line costs before VAT;
// Order.TotalAmount is the sum of line totals.
func (i Item) LineTotal() (shared.Money, error) {
	gross, err := i.GrossTotal()
	if err != nil {
		return shared.Money{}, err
	}
	if err := i.validateDiscount(i.Discount()); err != nil {
		return shared.Money{}, err
	}
	net, err := gross.Sub(i.Discount())
	if err != nil || !i.TaxIncluded {
		return net, err
	}
	tax := i.Tax()
	if tax.Currency() != net.Currency() {
		return shared.Money{}, errors.New("order item: tax currency mismatch")
	}
	net, err = net.Sub(tax)
	if err != nil {
		return shared.Money{}, err
	}
	if net.IsNegative() {
		return shared.Money{}, errors.New("order item: included tax exceeds line total")
	}
	return net, nil
}

// PaidTotal returns what the shopper pays for the line: LineTotal plus the
// line VAT. With TaxIncluded it is GrossTotal minus Discount.
func (i Item) PaidTotal() (shared.Money, error) {
	net, err := i.LineTotal()
	if err != nil {
		return shared.Money{}, err
	}
	return net.AddChecked(i.Tax())
}

func (i Item) validateDiscount(amount shared.Money) error {
	if amount.Currency() != i.UnitPrice.Currency() {
		return errors.New("order item: discount currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("order item: discount must be non-negative")
	}
	gross, err := i.GrossTotal()
	if err != nil {
		return err
	}
	if amount.Amount() > gross.Amount() {
		return errors.New("order item: discount exceeds line total")
	}
	return nil
}
