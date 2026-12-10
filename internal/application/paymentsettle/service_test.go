package paymentsettle_test

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type repo struct {
	payment.PaymentRepository
	byID      map[string]*payment.Payment
	updates   int
	updateErr error
}

func (r *repo) FindByID(_ context.Context, id string) (*payment.Payment, error) {
	return r.byID[id], nil
}
func (r *repo) UpdateStatus(_ context.Context, p *payment.Payment, _ time.Time) error {
	if r.updateErr != nil {
		return r.updateErr
	}
	r.updates++
	return nil
}

func setup(t *testing.T) (*paymentsettle.Service, *repo, *payment.Payment, *[]string) {
	t.Helper()
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	var events []string
	for _, name := range []string{payment.EventPaymentCompleted, payment.EventPaymentFailed} {
		name := name
		bus.On(name, func(_ context.Context, e event.Event) error { events = append(events, name); return nil })
	}
	amount, _ := shared.NewMoney(100, "PLN")
	p, err := payment.NewPayment("p1", "o1", "example_invoice", amount)
	if err != nil {
		t.Fatal(err)
	}
	r := &repo{byID: map[string]*payment.Payment{"p1": &p}}
	return paymentsettle.New(r, bus), r, &p, &events
}

func TestApply_PendingSuccessIsAccepted(t *testing.T) {
	s, r, p, events := setup(t)
	out, err := s.Apply(context.Background(), "test", p, true, "ref-1")
	if err != nil || out != paymentsettle.OutcomeAccepted {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if p.Status() != payment.StatusCompleted || p.ProviderRef != "ref-1" || r.updates != 1 {
		t.Fatalf("payment=%+v updates=%d", p, r.updates)
	}
	if len(*events) != 1 || (*events)[0] != payment.EventPaymentCompleted {
		t.Fatalf("events=%v", *events)
	}
}

func TestApply_RepeatIsAlreadyProcessed(t *testing.T) {
	s, r, p, _ := setup(t)
	if _, err := s.Apply(context.Background(), "test", p, true, "ref-1"); err != nil {
		t.Fatal(err)
	}
	out, err := s.Apply(context.Background(), "test", p, true, "ref-1")
	if err != nil || out != paymentsettle.OutcomeAlreadyProcessed || r.updates != 1 {
		t.Fatalf("out=%q err=%v updates=%d", out, err, r.updates)
	}
}

func TestApply_FailedThenFailedRepublishes(t *testing.T) {
	s, _, p, events := setup(t)
	if out, err := s.Apply(context.Background(), "test", p, false, ""); err != nil || out != paymentsettle.OutcomeAccepted {
		t.Fatalf("first: %q %v", out, err)
	}
	if out, err := s.Apply(context.Background(), "test", p, false, ""); err != nil || out != paymentsettle.OutcomeAlreadyProcessed {
		t.Fatalf("second: %q %v", out, err)
	}
	if len(*events) != 2 { // the retry heals a lost payment.failed
		t.Fatalf("events=%v", *events)
	}
}

func TestApply_LateSuccessWithoutLatePaymentIsAlreadyProcessed(t *testing.T) {
	s, _, p, _ := setup(t)
	_, _ = s.Apply(context.Background(), "test", p, false, "")
	out, err := s.Apply(context.Background(), "test", p, true, "ref-late")
	if err != nil || out != paymentsettle.OutcomeAlreadyProcessed || p.Status() != payment.StatusFailed {
		t.Fatalf("out=%q err=%v status=%s", out, err, p.Status())
	}
}

func TestFind_MissingIsNotFound(t *testing.T) {
	s, _, _, _ := setup(t)
	if _, err := s.Find(context.Background(), "nope"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("err=%v", err)
	}
}

func TestApply_UpdateConflictIsReturnedAndSendsNoEvent(t *testing.T) {
	s, r, p, events := setup(t)
	r.updateErr = apperror.Conflict("stale")
	if _, err := s.Apply(context.Background(), "test", p, true, "ref-1"); !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("err=%v", err)
	}
	if len(*events) != 0 {
		t.Fatalf("events=%v", *events)
	}
}

