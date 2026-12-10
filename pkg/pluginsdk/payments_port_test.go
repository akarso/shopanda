package pluginsdk_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

type fakePayments struct {
	byID    map[string]*payment.Payment
	calls   []string // "paid:<ref>" or "failed:<reason>"
	outcome string   // returned by ApplyPayment (default "accepted")
	onApply func()   // simulates a concurrent writer
}

var _ pluginsdk.PaymentsBackend = (*fakePayments)(nil)

func (f *fakePayments) FindPayment(_ context.Context, id string) (*payment.Payment, error) {
	if p, ok := f.byID[id]; ok {
		return p, nil
	}
	return nil, apperror.NotFound("payment not found")
}
func (f *fakePayments) ApplyPayment(_ context.Context, _ string, _ *payment.Payment, success bool, detail string) (string, error) {
	if success {
		f.calls = append(f.calls, "paid:"+detail)
	} else {
		f.calls = append(f.calls, "failed:"+detail)
	}
	if f.onApply != nil {
		f.onApply()
	}
	if f.outcome != "" {
		return f.outcome, nil
	}
	return "accepted", nil
}

func newPay(t *testing.T, id string, method payment.PaymentMethod) *payment.Payment {
	t.Helper()
	amount, _ := shared.NewMoney(1500, "PLN")
	p, err := payment.NewPayment(id, "o-"+id, method, amount)
	if err != nil {
		t.Fatal(err)
	}
	return &p
}

// two plugins, each with one payment method; the app has the backend bound.
func paymentsSetup(t *testing.T) (acme, other pluginsdk.PaymentsPort, f *fakePayments) {
	t.Helper()
	app := &plugin.App{}
	f = &fakePayments{byID: map[string]*payment.Payment{
		"mine":   newPay(t, "mine", "acme_pay"),
		"theirs": newPay(t, "theirs", "other_pay"),
	}}
	if err := app.BindPaymentsPort(f); err != nil {
		t.Fatal(err)
	}
	reg := func(name, code string) pluginsdk.PaymentsPort {
		h := pluginsdk.AsHostFor(app, name)
		if err := h.RegisterPaymentMethod(code, extapi.MethodSchema{}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
			return extapi.PaymentResult{}, nil
		}); err != nil {
			t.Fatal(err)
		}
		app.RecordNeedsFor(name, plugin.CapPayments)
		p, ok := h.Payments()
		if !ok {
			t.Fatalf("%s: Payments() unavailable", name)
		}
		return p
	}
	return reg("acme", "acme_pay"), reg("other", "other_pay"), f
}

