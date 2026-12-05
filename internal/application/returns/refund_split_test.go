package returns_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-1929 (F38, D10): a return refund is split between the card and store
// credit like the order payment.

// recordingCredits is an idempotent store credit restorer: a repeated key
// credits once. It fails its first `fails` calls.
type recordingCredits struct {
	fails    int
	calls    int
	byKey    map[string]int64
	customer string
}

func (c *recordingCredits) Restore(_ context.Context, customerID string, amount shared.Money, _, key string) error {
	c.calls++
	if c.fails > 0 {
		c.fails--
		return errors.New("ledger down")
	}
	if c.byKey == nil {
		c.byKey = map[string]int64{}
	}
	c.customer = customerID
	if _, dup := c.byKey[key]; dup {
		return nil
	}
	c.byKey[key] = amount.Amount()
	return nil
}

func (c *recordingCredits) total() int64 {
	var sum int64
	for _, v := range c.byKey {
		sum += v
	}
	return sum
}

// creditOrder is a paid order of qty × unit with discount, net 1000 (no tax,
// no shipping), so G = 1000, with credit store credit applied.
func creditOrder(t *testing.T, customerID string, qty int, unit, discount, credit int64) *order.Order {
	t.Helper()
	item, err := order.NewItem("v1", "SKU-1", "Widget", qty, shared.MustNewMoney(unit, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	if discount > 0 {
		if err := item.SetDiscount(shared.MustNewMoney(discount, "EUR")); err != nil {
			t.Fatalf("SetDiscount: %v", err)
		}
	}
	email := ""
	if customerID == "" {
		email = "guest@example.com"
	}
	ord, err := order.NewOrder("o1", customerID, email, "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.ApplyStoreCredit(shared.MustNewMoney(credit, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	return &ord
}

type splitFixture struct {
	svc      *returnsApp.Service
	refunder *flakyRefunder
	credits  *recordingCredits
	repo     *copyingReturnRepo
	orders   *memOrderRepo
}

// newSplitService wires an order; payAmount < 0 means no payment row (order
// paid wholly by store credit).
func newSplitService(t *testing.T, ord *order.Order, payAmount int64, method payment.PaymentMethod) splitFixture {
	t.Helper()
	payments := &memPaymentRepo{}
	if payAmount >= 0 {
		pay, err := payment.NewPayment("pay1", "o1", method, shared.MustNewMoney(payAmount, "EUR"))
		if err != nil {
			t.Fatalf("NewPayment: %v", err)
		}
		if err := pay.Complete("pi_split"); err != nil {
			t.Fatalf("Complete: %v", err)
		}
		payments.payment = &pay
	}
	f := splitFixture{refunder: &flakyRefunder{}, credits: &recordingCredits{}, repo: newCopyingReturnRepo(),
		orders: &memOrderRepo{order: ord}}
	log := logger.NewWithWriter(io.Discard, "info")
	f.svc = returnsApp.NewService(f.repo, f.orders,
		&memStockRepo{qty: map[string]int{"v1": 0}}, memVariantRepo{}, payments,
		f.refunder, event.NewBus(log), log).
		WithTxStarter(returnsFakeTxDB()).
		WithStoreCredit(f.credits)
	return f
}

func refundSplit(t *testing.T, f splitFixture, qty int) *domainReturns.Return {
	t.Helper()
	id := receivedReturn(t, f.svc, qty)
	ret, err := f.svc.Refund(context.Background(), id)
	if err != nil {
		t.Fatalf("Refund: %v", err)
	}
	return ret
}

func assertSplit(t *testing.T, ret *domainReturns.Return, card, credit int64) {
	t.Helper()
	if got := ret.CardRefundAmount().Amount(); got != card {
		t.Fatalf("card refund = %d, want %d", got, card)
	}
	if got := ret.StoreCreditRefundAmount().Amount(); got != credit {
		t.Fatalf("store credit refund = %d, want %d", got, credit)
	}
}

func sum(xs []int64) int64 {
	var s int64
	for _, x := range xs {
		s += x
	}
	return s
}

func TestRefundSplit_FullReturnSplitsLikePayment(t *testing.T) {
	// G 1000, store credit 400, card 600.
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	ret := refundSplit(t, f, 2)
	assertSplit(t, ret, 600, 400)
	if len(f.refunder.amounts) != 1 || f.refunder.amounts[0] != 600 {
		t.Fatalf("provider amounts = %v, want [600]", f.refunder.amounts)
	}
	if f.credits.byKey["return-refund:"+ret.ID] != 400 || f.credits.customer != "c1" {
		t.Fatalf("store credit = %v to %q, want 400 to c1 under return-refund:<id>", f.credits.byKey, f.credits.customer)
	}
	stored, _ := f.svc.Get(context.Background(), ret.ID)
	assertSplit(t, stored, 600, 400)
}

func TestRefundSplit_TwoHalfReturns(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	assertSplit(t, refundSplit(t, f, 1), 300, 200)
	assertSplit(t, refundSplit(t, f, 1), 300, 200)
	if sum(f.refunder.amounts) != 600 || f.credits.total() != 400 {
		t.Fatalf("card %v, credit %d; want 600 / 400", f.refunder.amounts, f.credits.total())
	}
}

func TestRefundSplit_ThreeReturnsRoundToExactTotals(t *testing.T) {
	// Line 3 × 400 − 200 discount: shares 333 / 333 / 334.
	f := newSplitService(t, creditOrder(t, "c1", 3, 400, 200, 400), 600, payment.MethodStripe)
	assertSplit(t, refundSplit(t, f, 1), 200, 133)
	assertSplit(t, refundSplit(t, f, 1), 200, 133)
	assertSplit(t, refundSplit(t, f, 1), 200, 134)
	if sum(f.refunder.amounts) != 600 || f.credits.total() != 400 {
		t.Fatalf("card %v, credit %d; want 600 / 400", f.refunder.amounts, f.credits.total())
	}

	// Uneven credit (401): rounding still lands on exactly 599 / 401.
	g := newSplitService(t, creditOrder(t, "c1", 3, 400, 200, 401), 599, payment.MethodStripe)
	for i := 0; i < 3; i++ {
		refundSplit(t, g, 1)
	}
	if sum(g.refunder.amounts) != 599 || g.credits.total() != 401 {
		t.Fatalf("card %v, credit %d; want 599 / 401", g.refunder.amounts, g.credits.total())
	}
}

func TestRefundSplit_NoStoreCreditAllCard(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 0), 1000, payment.MethodStripe)
	ret := refundSplit(t, f, 2)
	assertSplit(t, ret, 1000, 0)
	if f.credits.calls != 0 || len(f.refunder.amounts) != 1 || f.refunder.amounts[0] != 1000 {
		t.Fatalf("credit calls %d, provider %v; want 0, [1000]", f.credits.calls, f.refunder.amounts)
	}
}

func TestRefundSplit_PaidWhollyByStoreCredit(t *testing.T) {
	// P = 0: checkout created no payment row.
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 1000), -1, payment.MethodStripe)
	assertSplit(t, refundSplit(t, f, 1), 0, 500)
	assertSplit(t, refundSplit(t, f, 1), 0, 500)
	if len(f.refunder.amounts) != 0 || f.credits.total() != 1000 {
		t.Fatalf("provider %v, credit %d; want none, 1000", f.refunder.amounts, f.credits.total())
	}
}

