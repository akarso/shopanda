package checkout_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/checkout"
	"github.com/akarso/shopanda/internal/domain/inventory"
	domainorder "github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-1904: create_order links the checkout's holds to the saved order.

type linkCall struct {
	orderID   string
	ids       []string
	expiresAt time.Time
}

type fakeOrderReservationLinker struct {
	calls    []linkCall
	inactive map[string]bool // ids that are no longer active
	errOnce  error
}

func (f *fakeOrderReservationLinker) LinkToOrder(_ context.Context, orderID string, ids []string, expiresAt time.Time) (int, error) {
	f.calls = append(f.calls, linkCall{orderID: orderID, ids: append([]string(nil), ids...), expiresAt: expiresAt})
	if f.errOnce != nil {
		err := f.errOnce
		f.errOnce = nil
		return 0, err
	}
	n := 0
	for _, rid := range ids {
		if !f.inactive[rid] {
			n++
		}
	}
	return n, nil
}

func (f *fakeOrderReservationLinker) ConfirmForOrder(context.Context, string) (int, error) {
	return 0, errors.New("not used")
}

func (f *fakeOrderReservationLinker) ReleaseForOrder(context.Context, string) ([]inventory.ReleasedReservation, error) {
	return nil, errors.New("not used")
}

func linkTestContext(t *testing.T, holds ...string) *checkout.Context {
	t.Helper()
	cctx := checkout.NewContext("cart-1", "cust-1", "EUR")
	attachCreateOrderInput(cctx)
	cctx.Cart = cartWithItems037(t, "cust-1", "v1")
	cctx.SetMeta("pricing", pricingContext037(t, "v1"))
	list := make([]checkout.ReservationHold, len(holds))
	ids := make([]string, len(holds))
	for i, rid := range holds {
		list[i] = checkout.ReservationHold{ID: rid, VariantID: "v1", Quantity: 1}
		ids[i] = rid
	}
	cctx.SetMeta(checkout.ReservationHoldsMeta, list)
	cctx.SetMeta("reservations", ids)
	cctx.SetMeta("reserved", true)
	return cctx
}

func newLinkingStep(orderRepo *mockOrderRepo, res *mockReservationRepo, linker *fakeOrderReservationLinker, bus *event.Bus) *checkout.CreateOrderStep {
	return checkout.NewCreateOrderStep(orderRepo, &mockVariantRepo037{variants: variantMap037("v1")}, nil, nil, idleProducts(), idleComponents(), idlePrices()).
		WithReservations(res).
		WithOrderReservations(linker).
		WithStockEventPublishing(bus, logger.New("error"))
}

func TestCreateOrderStep_LinksHoldsToOrderForPaymentWindow(t *testing.T) {
	linker := &fakeOrderReservationLinker{}
	res := &mockReservationRepo{}
	step := newLinkingStep(&mockOrderRepo{}, res, linker, event.NewBus(logger.New("error")))
	cctx := linkTestContext(t, "r1", "r2")

	before := time.Now()
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(linker.calls) != 1 {
		t.Fatalf("link calls = %d, want 1", len(linker.calls))
	}
	call := linker.calls[0]
	if call.orderID != cctx.Order.ID {
		t.Errorf("linked order = %s, want %s", call.orderID, cctx.Order.ID)
	}
	if len(call.ids) != 2 || call.ids[0] != "r1" || call.ids[1] != "r2" {
		t.Errorf("linked ids = %v, want [r1 r2]", call.ids)
	}
	lo := before.Add(inventory.OrderPaymentWindow)
	hi := time.Now().Add(inventory.OrderPaymentWindow)
	if call.expiresAt.Before(lo) || call.expiresAt.After(hi) {
		t.Errorf("expiresAt = %v, want now + %v", call.expiresAt, inventory.OrderPaymentWindow)
	}
	if len(res.released) != 0 {
		t.Errorf("released = %v, want none", res.released)
	}

	// Re-entry after success does not link again.
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("second Execute: %v", err)
	}
	if len(linker.calls) != 1 {
		t.Errorf("link calls after re-entry = %d, want 1", len(linker.calls))
	}
}

