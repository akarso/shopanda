package invoice_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1927: plugin pricing fees are one net "Fees" line; the invoice total
// equals the order total before store credit.
func TestHandleOrderPaid_InvoiceIncludesFees(t *testing.T) {
	ord := paidOrder(t) // goods 2000
	if err := ord.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatalf("SetShipping: %v", err)
	}
	if err := ord.SetFees(shared.MustNewMoney(300, "EUR")); err != nil {
		t.Fatalf("SetFees: %v", err)
	}
	if err := ord.SetTaxSnapshot("PL", shared.MustNewMoney(460+115, "EUR")); err != nil {
		t.Fatalf("SetTaxSnapshot: %v", err)
	}
	if err := ord.ApplyStoreCredit(shared.MustNewMoney(2800, "EUR")); err != nil {
		t.Fatalf("ApplyStoreCredit (covers fees): %v", err)
	}
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{})

	evt := event.New(order.EventOrderPaid, "test", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "confirmed", NewStatus: "paid"})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	inv := invoices.saved
	if inv == nil {
		t.Fatal("expected invoice")
	}
	grand, err := ord.GrandTotal()
	if err != nil {
		t.Fatalf("GrandTotal: %v", err)
	}
	pay, err := ord.PayableAmount()
	if err != nil {
		t.Fatalf("PayableAmount: %v", err)
	}
	if want := int64(2000 + 500 + 300 + 575); !inv.TotalAmount().Equal(grand) || grand.Amount() != want {
		t.Fatalf("invoice total = %d, order total = %d, want %d", inv.TotalAmount().Amount(), grand.Amount(), want)
	}
	if inv.TotalAmount().Amount() != pay.Amount()+ord.StoreCreditApplied.Amount() {
		t.Fatalf("invoice total %d != payable %d + credit %d", inv.TotalAmount().Amount(), pay.Amount(), ord.StoreCreditApplied.Amount())
	}
	items := inv.Items()
	last := items[len(items)-1]
	if !last.IsFees() || last.SKU != "FEES" || last.UnitPrice.Amount() != 300 || last.Quantity != 1 {
		t.Fatalf("last line = %+v, want fees 1 × 300", last)
	}
	if inv.SubtotalAmount().Amount() != 2800 || inv.TaxAmount().Amount() != 575 {
		t.Fatalf("subtotal=%d tax=%d, want 2800/575", inv.SubtotalAmount().Amount(), inv.TaxAmount().Amount())
	}
}

func TestHandleOrderPaid_NoFeeAddsNoLine(t *testing.T) {
	ord := paidOrder(t)
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": ord}}
	invoices := &fakeInvoiceRepo{}
	svc := newService(orders, invoices, &fakeRenderer{}, &fakeStorage{})
	evt := event.New(order.EventOrderPaid, "test", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "confirmed", NewStatus: "paid"})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	for _, it := range invoices.saved.Items() {
		if it.IsFees() {
			t.Fatal("no fee must not add a fees line")
		}
	}
}