func TestRefundSplit_RetryAfterCreditFailure(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	id := receivedReturn(t, f.svc, 2)
	ctx := context.Background()

	f.credits.fails = 1
	if _, err := f.svc.Refund(ctx, id); err == nil {
		t.Fatal("Refund with a failing store credit: want error")
	}
	if got := storedStatus(t, f.svc, id); got != domainReturns.StatusReceived {
		t.Fatalf("status after credit failure = %s, want received", got)
	}
	ret, err := f.svc.Refund(ctx, id)
	if err != nil {
		t.Fatalf("Refund retry: %v", err)
	}
	assertSplit(t, ret, 600, 400)
	if len(f.refunder.refs) != 2 || f.refunder.refs[0] != id || f.refunder.refs[1] != id ||
		f.refunder.amounts[0] != 600 || f.refunder.amounts[1] != 600 {
		t.Fatalf("provider refs %v amounts %v; want the return id twice with 600", f.refunder.refs, f.refunder.amounts)
	}
	if len(f.credits.byKey) != 1 || f.credits.total() != 400 {
		t.Fatalf("store credit %v, want 400 once", f.credits.byKey)
	}
}

func TestRefundSplit_CommitFailureRetryCreditsOnce(t *testing.T) {
	ord := creditOrder(t, "c1", 2, 500, 0, 400)
	f := newSplitService(t, ord, 600, payment.MethodStripe)
	repo := &failingUpdateRepo{copyingReturnRepo: f.repo}
	log := logger.NewWithWriter(io.Discard, "info")
	pay, _ := payment.NewPayment("pay1", "o1", payment.MethodStripe, shared.MustNewMoney(600, "EUR"))
	_ = pay.Complete("pi_split")
	svc := returnsApp.NewService(repo, &memOrderRepo{order: ord}, &memStockRepo{qty: map[string]int{"v1": 0}},
		memVariantRepo{}, &memPaymentRepo{payment: &pay}, f.refunder, event.NewBus(log), log).
		WithTxStarter(returnsFakeTxDB()).WithStoreCredit(f.credits)
	id := receivedReturn(t, svc, 2)

	repo.fails = 1
	if _, err := svc.Refund(context.Background(), id); err == nil {
		t.Fatal("Refund with a failing commit: want error")
	}
	if _, err := svc.Refund(context.Background(), id); err != nil {
		t.Fatalf("Refund retry: %v", err)
	}
	if f.credits.calls != 2 || f.credits.total() != 400 {
		t.Fatalf("credit calls %d total %d; want 2 calls, 400 credited once", f.credits.calls, f.credits.total())
	}
}

