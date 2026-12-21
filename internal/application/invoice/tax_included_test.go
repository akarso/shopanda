package invoice_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1913b: an invoice for a tax-inclusive order shows the shelf price on
// the line, a net subtotal, and a total equal to what the shopper paid.
func TestHandleOrderPaid_TaxIncludedLineIsNetOnInvoice(t *testing.T) {
	item, err := order.NewItem("v1", "SKU-1", "Book", 1, shared.MustNewMoney(12300, "PLN"))
	if err != nil {
		t.Fatal(err)
	}
	item.TaxIncluded = true
	if err := item.SetTax(shared.MustNewMoney(2300, "PLN")); err != nil {
		t.Fatal(err)
	}
	ord, err := order.NewOrder("ord-1", "cust-1", "", "PLN", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	if err := ord.SetTaxSnapshot("PL", shared.MustNewMoney(2300, "PLN")); err != nil {
		t.Fatal(err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatal(err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatal(err)
	}
	orders := &fakeOrderRepo{orders: map[string]*order.Order{"ord-1": &ord}}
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
	line := inv.Items()[0]
	if line.UnitPrice.Amount() != 12300 || line.IncludedTax().Amount() != 2300 {
		t.Fatalf("line = unit %d included VAT %d, want 12300 / 2300", line.UnitPrice.Amount(), line.IncludedTax().Amount())
	}
	if inv.SubtotalAmount().Amount() != 10000 || inv.TaxAmount().Amount() != 2300 || inv.TotalAmount().Amount() != 12300 {
		t.Fatalf("subtotal=%d tax=%d total=%d, want 10000 / 2300 / 12300",
			inv.SubtotalAmount().Amount(), inv.TaxAmount().Amount(), inv.TotalAmount().Amount())
	}
}
