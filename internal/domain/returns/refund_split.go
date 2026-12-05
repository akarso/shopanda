package returns

import (
	"errors"
	"math/big"

	"github.com/akarso/shopanda/internal/domain/shared"
)

// RefundSplit is how one return refund divides between the card (payment
// provider) and store credit (PR-1929, D10).
type RefundSplit struct {
	Card        int64
	StoreCredit int64
}

// SplitRefund divides a return refund of total by the same split as the
// order payment (D10). grand is the order grand total (goods net + shipping +
// fees + tax), credit the store credit the order used, and prevCard /
// prevCredit what earlier refunded returns of the order sent to each side.
//
// The store credit part uses cumulative rounding: all refunds so far
// (earlier + this one) give back round_half_up(refunded × credit / grand) as
// store credit, so all returns of an order together return exactly credit to
// store credit and grand − credit to the card. The share is clamped to what
// store credit is left and to this refund's total; the card gets the rest.
// Whether the card part fits the payment is the caller's check.
func SplitRefund(total, grand, credit, prevCard, prevCredit int64) (RefundSplit, error) {
	if total < 0 || grand < 0 || credit < 0 || prevCard < 0 || prevCredit < 0 {
		return RefundSplit{}, errors.New("return: refund split: negative amount")
	}
	if credit > grand {
		return RefundSplit{}, errors.New("return: refund split: store credit above the order total")
	}
	if grand == 0 || credit == 0 {
		return RefundSplit{Card: total}, nil
	}
	// refunded = prevCard + prevCredit + total, in big.Int: no overflow.
	refunded := new(big.Int).Add(big.NewInt(prevCard), big.NewInt(prevCredit))
	refunded.Add(refunded, big.NewInt(total))
	// Half-up: floor((2·refunded·credit + grand) / (2·grand)).
	num := new(big.Int).Mul(refunded, big.NewInt(credit))
	num.Mul(num, big.NewInt(2))
	num.Add(num, big.NewInt(grand))
	den := new(big.Int).Mul(big.NewInt(grand), big.NewInt(2))
	target := num.Quo(num, den)

	share := target.Sub(target, big.NewInt(prevCredit))
	if share.Sign() < 0 {
		share.SetInt64(0)
	}
	left := credit - prevCredit
	if left < 0 {
		left = 0
	}
	if share.Cmp(big.NewInt(left)) > 0 {
		share.SetInt64(left)
	}
	if share.Cmp(big.NewInt(total)) > 0 {
		share.SetInt64(total)
	}
	creditShare := share.Int64()
	return RefundSplit{Card: total - creditShare, StoreCredit: creditShare}, nil
}

// CardRefundAmount returns what this return refunded (or will refund) to the
// card, or zero.
func (r Return) CardRefundAmount() shared.Money {
	return r.orZero(r.CardRefund)
}

// StoreCreditRefundAmount returns what this return gave back as store
// credit, or zero.
func (r Return) StoreCreditRefundAmount() shared.Money {
	return r.orZero(r.StoreCreditRefund)
}

// SetRefundSplit records how the refund divides between card and store
// credit (D10). Both must be in the return currency, non-negative, and sum
// to TotalAmount.
func (r *Return) SetRefundSplit(card, storeCredit shared.Money) error {
	if card.Currency() != r.Currency || storeCredit.Currency() != r.Currency {
		return errors.New("return: refund split currency mismatch")
	}
	if card.IsNegative() || storeCredit.IsNegative() {
		return errors.New("return: refund split must not be negative")
	}
	total, err := r.TotalAmount()
	if err != nil {
		return err
	}
	sum, err := card.AddChecked(storeCredit)
	if err != nil {
		return err
	}
	if sum.Amount() != total.Amount() {
		return errors.New("return: refund split does not add up to the refund total")
	}
	r.CardRefund = card
	r.StoreCreditRefund = storeCredit
	return nil
}

// RefundedSplit is how a refunded return divided its refund. A return
// refunded before PR-1929 stored no split (both zero): it went all to the
// card.
func (r Return) RefundedSplit() (RefundSplit, error) {
	card := r.CardRefundAmount().Amount()
	credit := r.StoreCreditRefundAmount().Amount()
	if card != 0 || credit != 0 {
		return RefundSplit{Card: card, StoreCredit: credit}, nil
	}
	total, err := r.TotalAmount()
	if err != nil {
		return RefundSplit{}, err
	}
	return RefundSplit{Card: total.Amount()}, nil
}