func TestPaymentsPort_OwnershipIsEnforced(t *testing.T) {
	acme, other, f := paymentsSetup(t)
	ctx := context.Background()
	if err := acme.MarkPaid(ctx, "theirs", "r1", 1500, "PLN"); !pluginsdk.IsNotFound(err) {
		t.Fatalf("MarkPaid foreign = %v", err)
	}
	if err := acme.MarkFailed(ctx, "theirs", "x"); !pluginsdk.IsNotFound(err) {
		t.Fatalf("MarkFailed foreign = %v", err)
	}
	if _, err := other.Get(ctx, "mine"); !pluginsdk.IsNotFound(err) {
		t.Fatalf("Get foreign = %v", err)
	}
	_, foreign := acme.Get(ctx, "theirs")
	_, missing := acme.Get(ctx, "nope")
	if foreign == nil || missing == nil || foreign.Error() != missing.Error() {
		t.Fatalf("foreign=%v missing=%v: must look the same", foreign, missing)
	}
	if err := acme.MarkPaid(ctx, "nope", "r1", 1500, "PLN"); !pluginsdk.IsNotFound(err) {
		t.Fatalf("missing = %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("refused calls reached the backend: %v", f.calls)
	}
	if err := acme.MarkPaid(ctx, "mine", "r1", 1500, "PLN"); err != nil {
		t.Fatal(err)
	}
	v, err := acme.Get(ctx, "mine")
	if err != nil || v.Method != "acme_pay" || v.AmountMinor != 1500 || v.Currency != "PLN" || v.Status != "pending" {
		t.Fatalf("view=%+v err=%v", v, err)
	}
}

func TestPaymentsPort_StateRules(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	ctx := context.Background()
	if err := acme.MarkPaid(ctx, "mine", "", 1500, "PLN"); !pluginsdk.IsValidation(err) {
		t.Fatalf("empty ref = %v", err)
	}
	if err := f.byID["mine"].Complete("r1"); err != nil {
		t.Fatal(err)
	}
	if err := acme.MarkPaid(ctx, "mine", "r1", 1500, "PLN"); err != nil { // same ref: safe repeat
		t.Fatalf("repeat = %v", err)
	}
	if err := acme.MarkPaid(ctx, "mine", "r2", 1500, "PLN"); !pluginsdk.IsConflict(err) {
		t.Fatalf("other ref = %v", err)
	}
	if err := acme.MarkFailed(ctx, "mine", "late"); !pluginsdk.IsConflict(err) {
		t.Fatalf("paid -> failed = %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls=%v", f.calls) // only the same-ref repeat reached the backend
	}
}

func TestPaymentsPort_MarkFailedPassesReason(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	if err := acme.MarkFailed(context.Background(), "mine", "card declined"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "failed:card declined" {
		t.Fatalf("calls=%v", f.calls)
	}
}

func TestPaymentsPort_UnboundFailsClosed(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	app.RecordNeedsFor("acme", plugin.CapPayments)
	if _, ok := h.Payments(); ok {
		t.Fatal("Payments() must be unavailable until bound")
	}
	if err := app.AssertNeedsMet(); err == nil {
		t.Fatal("Need(CapPayments) must fail while unbound")
	}
	// A plugin that did not declare the capability gets no port even when bound.
	_ = app.BindPaymentsPort(&fakePayments{})
	if _, ok := pluginsdk.AsHostFor(app, "undeclared").Payments(); ok {
		t.Fatal("undeclared plugin must not get the port")
	}
}

func TestPaymentsPort_MarkPaidReportsUnsettledOutcomes(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	ctx := context.Background()
	for _, outcome := range []string{"refunded", "refund_unavailable"} {
		f.outcome = outcome
		want := pluginsdk.ErrPaymentRefunded
		if outcome == "refund_unavailable" {
			want = pluginsdk.ErrPaymentNeedsRefund
		}
		if err := acme.MarkPaid(ctx, "mine", "r1", 1500, "PLN"); !errors.Is(err, want) || !pluginsdk.IsConflict(err) {
			t.Fatalf("%s = %v", outcome, err)
		}
	}
	// A failed payment the core could not revive (no late-payment service) stays failed.
	f.outcome = "already_processed"
	if err := f.byID["mine"].Fail(); err != nil {
		t.Fatal(err)
	}
	if err := acme.MarkPaid(ctx, "mine", "r1", 1500, "PLN"); !pluginsdk.IsConflict(err) {
		t.Fatalf("failed and not revived = %v", err)
	}
	// A late payment that revived the order is a success.
	f.outcome = "revived"
	if err := acme.MarkPaid(ctx, "mine", "r1", 1500, "PLN"); err != nil {
		t.Fatalf("revived = %v", err)
	}
}

func TestPaymentsPort_PaidAmountIsRequiredAndChecked(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	ctx := context.Background()
	for _, bad := range []struct {
		minor int64
		cur   string
	}{{1499, "PLN"}, {1500, "EUR"}, {0, ""}} {
		if err := acme.MarkPaid(ctx, "mine", "r1", bad.minor, bad.cur); !pluginsdk.IsValidation(err) {
			t.Fatalf("%+v = %v", bad, err)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("mismatch reached the backend: %v", f.calls)
	}
}

// A repeat on a failed payment reaches the settle service so a lost payment.failed
// can be republished (the settle service dedupes nothing: subscribers are idempotent).
func TestPaymentsPort_MarkFailedRepeatReachesTheService(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	ctx := context.Background()
	if err := acme.MarkFailed(ctx, "mine", "declined"); err != nil {
		t.Fatal(err)
	}
	if err := f.byID["mine"].Fail(); err != nil { // the backend would have failed it
		t.Fatal(err)
	}
	if err := acme.MarkFailed(ctx, "mine", "declined"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("calls=%v, want the repeat to reach the service", f.calls)
	}
}

func TestPaymentsPort_RefundedStatusIsTheTypedError(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	p := f.byID["mine"]
	if err := p.Complete("r1"); err != nil {
		t.Fatal(err)
	}
	if err := p.Refund(); err != nil {
		t.Skipf("payment has no Refund transition: %v", err)
	}
	if err := acme.MarkPaid(context.Background(), "mine", "r1", 1500, "PLN"); !errors.Is(err, pluginsdk.ErrPaymentRefunded) {
		t.Fatalf("err = %v", err)
	}
}

func TestPaymentsPort_LowercaseCurrencyIsAccepted(t *testing.T) {
	acme, _, _ := paymentsSetup(t)
	if err := acme.MarkPaid(context.Background(), "mine", "r1", 1500, " pln "); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestPaymentsPort_OrderNotPayableIsTheNeedsRefundError(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	f.outcome = pluginsdk.OutcomeOrderNotPayable
	if err := acme.MarkPaid(context.Background(), "mine", "r1", 1500, "PLN"); !errors.Is(err, pluginsdk.ErrPaymentNeedsRefund) {
		t.Fatalf("err = %v", err)
	}
}

func TestPaymentsPort_ConcurrentMarkFailedAllSucceed(t *testing.T) {
	port, repo := casSetup(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = port.MarkFailed(context.Background(), "mine", "declined")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d: %v (the payment is failed, as asked)", i, err)
		}
	}
	if repo.p.Status() != payment.StatusFailed {
		t.Fatalf("status = %s", repo.p.Status())
	}
}

func TestPaymentsPort_CoreMethodsAreNotReachable(t *testing.T) {
	acme, _, f := paymentsSetup(t)
	f.byID["stripe"] = newPay(t, "stripe", payment.MethodStripe)
	f.byID["manual"] = newPay(t, "manual", payment.MethodManual)
	for _, id := range []string{"stripe", "manual"} {
		if _, err := acme.Get(context.Background(), id); !pluginsdk.IsNotFound(err) {
			t.Fatalf("Get %s = %v", id, err)
		}
		if err := acme.MarkPaid(context.Background(), id, "r", 1500, "PLN"); !pluginsdk.IsNotFound(err) {
			t.Fatalf("MarkPaid %s = %v", id, err)
		}
	}
}

// Through the real settle service: without a late-payment service a failed payment
// cannot be revived, and MarkPaid must say so instead of returning nil.
func TestPaymentsPort_RealServiceFailedPaymentWithoutLateHandler(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	pay := newPay(t, "mine", "acme_pay")
	if err := pay.Fail(); err != nil {
		t.Fatal(err)
	}
	app := &plugin.App{}
	bus := event.NewBus(log)
	svc := paymentsettle.New(&memPayRepo{p: pay}, bus).WithPaymentSettler(pendingSettler(t, bus, log))
	if err := app.BindPaymentsPort(pluginsdk.NewPaymentsBackend(svc, log)); err != nil {
		t.Fatal(err)
	}
	h := pluginsdk.AsHostFor(app, "acme")
	_ = h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{}, nil
	})
	app.RecordNeedsFor("acme", plugin.CapPayments)
	port, ok := h.Payments()
	if !ok {
		t.Fatal("no port")
	}
	if err := port.MarkPaid(context.Background(), "mine", "r1", 1500, "PLN"); !pluginsdk.IsConflict(err) {
		t.Fatalf("err = %v", err)
	}
}

type memPayRepo struct {
	payment.PaymentRepository
	p *payment.Payment
}

func (r *memPayRepo) FindByID(context.Context, string) (*payment.Payment, error) { return r.p, nil }

// casRepo is an in-memory repository with the same optimistic lock as the Postgres
// one (UpdateStatus compares updated_at) and copy-on-read.
type casRepo struct {
	payment.PaymentRepository
	mu sync.Mutex
	p  payment.Payment
}

func (r *casRepo) FindByID(context.Context, string) (*payment.Payment, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.p
	return &c, nil
}
func (r *casRepo) UpdateStatus(_ context.Context, p *payment.Payment, prev time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.p.UpdatedAt.Equal(prev) {
		return apperror.Conflict("payment was modified concurrently")
	}
	r.p = *p
	return nil
}

func casSetup(t *testing.T) (pluginsdk.PaymentsPort, *casRepo) {
	t.Helper()
	log := logger.NewWithWriter(io.Discard, "error")
	repo := &casRepo{p: *newPay(t, "mine", "acme_pay")}
	bus := event.NewBus(log)
	app := &plugin.App{}
	if err := app.BindPaymentsPort(pluginsdk.NewPaymentsBackend(paymentsettle.New(repo, bus).WithPaymentSettler(pendingSettler(t, bus, log)), log)); err != nil {
		t.Fatal(err)
	}
	h := pluginsdk.AsHostFor(app, "acme")
	_ = h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{}, nil
	})
	app.RecordNeedsFor("acme", plugin.CapPayments)
	port, _ := h.Payments()
	return port, repo
}

