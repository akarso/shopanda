package returns

import (
	"errors"
	"slices"
	"time"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// Status represents the RMA lifecycle state.
type Status string

const (
	StatusRequested Status = "requested"
	StatusApproved  Status = "approved"
	StatusReceived  Status = "received"
	StatusRefunded  Status = "refunded"
	StatusRejected  Status = "rejected"
	StatusCancelled Status = "cancelled"
)

// IsValid returns true when s is a known return status.
func (s Status) IsValid() bool {
	switch s {
	case StatusRequested, StatusApproved, StatusReceived, StatusRefunded,
		StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// IsTerminal returns true when no further workflow transitions apply.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusRefunded, StatusRejected, StatusCancelled:
		return true
	}
	return false
}

// Return is a return merchandise authorization linked to an order.
type Return struct {
	ID         string
	OrderID    string
	CustomerID string
	Reason     string
	status     Status
	// storedStatus is the status last loaded or last successfully written.
	// Transitions change status and leave storedStatus in place so Update
	// can require the row to still be in that state.
	storedStatus Status
	Currency     string
	items        []Item
	// ShippingRefund and ShippingTaxRefund are the order shipping and its
	// VAT this return refunds (PR-1926, D9): set on the return that makes
	// every order line fully returned, zero on every other return. The zero
	// value means none.
	ShippingRefund    shared.Money
	ShippingTaxRefund shared.Money
	// CardRefund and StoreCreditRefund are how the refund divides between
	// the card and store credit (PR-1929, D10), set when the return is
	// refunded; they sum to TotalAmount. Zero on a return refunded before
	// PR-1929 (all card; migration 136 backfills it).
	CardRefund        shared.Money
	StoreCreditRefund shared.Money
	RestockedAt       *time.Time
	RefundedAt        *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Clone returns an independent snapshot for staging return changes.
func (r Return) Clone() Return {
	r.items = slices.Clone(r.items)
	if r.RestockedAt != nil {
		at := *r.RestockedAt
		r.RestockedAt = &at
	}
	if r.RefundedAt != nil {
		at := *r.RefundedAt
		r.RefundedAt = &at
	}
	return r
}

// NewReturn creates a return in requested status.
func NewReturn(id, orderID, customerID, reason, currency string, items []Item) (Return, error) {
	if id == "" {
		return Return{}, errors.New("return: id must not be empty")
	}
	if orderID == "" {
		return Return{}, errors.New("return: order id must not be empty")
	}
	if reason == "" {
		return Return{}, errors.New("return: reason must not be empty")
	}
	if !shared.IsValidCurrency(currency) {
		return Return{}, errors.New("return: invalid currency code")
	}
	if len(items) == 0 {
		return Return{}, errors.New("return: must contain at least one item")
	}
	seen := make(map[string]struct{}, len(items))
	for i := range items {
		if items[i].UnitPrice.Currency() != currency {
			return Return{}, errors.New("return: item currency mismatch")
		}
		if _, dup := seen[items[i].VariantID]; dup {
			return Return{}, errors.New("return: duplicate variant id")
		}
		seen[items[i].VariantID] = struct{}{}
	}

	cp := make([]Item, len(items))
	copy(cp, items)

	now := time.Now().UTC()
	return Return{
		ID:           id,
		OrderID:      orderID,
		CustomerID:   customerID,
		Reason:       reason,
		status:       StatusRequested,
		storedStatus: StatusRequested,
		Currency:     currency,
		items:        cp,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

// Items returns a defensive copy of return line items.
func (r Return) Items() []Item {
	cp := make([]Item, len(r.items))
	copy(cp, r.items)
	return cp
}

// Status returns the current return status.
func (r Return) Status() Status {
	return r.status
}

// StoredStatus is the status last read from persistence, or the status of a
// return that has not been saved yet. Approve, Reject, Cancel, MarkReceived,
// and MarkRefunded do not change it.
func (r Return) StoredStatus() Status {
	return r.storedStatus
}

// AcceptStoredStatus records that persistence now has Status. Call it only
// after a successful status write.
func (r *Return) AcceptStoredStatus() {
	if r == nil {
		return
	}
	r.storedStatus = r.status
}

// GoodsAmount sums the lines' net refunds (refund_amount).
func (r Return) GoodsAmount() (shared.Money, error) {
	total, err := shared.Zero(r.Currency)
	if err != nil {
		return shared.Money{}, err
	}
	for i := range r.items {
		line, err := r.items[i].LineTotal()
		if err != nil {
			return shared.Money{}, err
		}
		total, err = total.AddChecked(line)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}

// GoodsTaxAmount sums the VAT the lines refund (refund_tax_amount).
func (r Return) GoodsTaxAmount() (shared.Money, error) {
	total, err := shared.Zero(r.Currency)
	if err != nil {
		return shared.Money{}, err
	}
	for i := range r.items {
		total, err = total.AddChecked(r.items[i].RefundTax())
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}

// ShippingRefundAmount returns the shipping this return refunds, or zero.
func (r Return) ShippingRefundAmount() shared.Money {
	return r.orZero(r.ShippingRefund)
}

// ShippingTaxRefundAmount returns the shipping VAT this return refunds, or
// zero.
func (r Return) ShippingTaxRefundAmount() shared.Money {
	return r.orZero(r.ShippingTaxRefund)
}

// SetShippingRefund records the shipping and shipping VAT this return
// refunds. Both must be in the return currency and non-negative.
func (r *Return) SetShippingRefund(amount, tax shared.Money) error {
	if amount.Currency() != r.Currency || tax.Currency() != r.Currency {
		return errors.New("return: shipping refund currency mismatch")
	}
	if amount.IsNegative() || tax.IsNegative() {
		return errors.New("return: shipping refund must not be negative")
	}
	r.ShippingRefund = amount
	r.ShippingTaxRefund = tax
	return nil
}

// TotalAmount is the refund total sent to the payment provider (D9): the
// lines' net refunds + their VAT + the shipping and shipping VAT refunded
// with this return.
func (r Return) TotalAmount() (shared.Money, error) {
	total, err := r.GoodsAmount()
	if err != nil {
		return shared.Money{}, err
	}
	tax, err := r.GoodsTaxAmount()
	if err != nil {
		return shared.Money{}, err
	}
	for _, m := range []shared.Money{tax, r.ShippingRefundAmount(), r.ShippingTaxRefundAmount()} {
		total, err = total.AddChecked(m)
		if err != nil {
			return shared.Money{}, err
		}
	}
	return total, nil
}

func (r Return) orZero(m shared.Money) shared.Money {
	if m.Currency() == "" {
		if zero, err := shared.Zero(r.Currency); err == nil {
			return zero
		}
	}
	return m
}

// Approve transitions requested → approved.
func (r *Return) Approve() error {
	if r.status != StatusRequested {
		return errors.New("return: can only approve a requested return")
	}
	r.status = StatusApproved
	r.touch()
	return nil
}

// Reject transitions requested → rejected.
func (r *Return) Reject() error {
	if r.status != StatusRequested {
		return errors.New("return: can only reject a requested return")
	}
	r.status = StatusRejected
	r.touch()
	return nil
}

// Cancel transitions requested → cancelled.
func (r *Return) Cancel() error {
	if r.status != StatusRequested {
		return errors.New("return: can only cancel a requested return")
	}
	r.status = StatusCancelled
	r.touch()
	return nil
}

// MarkReceived transitions approved → received without recording restock time.
func (r *Return) MarkReceived() error {
	if r.status != StatusApproved {
		return errors.New("return: can only receive an approved return")
	}
	r.status = StatusReceived
	r.touch()
	return nil
}

// RecordRestocked marks inventory restock completion for a received return.
// Repeated calls are a no-op and preserve the first RestockedAt timestamp.
func (r *Return) RecordRestocked(restockedAt time.Time) error {
	if r.status != StatusReceived {
		return errors.New("return: can only record restock for a received return")
	}
	if r.RestockedAt != nil {
		return nil
	}
	if restockedAt.IsZero() {
		return errors.New("return: restocked_at must not be zero")
	}
	t := restockedAt.UTC()
	r.RestockedAt = &t
	r.touch()
	return nil
}

// MarkRefunded transitions received → refunded.
func (r *Return) MarkRefunded(refundedAt time.Time) error {
	if r.status != StatusReceived {
		return errors.New("return: can only refund a received return")
	}
	if refundedAt.IsZero() {
		return errors.New("return: refunded_at must not be zero")
	}
	r.status = StatusRefunded
	t := refundedAt.UTC()
	r.RefundedAt = &t
	r.touch()
	return nil
}

// SetStatusFromDB restores status when loading from persistence.
func (r *Return) SetStatusFromDB(s string) error {
	status := Status(s)
	if !status.IsValid() {
		return errors.New("return: invalid status from db: " + s)
	}
	r.status = status
	r.storedStatus = status
	return nil
}

// SetItemsFromDB sets items when loading from persistence.
func (r *Return) SetItemsFromDB(items []Item) error {
	if len(items) == 0 {
		return errors.New("return: items must not be empty")
	}
	for i := range items {
		if items[i].UnitPrice.Currency() != r.Currency {
			return errors.New("return: item currency mismatch")
		}
	}
	cp := make([]Item, len(items))
	copy(cp, items)
	r.items = cp
	return nil
}

func (r *Return) touch() {
	r.UpdatedAt = time.Now().UTC()
}