func TestApply_CompletedEventFailureDoesNotFailTheCall(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	bus.On(payment.EventPaymentCompleted, func(context.Context, event.Event) error { return errors.New("subscriber down") })
	amount, _ := shared.NewMoney(100, "PLN")
	p, _ := payment.NewPayment("p1", "o1", "example_invoice", amount)
	s := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p1": &p}}, bus)
	if out, err := s.Apply(context.Background(), "test", &p, true, "ref-1"); err != nil || out != paymentsettle.OutcomeAccepted {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

type orderReader struct{ o *order.Order }

func (r orderReader) FindByID(context.Context, string) (*order.Order, error) { return r.o, nil }

// noStatusWriter accepts every conditional status update (orders the settler cannot
// pay are never written).
type noStatusWriter struct{}

func (noStatusWriter) UpdateStatusIf(context.Context, *order.Order, order.OrderStatus) (bool, error) {
	return true, nil
}

func TestApplyResult_CancelledOrderIsNotPayable(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	price, _ := shared.NewMoney(100, "PLN")
	item, err := order.NewItem("v1", "sku", "Thing", 1, price)
	if err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("o1", "cust", "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Cancel(); err != nil {
		t.Fatal(err)
	}
	amount, _ := shared.NewMoney(100, "PLN")
	p, _ := payment.NewPayment("p1", "o1", "example_invoice", amount)
	s := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p1": &p}}, bus).
		WithPaymentSettler(orderapp.NewPaymentSettler(orderReader{&o}, noStatusWriter{}, bus, log))
	res, err := s.ApplyResult(context.Background(), "test", &p, true, "ref-1")
	if err != nil || !res.OrderNotPayable || res.Outcome != paymentsettle.OutcomeAccepted {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	// The webhook-facing Apply is unchanged: still "accepted".
	p2, _ := payment.NewPayment("p2", "o1", "example_invoice", amount)
	s2 := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p2": &p2}}, bus).
		WithPaymentSettler(orderapp.NewPaymentSettler(orderReader{&o}, noStatusWriter{}, bus, log))
	if out, err := s2.Apply(context.Background(), "test", &p2, true, "ref-2"); err != nil || out != paymentsettle.OutcomeAccepted {
		t.Fatalf("webhook outcome = %q %v", out, err)
	}
}

// A payment.failed lost after the status was saved is republished by the repeat.
func TestApply_FailedPublishIsRetriedByTheRepeat(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	delivered, fail := 0, true
	bus.On(payment.EventPaymentFailed, func(context.Context, event.Event) error {
		if fail {
			return errors.New("subscriber down")
		}
		delivered++
		return nil
	})
	amount, _ := shared.NewMoney(100, "PLN")
	p, _ := payment.NewPayment("p1", "o1", "example_invoice", amount)
	s := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p1": &p}}, bus)
	if _, err := s.Apply(context.Background(), "test", &p, false, ""); err == nil {
		t.Fatal("a failing payment.failed subscriber must surface")
	}
	if p.Status() != payment.StatusFailed {
		t.Fatalf("status = %s", p.Status())
	}
	fail = false
	if out, err := s.Apply(context.Background(), "test", &p, false, ""); err != nil || out != paymentsettle.OutcomeAlreadyProcessed || delivered != 1 {
		t.Fatalf("repeat: out=%q err=%v delivered=%d", out, err, delivered)
	}
}

type noRevive struct{}

func (noRevive) ReviveForLatePayment(context.Context, order.LatePaymentRevival) (order.LatePaymentRevivalResult, error) {
	return order.LatePaymentRevivalResult{}, errors.New("must not revive a cancelled order")
}

// A failed payment paid late on a cancelled order: the payment completes through the
// no-revive path, but the order cannot take the money, which must be reported.
func TestApplyResult_LatePaymentOnCancelledOrderIsNotPayable(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	price, _ := shared.NewMoney(100, "PLN")
	item, _ := order.NewItem("v1", "sku", "Thing", 1, price)
	o, err := order.NewOrder("o1", "cust", "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Cancel(); err != nil {
		t.Fatal(err)
	}
	p, _ := payment.NewPayment("p1", "o1", "example_invoice", price)
	if err := p.Fail(); err != nil {
		t.Fatal(err)
	}
	r := &repo{byID: map[string]*payment.Payment{"p1": &p}}
	settler := orderapp.NewPaymentSettler(orderReader{&o}, noStatusWriter{}, bus, log)
	late := checkout.NewLatePayment(r, orderReader{&o}, noRevive{}, settler, nil, bus, log)
	s := paymentsettle.New(r, bus).WithPaymentSettler(settler).WithLatePayment(late)
	res, err := s.ApplyResult(context.Background(), "test", &p, true, "ref-late")
	if err != nil || !res.OrderNotPayable {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func orderIn(t *testing.T, status order.OrderStatus) *order.Order {
	t.Helper()
	price, _ := shared.NewMoney(100, "PLN")
	item, _ := order.NewItem("v1", "sku", "Thing", 1, price)
	o, err := order.NewOrder("o1", "cust", "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := o.SetStatusFromDB(string(status)); err != nil {
		t.Fatal(err)
	}
	return &o
}

// Money is "unplaced" for every order the settler cannot pay, not only cancelled
// and failed; an already paid order is a double payment for a first completion but
// normal for a repeat of the payment that paid it.
func TestApplyResult_UnplacedMoneyFollowsSettlePayableStatuses(t *testing.T) {
	price, _ := shared.NewMoney(100, "PLN")
	cases := []struct {
		status  order.OrderStatus
		payment string // pending | failed | completed
		want    bool
	}{
		{order.OrderStatusPending, "pending", false},
		{order.OrderStatusConfirmed, "pending", false},
		{order.OrderStatusPaid, "pending", true},    // another payment paid it
		{order.OrderStatusPaid, "failed", true},     // late payment, order paid by another
		{order.OrderStatusPaid, "completed", false}, // repeat of the paying payment
		{order.OrderStatusCancelled, "failed", true},
	}
	for _, c := range cases {
		c := c
		t.Run(string(c.status)+"/"+c.payment, func(t *testing.T) {
			log := logger.NewWithWriter(io.Discard, "error")
			bus := event.NewBus(log)
			o := orderIn(t, c.status)
			p, _ := payment.NewPayment("p1", "o1", "example_invoice", price)
			switch c.payment {
			case "failed":
				if err := p.Fail(); err != nil {
					t.Fatal(err)
				}
			case "completed":
				if err := p.Complete("r"); err != nil {
					t.Fatal(err)
				}
			}
			r := &repo{byID: map[string]*payment.Payment{"p1": &p}}
			settler := orderapp.NewPaymentSettler(orderReader{o}, noStatusWriter{}, bus, log)
			late := checkout.NewLatePayment(r, orderReader{o}, noRevive{}, settler, nil, bus, log)
			s := paymentsettle.New(r, bus).WithPaymentSettler(settler).WithLatePayment(late)
			res, err := s.ApplyResult(context.Background(), "test", &p, true, "r")
			if err != nil || res.OrderNotPayable != c.want {
				t.Fatalf("res=%+v err=%v want %v", res, err, c.want)
			}
		})
	}
}

type missingOrders struct{}

func (missingOrders) FindByID(context.Context, string) (*order.Order, error) { return nil, nil }

func TestApplyResult_MissingOrderIsUnplaced(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	price, _ := shared.NewMoney(100, "PLN")
	p, _ := payment.NewPayment("p1", "o1", "example_invoice", price)
	s := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p1": &p}}, bus).
		WithPaymentSettler(orderapp.NewPaymentSettler(missingOrders{}, noStatusWriter{}, bus, log))
	res, err := s.ApplyResult(context.Background(), "test", &p, true, "r")
	if err != nil || !res.OrderNotPayable {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	// The webhook-facing Apply does not judge it.
	p2, _ := payment.NewPayment("p2", "o1", "example_invoice", price)
	if out, err := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p2": &p2}}, bus).Apply(context.Background(), "test", &p2, true, "r"); err != nil || out != paymentsettle.OutcomeAccepted {
		t.Fatalf("apply: %q %v", out, err)
	}
}

func TestApplyResult_WithoutSettlerFailsClosed(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	price, _ := shared.NewMoney(100, "PLN")
	p, _ := payment.NewPayment("p1", "o1", "example_invoice", price)
	s := paymentsettle.New(&repo{byID: map[string]*payment.Payment{"p1": &p}}, event.NewBus(log))
	if _, err := s.ApplyResult(context.Background(), "test", &p, true, "r"); err == nil {
		t.Fatal("expected an error without an order settler")
	}
}

// unplaced treats every status but pending/confirmed as unable to take money. If a
// new order status is added this fails, so someone decides on purpose how plugin
// payments behave for it (and extends the matrix above).
func TestOrderStatusesAreTheKnownFive(t *testing.T) {
	var o order.Order
	for _, s := range []string{"pending", "confirmed", "paid", "cancelled", "failed"} {
		if err := o.SetStatusFromDB(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	for _, s := range []string{"shipped", "delivered", "refunded", "completed", "processing"} {
		if err := o.SetStatusFromDB(s); err == nil {
			t.Fatalf("order status %q now exists. Decide: can an order in it take money? Only pending/confirmed can today; any other status is reported to plugins as money that needs a refund (Service.unplaced and Settle). Then add it to the matrix test and to this list", s)
		}
	}
}
