package inventory_test

import (
	"context"
	"errors"
	"testing"
	"time"

	inventoryApp "github.com/akarso/shopanda/internal/application/inventory"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// fakeOrderReservations keeps per-reservation status so a repeat call
// changes nothing, like the SQL status check.
type fakeOrderReservations struct {
	orderID  string
	status   map[string]inventory.ReservationStatus
	holds    map[string]inventory.ReleasedReservation
	stock    map[string]int
	err      error
	confirms int
	releases int
}

func newFakeOrderReservations(orderID string) *fakeOrderReservations {
	return &fakeOrderReservations{
		orderID: orderID,
		status: map[string]inventory.ReservationStatus{
			"r1": inventory.ReservationActive,
			"r2": inventory.ReservationActive,
		},
		holds: map[string]inventory.ReleasedReservation{
			"r1": {VariantID: "v1", Quantity: 2},
			"r2": {VariantID: "v2", Quantity: 1},
		},
		stock: map[string]int{"v1": 3, "v2": 4},
	}
}

func (f *fakeOrderReservations) LinkToOrder(context.Context, string, []string, time.Time) (int, error) {
	return 0, errors.New("not used")
}

func (f *fakeOrderReservations) ConfirmForOrder(_ context.Context, orderID string) (int, error) {
	f.confirms++
	if f.err != nil {
		return 0, f.err
	}
	if orderID != f.orderID {
		return 0, nil
	}
	n := 0
	for rid, st := range f.status {
		if st == inventory.ReservationActive {
			f.status[rid] = inventory.ReservationConfirmed
			n++
		}
	}
	return n, nil
}

func (f *fakeOrderReservations) ReleaseForOrder(_ context.Context, orderID string) ([]inventory.ReleasedReservation, error) {
	f.releases++
	if f.err != nil {
		return nil, f.err
	}
	if orderID != f.orderID {
		return nil, nil
	}
	var out []inventory.ReleasedReservation
	for _, rid := range []string{"r1", "r2"} {
		if f.status[rid] != inventory.ReservationActive {
			continue
		}
		f.status[rid] = inventory.ReservationReleased
		rr := f.holds[rid]
		f.stock[rr.VariantID] += rr.Quantity
		out = append(out, rr)
	}
	return out, nil
}

func orderEvent(name, orderID string) event.Event {
	return event.New(name, "test", order.OrderStatusChangedData{OrderID: orderID})
}

func TestOrderReservationHandler_PaidConfirmsIdempotent(t *testing.T) {
	repo := newFakeOrderReservations("o1")
	h := inventoryApp.NewOrderReservationHandler(repo, &stubLogger{})
	for i := 0; i < 2; i++ {
		if err := h.HandleOrderPaid(context.Background(), orderEvent(order.EventOrderPaid, " o1 ")); err != nil {
			t.Fatalf("HandleOrderPaid #%d: %v", i+1, err)
		}
	}
	for rid, st := range repo.status {
		if st != inventory.ReservationConfirmed {
			t.Errorf("%s status = %s, want confirmed", rid, st)
		}
	}
	if repo.stock["v1"] != 3 || repo.stock["v2"] != 4 {
		t.Errorf("stock = %v, want unchanged", repo.stock)
	}
}

func TestOrderReservationHandler_FailedReleasesOnceAndPublishes(t *testing.T) {
	repo := newFakeOrderReservations("o1")
	variants := &stubVariantRepo{variants: map[string]*catalog.Variant{
		"v1": {ID: "v1", ProductID: "p1", SKU: "SKU-1"},
		"v2": {ID: "v2", ProductID: "p2", SKU: "SKU-2"},
	}}
	bus := event.NewBus(logger.New("error"))
	var got []inventory.StockUpdatedData
	bus.On(inventory.EventStockUpdated, func(_ context.Context, evt event.Event) error {
		got = append(got, evt.Data.(inventory.StockUpdatedData))
		return nil
	})
	h := inventoryApp.NewOrderReservationHandler(repo, &stubLogger{})
	h.SetEventPublishing(variants, bus)

	for i := 0; i < 2; i++ {
		if err := h.HandleOrderFailed(context.Background(), orderEvent(order.EventOrderFailed, "o1")); err != nil {
			t.Fatalf("HandleOrderFailed #%d: %v", i+1, err)
		}
	}
	if repo.stock["v1"] != 5 || repo.stock["v2"] != 5 {
		t.Errorf("stock = %v, want v1=5 v2=5 (restored once)", repo.stock)
	}
	if len(got) != 2 {
		t.Fatalf("stock events = %d, want 2 (one per release, none on repeat)", len(got))
	}
	if got[0].ProductID != "p1" || got[0].VariantID != "v1" || got[0].SKU != "SKU-1" || got[0].Delta == nil || *got[0].Delta != 2 {
		t.Errorf("event[0] = %+v", got[0])
	}
	if got[1].ProductID != "p2" || got[1].Delta == nil || *got[1].Delta != 1 {
		t.Errorf("event[1] = %+v", got[1])
	}
}

func TestOrderReservationHandler_FailedAfterPaidReleasesNothing(t *testing.T) {
	repo := newFakeOrderReservations("o1")
	h := inventoryApp.NewOrderReservationHandler(repo, &stubLogger{})
	if err := h.HandleOrderPaid(context.Background(), orderEvent(order.EventOrderPaid, "o1")); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	if err := h.HandleOrderFailed(context.Background(), orderEvent(order.EventOrderFailed, "o1")); err != nil {
		t.Fatalf("HandleOrderFailed: %v", err)
	}
	if repo.stock["v1"] != 3 || repo.stock["v2"] != 4 {
		t.Errorf("stock = %v, want unchanged", repo.stock)
	}
}

func TestOrderReservationHandler_Errors(t *testing.T) {
	repo := newFakeOrderReservations("o1")
	h := inventoryApp.NewOrderReservationHandler(repo, &stubLogger{})
	ctx := context.Background()

	if err := h.HandleOrderPaid(ctx, event.New(order.EventOrderPaid, "test", "bad")); err == nil {
		t.Error("wrong payload type: want error")
	}
	if err := h.HandleOrderFailed(ctx, orderEvent(order.EventOrderFailed, "  ")); err == nil {
		t.Error("empty order id: want error")
	}
	if repo.confirms != 0 || repo.releases != 0 {
		t.Errorf("repo called on bad event: confirms=%d releases=%d", repo.confirms, repo.releases)
	}

	repo.err = errors.New("db down")
	if err := h.HandleOrderPaid(ctx, orderEvent(order.EventOrderPaid, "o1")); err == nil {
		t.Error("repo error on paid: want error")
	}
	if err := h.HandleOrderFailed(ctx, orderEvent(order.EventOrderFailed, "o1")); err == nil {
		t.Error("repo error on failed: want error")
	}
}

func TestNewOrderReservationHandler_PanicsOnNil(t *testing.T) {
	for name, fn := range map[string]func(){
		"reservations": func() { inventoryApp.NewOrderReservationHandler(nil, &stubLogger{}) },
		"logger":       func() { inventoryApp.NewOrderReservationHandler(newFakeOrderReservations("o1"), nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			fn()
		})
	}
}
