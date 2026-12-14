package paymentsettle_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	orderapp "github.com/akarso/shopanda/internal/application/order"
	"github.com/akarso/shopanda/internal/application/paymentsettle"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type staffFixture struct {
	staff  *paymentsettle.Staff
	repo   *repo
	pay    *payment.Payment
	order  *order.Order
	events *[]string
}

func newStaffFixture(t *testing.T, method payment.PaymentMethod) staffFixture {
	t.Helper()
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	var events []string
	for _, name := range []string{payment.EventPaymentCompleted, payment.EventPaymentFailed, "order.paid"} {
		name := name
		bus.On(name, func(context.Context, event.Event) error { events = append(events, name); return nil })
	}
	price := shared.MustNewMoney(100, "PLN")
	item, err := order.NewItem("v1", "sku", "Thing", 1, price)
	if err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("o1", "cust", "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	p, err := payment.NewPayment("p1", "o1", method, price)
	if err != nil {
		t.Fatal(err)
	}
	r := &repo{byID: map[string]*payment.Payment{"p1": &p}}
	orders := orderReader{&o}
	settle := paymentsettle.New(r, bus).WithPaymentSettler(orderapp.NewPaymentSettler(orders, noStatusWriter{}, bus, log))
	return staffFixture{
		staff:  paymentsettle.NewStaff(r, orders, settle),
		repo:   r,
		pay:    &p,
		order:  &o,
		events: &events,
	}
}

func TestStaff_MarkPaid(t *testing.T) {
	for _, method := range []payment.PaymentMethod{"example_invoice", "removed_plugin_method"} {
		t.Run(string(method), func(t *testing.T) {
			f := newStaffFixture(t, method)
			if !paymentsettle.SettleableByHand(f.pay) {
				t.Fatal("a pending plugin payment is settleable by hand")
			}
			got, err := f.staff.MarkPaid(context.Background(), "p1", "  TX-1  ")
			if err != nil {
				t.Fatalf("MarkPaid: %v", err)
			}
			if got.Status() != payment.StatusCompleted || got.ProviderRef != "TX-1" || f.repo.updates != 1 {
				t.Fatalf("payment %s ref %q updates %d", got.Status(), got.ProviderRef, f.repo.updates)
			}
			if fmt.Sprint(*f.events) != "[payment.completed order.paid]" {
				t.Fatalf("events = %v", *f.events)
			}
			if paymentsettle.SettleableByHand(got) {
				t.Fatal("a completed payment is not settleable by hand")
			}
		})
	}
}

func TestStaff_MarkFailed(t *testing.T) {
	f := newStaffFixture(t, "example_invoice")
	got, err := f.staff.MarkFailed(context.Background(), "p1")
	if err != nil {
		t.Fatalf("MarkFailed: %v", err)
	}
	if got.Status() != payment.StatusFailed || fmt.Sprint(*f.events) != "[payment.failed]" {
		t.Fatalf("status %s events %v", got.Status(), *f.events)
	}
}

func TestStaff_Refusals(t *testing.T) {
	cases := []struct {
		name   string
		method payment.PaymentMethod
		setup  func(t *testing.T, f staffFixture)
		id     string
		ref    string
		code   apperror.Code
		msg    string
	}{
		{name: "core manual", method: payment.MethodManual, id: "p1", ref: "TX", code: apperror.CodeValidation, msg: "manual payments are not settled by hand here"},
		{name: "core stripe", method: payment.MethodStripe, id: "p1", ref: "TX", code: apperror.CodeValidation, msg: "stripe payments are not settled by hand here"},
		{name: "blank reference", method: "example_invoice", id: "p1", ref: "  ", code: apperror.CodeValidation, msg: "reference is required"},
		{name: "long reference", method: "example_invoice", id: "p1", ref: strings.Repeat("x", 129), code: apperror.CodeValidation, msg: "reference is longer than 128 characters"},
		{name: "control character", method: "example_invoice", id: "p1", ref: "TX\n1", code: apperror.CodeValidation, msg: "reference must not contain control characters"},
		{name: "unknown payment", method: "example_invoice", id: "nope", ref: "TX", code: apperror.CodeNotFound, msg: "payment not found"},
		{name: "already completed", method: "example_invoice", id: "p1", ref: "TX",
			setup: func(t *testing.T, f staffFixture) {
				if err := f.pay.Complete("ref-0"); err != nil {
					t.Fatal(err)
				}
			},
			code: apperror.CodeConflict, msg: "payment is completed; only a pending payment is settled by hand"},
		{name: "cancelled order", method: "example_invoice", id: "p1", ref: "TX",
			setup: func(t *testing.T, f staffFixture) {
				if err := f.order.Cancel(); err != nil {
					t.Fatal(err)
				}
			},
			code: apperror.CodeConflict, msg: "order is cancelled and cannot take the payment"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newStaffFixture(t, tc.method)
			if tc.setup != nil {
				tc.setup(t, f)
			}
			_, err := f.staff.MarkPaid(context.Background(), tc.id, tc.ref)
			var appErr *apperror.Error
			if !errors.As(err, &appErr) || appErr.Code != tc.code || appErr.Message != tc.msg {
				t.Fatalf("err = %v, want %s %q", err, tc.code, tc.msg)
			}
			if f.repo.updates != 0 || len(*f.events) != 0 {
				t.Fatalf("refused call changed something: updates %d events %v", f.repo.updates, *f.events)
			}
		})
	}

	f := newStaffFixture(t, payment.MethodStripe)
	if _, err := f.staff.MarkFailed(context.Background(), "p1"); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("MarkFailed on stripe: %v", err)
	}
}

func TestStaff_ProviderSettledMeanwhile(t *testing.T) {
	f := newStaffFixture(t, "example_invoice")
	f.repo.updateErr = apperror.Conflict("payment was modified concurrently")
	if _, err := f.staff.MarkPaid(context.Background(), "p1", "TX"); !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
}