func TestPaymentsPort_ConcurrentSameRefAllSucceed(t *testing.T) {
	port, repo := casSetup(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = port.MarkPaid(context.Background(), "mine", "same", 1500, "PLN")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d: %v (a retry of the same ref must succeed)", i, err)
		}
	}
	if repo.p.Status() != payment.StatusCompleted || repo.p.ProviderRef != "same" {
		t.Fatalf("payment=%+v", repo.p)
	}
}

func TestPaymentsPort_ConcurrentDifferentRefsExactlyOneWins(t *testing.T) {
	port, repo := casSetup(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = port.MarkPaid(context.Background(), "mine", fmt.Sprintf("ref-%d", i), 1500, "PLN")
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !pluginsdk.IsConflict(err) {
			t.Fatalf("loser got %v, want a conflict", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d calls succeeded, want exactly one (stored ref %q)", ok, repo.p.ProviderRef)
	}
}

// pendingSettler is an order settler whose order is always pending and always accepts
// the status change (the port needs a settler: without one it fails closed).
func pendingSettler(t *testing.T, bus *event.Bus, log logger.Logger) *orderapp.PaymentSettler {
	t.Helper()
	price, _ := shared.NewMoney(100, "EUR")
	item, err := order.NewItem("v1", "sku", "Thing", 1, price)
	if err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("o1", "cust", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	return orderapp.NewPaymentSettler(pendingOrders{&o}, acceptAll{}, bus, log)
}

type pendingOrders struct{ o *order.Order }

func (r pendingOrders) FindByID(context.Context, string) (*order.Order, error) {
	c := *r.o
	return &c, nil
}

type acceptAll struct{}

func (acceptAll) UpdateStatusIf(context.Context, *order.Order, order.OrderStatus) (bool, error) {
	return true, nil
}
