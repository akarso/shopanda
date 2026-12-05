package returns

import (
	"errors"
	"math/big"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Item represents a line on a return request linked to an order variant.
type Item struct {
	VariantID string
	SKU       string
	Name      string
	Quantity  int
	// UnitPrice is the order line's gross unit price (display).
	UnitPrice shared.Money
	// RefundAmount is what this line refunds: its share of the order line
	// net, fixed when the return is requested (PR-1917, D6). The zero value
	// means unset; LineTotal then falls back to UnitPrice × Quantity.
	RefundAmount shared.Money
	// RefundTaxAmount is the VAT this line refunds: its share of the order
	// line VAT, by the same rule as RefundAmount (PR-1926, D9). The zero
	// value means none.
	RefundTaxAmount shared.Money
	CreatedAt       time.Time
}

// NewItem creates a return line item with validation.
func NewItem(variantID, sku, name string, quantity int, unitPrice shared.Money) (Item, error) {
	if variantID == "" {
		return Item{}, errors.New("return item: variant id must not be empty")
	}
	if sku == "" {
		return Item{}, errors.New("return item: sku must not be empty")
	}
	if name == "" {
		return Item{}, errors.New("return item: name must not be empty")
	}
	if quantity <= 0 {
		return Item{}, errors.New("return item: quantity must be positive")
	}
	if unitPrice.IsNegative() {
		return Item{}, errors.New("return item: unit price must not be negative")
	}
	return Item{
		VariantID: variantID,
		SKU:       sku,
		Name:      name,
		Quantity:  quantity,
		UnitPrice: unitPrice,
		CreatedAt: time.Now().UTC(),
	}, nil
}

// SetRefundAmount records the line refund. It must be non-negative and in
// the unit price currency.
func (i *Item) SetRefundAmount(amount shared.Money) error {
	if amount.Currency() != i.UnitPrice.Currency() {
		return errors.New("return item: refund currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("return item: refund amount must not be negative")
	}
	i.RefundAmount = amount
	return nil
}

// SetRefundTax records the VAT the line refunds. It must be non-negative and
// in the unit price currency.
func (i *Item) SetRefundTax(amount shared.Money) error {
	if amount.Currency() != i.UnitPrice.Currency() {
		return errors.New("return item: refund tax currency mismatch")
	}
	if amount.IsNegative() {
		return errors.New("return item: refund tax must not be negative")
	}
	i.RefundTaxAmount = amount
	return nil
}

// RefundTax returns the VAT the line refunds, or zero in the unit price
// currency when none is set.
func (i Item) RefundTax() shared.Money {
	if i.RefundTaxAmount.Currency() == "" {
		if zero, err := shared.Zero(i.UnitPrice.Currency()); err == nil {
			return zero
		}
	}
	return i.RefundTaxAmount
}

// LineTotal returns the net amount this line refunds: RefundAmount, or
// unit_price * quantity when no refund amount was set.
func (i Item) LineTotal() (shared.Money, error) {
	if i.RefundAmount.Currency() != "" {
		return i.RefundAmount, nil
	}
	return i.UnitPrice.MulChecked(int64(i.Quantity))
}

// RefundShare returns the refund for returning qty units of an order line
// whose net amount is lineNet over lineQty units (D6). The same rule splits
// the line VAT (PR-1926): pass the line VAT as lineNet and the VAT earlier
// returns take as prevRefund. prevQty and
// prevRefund are the units and the amount earlier returns of the same line
// already take. The share is lineNet × qty / lineQty rounded half-up, never
// more than lineNet − prevRefund; the return that brings the returned units
// to lineQty gets exactly that remainder, so all returns of a line refund
// the line net in total.
func RefundShare(lineNet int64, lineQty, prevQty, qty int, prevRefund int64) (int64, error) {
	if lineNet < 0 || prevRefund < 0 {
		return 0, errors.New("return item: refund share: negative amount")
	}
	if lineQty <= 0 || qty <= 0 || prevQty < 0 || prevQty+qty > lineQty {
		return 0, errors.New("return item: refund share: invalid quantity")
	}
	left := lineNet - prevRefund
	if left < 0 {
		left = 0
	}
	if prevQty+qty == lineQty {
		return left, nil
	}
	// Half-up: floor((2·net·qty + lineQty) / (2·lineQty)); big.Int avoids
	// overflow on large amounts.
	num := new(big.Int).Mul(big.NewInt(lineNet), big.NewInt(int64(qty)))
	num.Mul(num, big.NewInt(2))
	num.Add(num, big.NewInt(int64(lineQty)))
	share := num.Quo(num, big.NewInt(2*int64(lineQty))).Int64()
	if share > left {
		share = left
	}
	return share, nil
}
