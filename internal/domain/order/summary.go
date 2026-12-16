package order

import (
	"github.com/akarso/shopanda/internal/domain/shared"
)

// TaxIncluded reports whether the order was priced with VAT inside its
// prices (PR-1913g): any goods line is TaxIncluded. Checkout prices every
// line of an order in one mode.
func (o Order) TaxIncluded() bool {
	for i := range o.items {
		if o.items[i].TaxIncluded {
			return true
		}
	}
	return false
}

// DisplayLineTotal is the line amount an order view shows: the net line
// total when VAT is added on top, or the shelf amount after discount (what
// the shopper paid for the line) when VAT is included.
func (i Item) DisplayLineTotal() (shared.Money, error) {
	if i.TaxIncluded {
		return i.PaidTotal()
	}
	return i.LineTotal()
}

// Summary holds the totals rows an order view, page or email shows. In
// both modes Subtotal − Discount + Shipping + Fees (+ Tax unless
// TaxIncluded) = Total.
type Summary struct {
	// TaxIncluded: Subtotal and Shipping contain VAT and Tax is the VAT
	// inside Total ("incl. VAT"), not added on top.
	TaxIncluded bool
	Subtotal    shared.Money // goods before discounts
	Discount    shared.Money
	Shipping    shared.Money
	Fees        shared.Money
	Tax         shared.Money // includes the shipping VAT
	Total       shared.Money // GrandTotal, before store credit
}

// DisplaySummary returns the totals rows for the order. With VAT on top it
// is the stored net amounts (as before PR-1913g); with VAT included it is
// the amounts the shopper was shown: goods and shipping with VAT.
func (o Order) DisplaySummary() (Summary, error) {
	total, err := o.GrandTotal()
	if err != nil {
		return Summary{}, err
	}
	s := Summary{
		TaxIncluded: o.TaxIncluded(),
		Discount:    o.orZero(o.DiscountAmount),
		Shipping:    o.orZero(o.ShippingAmount),
		Fees:        o.orZero(o.FeeAmount),
		Tax:         o.orZero(o.TaxAmount),
		Total:       total,
	}
	if !s.TaxIncluded {
		s.Subtotal, err = o.Subtotal()
		return s, err
	}
	gross, err := shared.Zero(o.Currency)
	if err != nil {
		return Summary{}, err
	}
	for i := range o.items {
		line, err := o.items[i].GrossTotal()
		if err != nil {
			return Summary{}, err
		}
		if gross, err = gross.AddChecked(line); err != nil {
			return Summary{}, err
		}
	}
	s.Subtotal = gross
	if s.Shipping, err = s.Shipping.AddChecked(o.orZero(o.ShippingTaxAmount)); err != nil {
		return Summary{}, err
	}
	// Goods VAT the lines do not carry (a cart-level tax adjustment from a
	// plugin) is not in the shelf rows; then show the net rows, which always
	// add up.
	check, err := s.Subtotal.Sub(s.Discount)
	if err != nil {
		return Summary{}, err
	}
	for _, m := range []shared.Money{s.Shipping, s.Fees} {
		if check, err = check.AddChecked(m); err != nil {
			return Summary{}, err
		}
	}
	if !check.Equal(s.Total) {
		s.TaxIncluded = false
		s.Shipping = o.orZero(o.ShippingAmount)
		s.Subtotal, err = o.Subtotal()
		return s, err
	}
	return s, nil
}
