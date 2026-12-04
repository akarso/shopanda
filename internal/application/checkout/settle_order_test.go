package checkout_test

import (
	"context"
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/application/checkout"
	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
)

// statefulOrderRepo stores a copy of the saved order and applies status
// writes with the same compare-and-set rule as postgres (PR-1902).
type statefulOrderRepo struct {
	mockOrderRepo
	casErr error
}

func (r *statefulOrderRepo) Save(ctx context.Context, o *order.Order) error {
	cp := *o
	return r.mockOrderRepo.Save(ctx, &cp)
}

func (r *statefulOrderRepo) FindByID(_ context.Context, orderID string) (*order.Order, error) {
	if r.saved == nil || r.saved.ID != orderID {
		return nil, nil
	}
	cp := *r.saved
	return &cp, nil
}

func (r *statefulOrderRepo) UpdateStatusIf(_ context.Context, o *order.Order, expected order.OrderStatus) (bool, error) {
	if r.casErr != nil {
		return false, r.casErr
	}
	if r.saved == nil || r.saved.ID != o.ID || r.saved.Status() != expected {
		return false, nil
	}
	cp := *o
	r.saved = &cp
	return true, nil
}

func (r *statefulOrderRepo) storedStatus(t *testing.T, orderID string) order.OrderStatus {
	t.Helper()
	o, err := r.FindByID(context.Background(), orderID)
	if err != nil || o == nil {
		t.Fatalf("FindByID(%s) = %v, %v", orderID, o, err)
	}
	return o.Status()
}

func paidEvents(bus *event.Bus) *[]order.OrderStatusChangedData {
	var got []order.OrderStatusChangedData
	bus.On(order.EventOrderPaid, func(_ context.Context, evt event.Event) error {
		got = append(got, evt.Data.(order.OrderStatusChangedData))
		return nil
	})
	return &got
}

func TestWorkflow_ManualPaySuccessMarksOrderPaid(t *testing.T) {
	orders := &statefulOrderRepo{}
	bus := testBus(t)
	paid := paidEvents(bus)
	settler := orderapp.NewPaymentSettler(orders, orders, bus, testLogger())

	create := checkout.NewCreateOrderStep(orders, &mockVariantRepo037{variants: variantMap037("v1")}, nil, nil, idleProducts(), idleComponents(), idlePrices())
	pay := checkout.NewInitiatePaymentStep(
		paymentRegistryWith(&mockPaymentProvider047{
			method: payment.MethodManual,
			result: payment.ProviderResult{ProviderRef: "manual:pay-1", Success: true},
		}),
		&mockPaymentRepo047{},
	).WithEventBus(bus).WithPaymentSettler(settler)
	wf := checkout.NewWorkflow([]checkout.Step{create, pay}, bus, testLogger())

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	attachCreateOrderInput(cctx)
	cctx.Input.PaymentMethod = string(payment.MethodManual)
	cctx.Cart = cartWithItems037(t, "cust-1", "v1")
	cctx.SetMeta("pricing", pricingContext037(t, "v1"))

	if err := wf.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := orders.storedStatus(t, cctx.Order.ID); got != order.OrderStatusPaid {
		t.Fatalf("stored order status = %q, want paid", got)
	}
	if cctx.Order.Status() != order.OrderStatusPaid {
		t.Fatalf("checkout context order status = %q, want paid", cctx.Order.Status())
	}
	if len(*paid) != 1 || (*paid)[0].OldStatus != string(order.OrderStatusPending) {
		t.Fatalf("order.paid events = %+v, want one pending → paid", *paid)
	}
}

func TestInitiatePaymentStep_ZeroPayableMarksOrderPaid(t *testing.T) {
	item, err := order.NewItem("v1", "SKU-v1", "Free", 1, shared.MustNewMoney(0, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder(id.New(), "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	orders := &statefulOrderRepo{}
	if err := orders.Save(context.Background(), &o); err != nil {
		t.Fatalf("Save: %v", err)
	}
	bus := testBus(t)
	paid := paidEvents(bus)
	step := checkout.NewInitiatePaymentStep(
		paymentRegistryWith(&mockPaymentProvider047{method: payment.MethodManual}),
		&mockPaymentRepo047{},
	).WithPaymentSettler(orderapp.NewPaymentSettler(orders, orders, bus, testLogger()))

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Order = &o
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := orders.storedStatus(t, o.ID); got != order.OrderStatusPaid {
		t.Fatalf("stored order status = %q, want paid", got)
	}
	// Retry of the already-paid branch republishes without error.
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("retry Execute: %v", err)
	}
	if len(*paid) != 2 {
		t.Fatalf("order.paid count = %d, want 2", len(*paid))
	}
	if (*paid)[0].OldStatus != string(order.OrderStatusPending) || (*paid)[1].OldStatus != string(order.OrderStatusPaid) {
		t.Fatalf("order.paid events = %+v, want pending then paid", *paid)
	}
}

func TestInitiatePaymentStep_PendingStripeLeavesOrderPending(t *testing.T) {
	orders := &statefulOrderRepo{}
	o := orderForCheckout047(t)
	if err := orders.Save(context.Background(), o); err != nil {
		t.Fatalf("Save: %v", err)
	}
	bus := testBus(t)
	paid := paidEvents(bus)
	step := checkout.NewInitiatePaymentStep(
		paymentRegistryWith(&mockPaymentProvider047{
			method: payment.MethodStripe,
			result: payment.ProviderResult{ProviderRef: "pi_1", Pending: true, ClientSecret: "sec"},
		}),
		&mockPaymentRepo047{},
	).WithPaymentSettler(orderapp.NewPaymentSettler(orders, orders, bus, testLogger()))

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Input.PaymentMethod = string(payment.MethodStripe)
	cctx.Order = o
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := orders.storedStatus(t, o.ID); got != order.OrderStatusPending {
		t.Fatalf("stored order status = %q, want pending until webhook", got)
	}
	if len(*paid) != 0 {
		t.Fatalf("order.paid count = %d, want 0", len(*paid))
	}
}

func TestInitiatePaymentStep_SettlePersistErrorReturned(t *testing.T) {
	orders := &statefulOrderRepo{casErr: errors.New("db down")}
	o := orderForCheckout047(t)
	if err := orders.Save(context.Background(), o); err != nil {
		t.Fatalf("Save: %v", err)
	}
	bus := testBus(t)
	step := checkout.NewInitiatePaymentStep(
		paymentRegistryWith(&mockPaymentProvider047{
			method: payment.MethodManual,
			result: payment.ProviderResult{ProviderRef: "manual:pay-1", Success: true},
		}),
		&mockPaymentRepo047{},
	).WithPaymentSettler(orderapp.NewPaymentSettler(orders, orders, bus, testLogger()))

	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	cctx.Input.PaymentMethod = string(payment.MethodManual)
	cctx.Order = o
	if err := step.Execute(context.Background(), cctx); err == nil {
		t.Fatal("expected settle persist error")
	}
	raw, ok := cctx.GetMeta("payment")
	if !ok || raw.(*payment.Payment).Status() != payment.StatusCompleted {
		t.Fatal("completed payment must stay recorded so compensation does not fail the order")
	}
}