func TestCreateOrderStep_LinkFallsBackToReservationIDs(t *testing.T) {
	linker := &fakeOrderReservationLinker{}
	step := newLinkingStep(&mockOrderRepo{}, &mockReservationRepo{}, linker, event.NewBus(logger.New("error")))
	cctx := linkTestContext(t)
	cctx.SetMeta("reservations", []string{"r9", "r9", " "})

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(linker.calls) != 1 || len(linker.calls[0].ids) != 1 || linker.calls[0].ids[0] != "r9" {
		t.Fatalf("link calls = %+v, want one call with [r9]", linker.calls)
	}
}

func TestCreateOrderStep_NoHoldsSkipsLink(t *testing.T) {
	linker := &fakeOrderReservationLinker{}
	step := newLinkingStep(&mockOrderRepo{}, &mockReservationRepo{}, linker, event.NewBus(logger.New("error")))
	cctx := linkTestContext(t)

	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(linker.calls) != 0 {
		t.Fatalf("link calls = %d, want 0", len(linker.calls))
	}
}

// A transient link error is retried by the resume. order.created is still
// published once and the holds are not released (the order exists).
func TestCreateOrderStep_LinkErrorResumesIdempotently(t *testing.T) {
	linker := &fakeOrderReservationLinker{errOnce: errors.New("db blip")}
	res := &mockReservationRepo{}
	bus := event.NewBus(logger.New("error"))
	var created int
	bus.On(domainorder.EventOrderCreated, func(context.Context, event.Event) error {
		created++
		return nil
	})
	step := newLinkingStep(&mockOrderRepo{}, res, linker, bus)
	cctx := linkTestContext(t, "r1", "r2")

	err := step.Execute(context.Background(), cctx)
	if err == nil {
		t.Fatal("first Execute: want link error")
	}
	if created != 1 {
		t.Fatalf("order.created = %d after link error, want 1", created)
	}
	if len(res.released) != 0 {
		t.Fatalf("released = %v, want none once the order is saved", res.released)
	}
	if err := step.Execute(context.Background(), cctx); err != nil {
		t.Fatalf("resume Execute: %v", err)
	}
	if len(linker.calls) != 2 {
		t.Fatalf("link calls = %d, want 2", len(linker.calls))
	}
	if linker.calls[0].orderID != linker.calls[1].orderID || len(linker.calls[1].ids) != 2 {
		t.Errorf("resume linked %+v, want the same order and holds as %+v", linker.calls[1], linker.calls[0])
	}
	if created != 1 {
		t.Errorf("order.created = %d after resume, want 1", created)
	}
}

// A hold that is no longer active fails create_order with a conflict. The
// workflow retries once, then compensation fails the order (order.failed).
func TestWorkflow_ReservationNoLongerActiveFailsOrder(t *testing.T) {
	linker := &fakeOrderReservationLinker{inactive: map[string]bool{"r2": true}}
	res := &mockReservationRepo{}
	orderRepo := &mockOrderRepo{}
	bus := event.NewBus(logger.New("error"))
	var failed int
	bus.On(domainorder.EventOrderFailed, func(context.Context, event.Event) error {
		failed++
		return nil
	})
	step := newLinkingStep(orderRepo, res, linker, bus)
	next := &mockStep{name: "select_shipping", fn: func(*checkout.Context) error {
		t.Fatal("next step must not run")
		return nil
	}}
	wf := checkout.NewWorkflow([]checkout.Step{step, next}, bus, logger.New("error")).
		WithUnpaidOrderCompensation(orderRepo, nil, nil, nil)
	cctx := linkTestContext(t, "r1", "r2")

	err := wf.Execute(context.Background(), cctx)
	if err == nil {
		t.Fatal("Workflow.Execute: want error")
	}
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Errorf("err = %v, want conflict", err)
	}
	var appErr *apperror.Error
	if errors.As(err, &appErr) && appErr.Message != checkout.ReservationNoLongerHeldMessage {
		t.Errorf("message = %q, want %q", appErr.Message, checkout.ReservationNoLongerHeldMessage)
	}
	if len(linker.calls) != 2 {
		t.Errorf("link calls = %d, want 2 (step + workflow resume)", len(linker.calls))
	}
	if failed != 1 {
		t.Errorf("order.failed = %d, want 1", failed)
	}
	if cctx.Order == nil || cctx.Order.Status() != domainorder.OrderStatusFailed {
		t.Errorf("order = %v, want failed", cctx.Order)
	}
	if len(res.released) != 0 {
		t.Errorf("create_order released %v; the order.failed handler releases linked holds", res.released)
	}
}
