package returns_test

import (
	"context"
	"errors"
	"io"
	"testing"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/payment"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-1921 (F09): the provider is called before the return is marked
// refunded, and a failed refund can be retried.

// flakyRefunder fails its first `fails` calls and records every call.
type flakyRefunder struct {
	fails   int
	amounts []int64
	refs    []string
}

func (r *flakyRefunder) Refund(_ context.Context, _ string, amount int64, _, reference string) (payment.RefundResult, error) {
	r.amounts = append(r.amounts, amount)
	r.refs = append(r.refs, reference)
	if r.fails > 0 {
		r.fails--
		return payment.RefundResult{}, errors.New("provider unavailable")
	}
	return payment.RefundResult{ProviderRef: "re_retry"}, nil
}

// copyingReturnRepo returns copies, like a database read: a change made in
// memory is stored only by Update. memReturnRepo hands out its own pointer.
type copyingReturnRepo struct {
	*memReturnRepo
}

func newCopyingReturnRepo() *copyingReturnRepo {
	return &copyingReturnRepo{memReturnRepo: newMemReturnRepo()}
}

func (r *copyingReturnRepo) FindByID(ctx context.Context, id string) (*domainReturns.Return, error) {
	ret, err := r.memReturnRepo.FindByID(ctx, id)
	if err != nil || ret == nil {
		return ret, err
	}
	cp := *ret
	return &cp, nil
}

// failingUpdateRepo fails its next `fails` Update calls (a lost commit).
type failingUpdateRepo struct {
	*copyingReturnRepo
	fails int
}

func (r *failingUpdateRepo) Update(ctx context.Context, ret *domainReturns.Return) error {
	if r.fails > 0 {
		r.fails--
		return errors.New("db down")
	}
	return r.copyingReturnRepo.Update(ctx, ret)
}

func newRetryService(t *testing.T, returns domainReturns.Repository, payAmount int64, method payment.PaymentMethod, refunder payment.Refunder) *returnsApp.Service {
	t.Helper()
	pay, err := payment.NewPayment("pay1", "o1", method, shared.MustNewMoney(payAmount, "EUR"))
	if err != nil {
		t.Fatalf("NewPayment: %v", err)
	}
	if err := pay.Complete("pi_retry"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	log := logger.NewWithWriter(io.Discard, "info")
	return returnsApp.NewService(returns, &memOrderRepo{order: discountedPaidOrder(t)},
		&memStockRepo{qty: map[string]int{"v1": 0}}, memVariantRepo{}, &memPaymentRepo{payment: &pay},
		refunder, event.NewBus(log), log).WithTxStarter(returnsFakeTxDB())
}

// receivedReturn files, approves and receives a return of qty units of v1.
func receivedReturn(t *testing.T, svc *returnsApp.Service, qty int) string {
	t.Helper()
	ctx := context.Background()
	ret, err := svc.RequestReturn(ctx, "o1", "c1", "damaged", []returnsApp.RequestLine{{VariantID: "v1", Quantity: qty}})
	if err != nil {
		t.Fatalf("RequestReturn: %v", err)
	}
	if _, err := svc.Approve(ctx, ret.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if _, err := svc.Receive(ctx, ret.ID); err != nil {
		t.Fatalf("Receive: %v", err)
	}
	return ret.ID
}

func storedStatus(t *testing.T, svc *returnsApp.Service, id string) domainReturns.Status {
	t.Helper()
	ret, err := svc.Get(context.Background(), id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return ret.Status()
}

func TestRefund_ProviderFailureLeavesReturnReceivedAndRetrySucceeds(t *testing.T) {
	refunder := &flakyRefunder{fails: 1}
	svc := newRetryService(t, newCopyingReturnRepo(), 1000, payment.MethodStripe, refunder)
	id := receivedReturn(t, svc, 1)
	ctx := context.Background()

	if _, err := svc.Refund(ctx, id); err == nil {
		t.Fatal("Refund with a failing provider: want error")
	}
	if got := storedStatus(t, svc, id); got != domainReturns.StatusReceived {
		t.Fatalf("status after provider failure = %s, want received", got)
	}

	ret, err := svc.Refund(ctx, id)
	if err != nil {
		t.Fatalf("Refund retry: %v", err)
	}
	if ret.Status() != domainReturns.StatusRefunded || storedStatus(t, svc, id) != domainReturns.StatusRefunded {
		t.Fatalf("status after retry = %s, want refunded", ret.Status())
	}
	// A further call is a no-op: the money went out once.
	if _, err := svc.Refund(ctx, id); err != nil {
		t.Fatalf("Refund after success: %v", err)
	}
	if len(refunder.amounts) != 2 {
		t.Fatalf("provider calls = %d, want 2 (failed + retry)", len(refunder.amounts))
	}
}

func TestRefund_CommitFailureAfterProviderRetriesWithSameReference(t *testing.T) {
	repo := &failingUpdateRepo{copyingReturnRepo: newCopyingReturnRepo()}
	refunder := &flakyRefunder{}
	svc := newRetryService(t, repo, 1000, payment.MethodStripe, refunder)
	id := receivedReturn(t, svc, 1)
	ctx := context.Background()

	repo.fails = 1
	if _, err := svc.Refund(ctx, id); err == nil {
		t.Fatal("Refund with a failing commit: want error")
	}
	if got := storedStatus(t, svc, id); got != domainReturns.StatusReceived {
		t.Fatalf("status after commit failure = %s, want received", got)
	}
	if _, err := svc.Refund(ctx, id); err != nil {
		t.Fatalf("Refund retry: %v", err)
	}
	if storedStatus(t, svc, id) != domainReturns.StatusRefunded {
		t.Fatal("status after retry: want refunded")
	}
	if len(refunder.refs) != 2 || refunder.refs[0] != id || refunder.refs[1] != id {
		t.Fatalf("provider references = %v, want the return id %s twice", refunder.refs, id)
	}
	if refunder.amounts[0] != refunder.amounts[1] {
		t.Fatalf("provider amounts = %v, want the same amount on retry", refunder.amounts)
	}
}

func TestRefund_LargerThanCaptureRefused(t *testing.T) {
	// Order line net 1000; the card captured 500 (store credit paid the rest).
	refunder := &flakyRefunder{}
	svc := newRetryService(t, newCopyingReturnRepo(), 500, payment.MethodStripe, refunder)
	id := receivedReturn(t, svc, 3)

	_, err := svc.Refund(context.Background(), id)
	if err == nil || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("Refund of 1000 on a 500 capture: err = %v, want validation error", err)
	}
	if len(refunder.amounts) != 0 {
		t.Fatalf("provider called %d times, want 0", len(refunder.amounts))
	}
	if got := storedStatus(t, svc, id); got != domainReturns.StatusReceived {
		t.Fatalf("status = %s, want received", got)
	}
}

func TestRefund_EarlierRefundsCountAgainstCapture(t *testing.T) {
	// Capture 600: the first unit (333) fits, the second (333) would exceed
	// what is left (267).
	refunder := &flakyRefunder{}
	svc := newRetryService(t, newCopyingReturnRepo(), 600, payment.MethodStripe, refunder)
	ctx := context.Background()
	first := receivedReturn(t, svc, 1)
	if _, err := svc.Refund(ctx, first); err != nil {
		t.Fatalf("first Refund: %v", err)
	}
	second := receivedReturn(t, svc, 1)
	if _, err := svc.Refund(ctx, second); err == nil || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("second Refund: err = %v, want validation error", err)
	}
	if len(refunder.amounts) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(refunder.amounts))
	}
}

