package refund_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	downloadapp "github.com/akarso/shopanda/internal/application/download"
	"github.com/akarso/shopanda/internal/application/refund"
	voucherapp "github.com/akarso/shopanda/internal/application/voucher"
	"github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/voucher"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// Repository stubs: any call panics (nil embedded interface), so a test
// that reaches them fails loudly.
type noGrants struct{ download.Repository }
type noVouchers struct{ voucher.Repository }

type noOrders struct{}

func (noOrders) FindByID(context.Context, string) (*order.Order, error) {
	return nil, errors.New("orders must not be read")
}

type noTx struct{}

func (noTx) BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error) {
	return nil, errors.New("tx must not start")
}

type onePayment struct{ p *payment.Payment }

func (o onePayment) FindByID(context.Context, string) (*payment.Payment, error) { return o.p, nil }

func newHandler(p *payment.Payment) *refund.RevokeOnFullRefund {
	return refund.NewRevokeOnFullRefund(
		onePayment{p: p},
		noOrders{},
		downloadapp.NewService(noGrants{}, nil),
		voucherapp.NewService(noVouchers{}, nil, nil),
		noTx{},
		nil,
		logger.New("error"),
	)
}

func completedPayment(t *testing.T) *payment.Payment {
	t.Helper()
	p, err := payment.NewPayment("pay-1", "ord-1", payment.MethodStripe, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Complete("pi_1"); err != nil {
		t.Fatal(err)
	}
	return &p
}

func TestHandlePaymentRefunded_IgnoresOtherStatus(t *testing.T) {
	h := newHandler(completedPayment(t))
	evt := event.New(payment.EventPaymentRefunded, "test", payment.PaymentStatusChangedData{
		PaymentID: "pay-1", OrderID: "ord-1", NewStatus: payment.StatusCompleted,
	})
	if err := h.HandlePaymentRefunded(context.Background(), evt); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

// The stored payment decides: an event whose payment is not refunded
// (stale or misrouted) changes nothing.
func TestHandlePaymentRefunded_StoredPaymentNotRefunded_NoOp(t *testing.T) {
	h := newHandler(completedPayment(t))
	evt := event.New(payment.EventPaymentRefunded, "test", payment.PaymentStatusChangedData{
		PaymentID: "pay-1", OrderID: "ord-1", NewStatus: payment.StatusRefunded,
	})
	if err := h.HandlePaymentRefunded(context.Background(), evt); err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
}

func TestHandlePaymentRefunded_WrongData(t *testing.T) {
	h := newHandler(completedPayment(t))
	if err := h.HandlePaymentRefunded(context.Background(), event.New(payment.EventPaymentRefunded, "test", "x")); err == nil {
		t.Fatal("err = nil, want data type error")
	}
}
