// Package refund reacts to a payment refunded in full outside the returns
// flow (PR-1925, F27, decision D5).
package refund

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	assignmentapp "github.com/akarso/shopanda/internal/application/assignment"
	downloadapp "github.com/akarso/shopanda/internal/application/download"
	voucherapp "github.com/akarso/shopanda/internal/application/voucher"
	domainDownload "github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	domainVoucher "github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ReasonPaymentRefunded is the revoke / void reason on events and logs.
const ReasonPaymentRefunded = "payment_refunded"

// Log event names.
const (
	// LogRevoked is logged (info) after grants or vouchers changed.
	LogRevoked = "refund.full_refund.revoked"
	// LogRedeemedVouchers is logged (error) when the refunded order has
	// vouchers that were already used. Staff follow up by hand.
	LogRedeemedVouchers = "refund.full_refund.redeemed_vouchers"
)

type paymentFinder interface {
	FindByID(ctx context.Context, id string) (*payment.Payment, error)
}

type orderFinder interface {
	FindByID(ctx context.Context, id string) (*order.Order, error)
}

type txStarter interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// RevokeOnFullRefund handles payment.refunded. payment.refunded is
// published only when a payment moves to refunded, which happens only on a
// full refund (admin refund, Stripe charge.refunded with the whole amount,
// late-payment refund). A partial refund publishes nothing.
//
// The handler revokes every download grant of the order and voids every
// voucher that can still be used, in one transaction under the order's unit
// locks. Fully redeemed vouchers stay redeemed and are logged. Everything
// already revoked or void is skipped, so a repeated event, or an order
// whose lines were already returned, changes nothing. The order status is
// left as it is (there is no refunded order status).
type RevokeOnFullRefund struct {
	payments paymentFinder
	orders   orderFinder
	grants   *downloadapp.Service
	vouchers *voucherapp.Service
	tx       txStarter
	bus      *event.Bus
	log      logger.Logger
}

// NewRevokeOnFullRefund builds the handler. bus may be nil (no events).
func NewRevokeOnFullRefund(
	payments paymentFinder,
	orders orderFinder,
	grants *downloadapp.Service,
	vouchers *voucherapp.Service,
	tx txStarter,
	bus *event.Bus,
	log logger.Logger,
) *RevokeOnFullRefund {
	if payments == nil || orders == nil || grants == nil || vouchers == nil || tx == nil || log == nil {
		panic("refund.NewRevokeOnFullRefund: nil dependency")
	}
	return &RevokeOnFullRefund{
		payments: payments,
		orders:   orders,
		grants:   grants,
		vouchers: vouchers,
		tx:       tx,
		bus:      bus,
		log:      log,
	}
}

// Result is what one call changed.
type Result struct {
	RevokedGrants  []*domainDownload.DownloadGrant
	VoidedVouchers []domainVoucher.Voucher
	// RedeemedVouchers were fully used and left as they are.
	RedeemedVouchers []domainVoucher.Voucher
}

// HandlePaymentRefunded is the payment.refunded event handler.
func (h *RevokeOnFullRefund) HandlePaymentRefunded(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(payment.PaymentStatusChangedData)
	if !ok {
		return fmt.Errorf("refund: unexpected event data type %T", evt.Data)
	}
	if data.NewStatus != payment.StatusRefunded {
		return nil
	}
	_, err := h.RevokeForPayment(ctx, data.PaymentID)
	return err
}

// RevokeForPayment revokes the order's digital goods when the payment is
// refunded. It reloads the payment and does nothing unless its stored
// status is refunded.
func (h *RevokeOnFullRefund) RevokeForPayment(ctx context.Context, paymentID string) (Result, error) {
	paymentID = strings.TrimSpace(paymentID)
	if paymentID == "" {
		return Result{}, fmt.Errorf("refund: payment.refunded missing payment id")
	}
	p, err := h.payments.FindByID(ctx, paymentID)
	if err != nil {
		return Result{}, fmt.Errorf("refund: find payment %s: %w", paymentID, err)
	}
	if p == nil {
		return Result{}, fmt.Errorf("refund: payment %s not found", paymentID)
	}
	if p.Status() != payment.StatusRefunded {
		return Result{}, nil
	}
	o, err := h.orders.FindByID(ctx, p.OrderID)
	if err != nil {
		return Result{}, fmt.Errorf("refund: find order %s: %w", p.OrderID, err)
	}
	if o == nil {
		return Result{}, fmt.Errorf("refund: order %s not found", p.OrderID)
	}

	res, err := h.revokeInTx(ctx, o)
	if err != nil {
		return Result{}, err
	}
	h.publish(ctx, o.ID, res)
	h.report(o.ID, p.ID, res)
	return res, nil
}