func TestRefund_ManualPaymentMarkedRefundedWithoutProvider(t *testing.T) {
	// A Stripe refunder is wired, but the order was paid manually: the money
	// is returned offline and Stripe is not called.
	refunder := &flakyRefunder{}
	svc := newRetryService(t, newCopyingReturnRepo(), 1000, payment.MethodManual, refunder)
	id := receivedReturn(t, svc, 1)
	ret, err := svc.Refund(context.Background(), id)
	if err != nil {
		t.Fatalf("Refund: %v", err)
	}
	if ret.Status() != domainReturns.StatusRefunded || len(refunder.amounts) != 0 {
		t.Fatalf("status = %s, provider calls = %d; want refunded, 0", ret.Status(), len(refunder.amounts))
	}
}

func TestRefund_DefaultLookupRefusesStripeWithoutRefunder(t *testing.T) {
	svc := newRetryService(t, newCopyingReturnRepo(), 1000, payment.MethodStripe, nil)
	id := receivedReturn(t, svc, 1)
	if _, err := svc.Refund(context.Background(), id); !apperror.Is(err, apperror.CodeUnavailable) {
		t.Fatalf("expected unavailable Stripe refunder, got %v", err)
	}
	if got := storedStatus(t, svc, id); got != domainReturns.StatusReceived {
		t.Fatalf("return status = %s, want received", got)
	}
}

func TestWithRefunders_RejectsNilLookup(t *testing.T) {
	svc := newRetryService(t, newCopyingReturnRepo(), 1000, payment.MethodStripe, nil)
	defer func() {
		if recover() == nil {
			t.Fatal("accepted a nil refund lookup")
		}
	}()
	svc.WithRefunders(nil)
}