func TestRefundSplit_EarlierPrePRReturnCountsAsAllCard(t *testing.T) {
	// Line 2 × 500, G 1000, credit 400, card 600. A return refunded before
	// PR-1929 sent 500 all to the card (no split stored).
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	ctx := context.Background()
	oldID := receivedReturn(t, f.svc, 1)
	old, err := f.repo.FindByID(ctx, oldID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if err := old.MarkRefunded(time.Now()); err != nil {
		t.Fatalf("MarkRefunded: %v", err)
	}
	if err := f.repo.Update(ctx, old); err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Cumulative target 400 credit; card left 100: 100 card + 400 credit.
	ret := refundSplit(t, f, 1)
	assertSplit(t, ret, 100, 400)
	if f.refunder.amounts[0] != 100 {
		t.Fatalf("provider amounts = %v, want [100]", f.refunder.amounts)
	}
}

func TestRefundSplit_GuestOrderWithCreditRefused(t *testing.T) {
	// The return is filed while the order has a customer; the refund then
	// sees a guest order with store credit (no account to credit).
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodStripe)
	id := receivedReturn(t, f.svc, 2)
	f.orders.order = creditOrder(t, "", 2, 500, 0, 400)
	if _, err := f.svc.Refund(context.Background(), id); err == nil || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("guest Refund: err = %v, want validation error", err)
	}
	if len(f.refunder.amounts) != 0 || f.credits.calls != 0 {
		t.Fatalf("money moved: provider %v, credit calls %d", f.refunder.amounts, f.credits.calls)
	}
}

func TestRefundSplit_ManualPaymentStillIssuesCredit(t *testing.T) {
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 600, payment.MethodManual)
	ret := refundSplit(t, f, 2)
	assertSplit(t, ret, 600, 400)
	if len(f.refunder.amounts) != 0 || f.credits.total() != 400 {
		t.Fatalf("provider %v, credit %d; want none, 400", f.refunder.amounts, f.credits.total())
	}
}

func TestRefundSplit_CardOverRefundStillRefused(t *testing.T) {
	// Payment recorded 500 though the order split says 600 to the card.
	f := newSplitService(t, creditOrder(t, "c1", 2, 500, 0, 400), 500, payment.MethodStripe)
	id := receivedReturn(t, f.svc, 2)
	if _, err := f.svc.Refund(context.Background(), id); err == nil || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("Refund: err = %v, want validation error", err)
	}
	if len(f.refunder.amounts) != 0 || f.credits.calls != 0 {
		t.Fatalf("money moved: provider %v, credit calls %d", f.refunder.amounts, f.credits.calls)
	}
}