func (h *RevokeOnFullRefund) revokeInTx(ctx context.Context, o *order.Order) (Result, error) {
	units := make([]string, 0, len(o.Items()))
	for _, item := range o.Items() {
		units = append(units, domainDownload.OrderItemID(o.ID, item.VariantID))
	}
	tx, err := h.tx.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, fmt.Errorf("refund: begin tx: %w", err)
	}
	defer tx.Rollback()
	// Same unit locks as voucher redeem / issue and return revoke.
	if err := assignmentapp.LockAssignmentUnits(ctx, tx, units...); err != nil {
		return Result{}, err
	}
	var res Result
	grants := h.grants.WithTx(tx)
	for _, unit := range units {
		revoked, err := grants.RevokeForOrderItem(ctx, unit, ReasonPaymentRefunded)
		if err != nil {
			return Result{}, fmt.Errorf("refund: revoke grants %s: %w", unit, err)
		}
		res.RevokedGrants = append(res.RevokedGrants, revoked...)
	}
	voided, err := h.vouchers.WithTx(tx).VoidForRefund(ctx, o.ID)
	if err != nil {
		return Result{}, fmt.Errorf("refund: void vouchers: %w", err)
	}
	res.VoidedVouchers = voided.Voided
	res.RedeemedVouchers = voided.Redeemed
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("refund: commit: %w", err)
	}
	return res, nil
}

func (h *RevokeOnFullRefund) publish(ctx context.Context, orderID string, res Result) {
	if h.bus == nil {
		return
	}
	for _, g := range res.RevokedGrants {
		_ = h.bus.Publish(ctx, event.New(domainDownload.EventDownloadGrantRevoked, "refund.full_refund", domainDownload.GrantRevokedData{
			GrantID:     g.ID,
			OrderItemID: g.OrderItemID,
			CustomerID:  g.CustomerID,
			AssetID:     g.AssetID,
			Reason:      ReasonPaymentRefunded,
		}))
	}
	for _, v := range res.VoidedVouchers {
		_ = h.bus.Publish(ctx, event.New(domainVoucher.EventVoucherVoided, "refund.full_refund", domainVoucher.VoidedData{
			VoucherID:   v.ID,
			OrderID:     orderID,
			OrderItemID: v.OrderItemID,
			Reason:      ReasonPaymentRefunded,
		}))
	}
}

// report logs what changed, and every voucher that was already used
// (fully redeemed and kept, or partly used and now void) so staff can
// follow up.
func (h *RevokeOnFullRefund) report(orderID, paymentID string, res Result) {
	if len(res.RevokedGrants) > 0 || len(res.VoidedVouchers) > 0 {
		h.log.Info(LogRevoked, map[string]interface{}{
			"order_id":        orderID,
			"payment_id":      paymentID,
			"grants_revoked":  len(res.RevokedGrants),
			"vouchers_voided": len(res.VoidedVouchers),
		})
	}
	redeemed := make([]string, 0, len(res.RedeemedVouchers))
	for _, v := range res.RedeemedVouchers {
		redeemed = append(redeemed, v.Code)
	}
	partly := make([]string, 0)
	for _, v := range res.VoidedVouchers {
		if v.RedeemedCount > 0 {
			partly = append(partly, v.Code)
		}
	}
	if len(redeemed) == 0 && len(partly) == 0 {
		return
	}
	h.log.Error(LogRedeemedVouchers, nil, map[string]interface{}{
		"order_id":              orderID,
		"payment_id":            paymentID,
		"redeemed_codes":        redeemed,
		"partly_redeemed_codes": partly,
	})
}
