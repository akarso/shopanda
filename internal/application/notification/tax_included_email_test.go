package notification_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/notification"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1913g: a tax-inclusive order email shows the shelf amounts and the VAT
// inside the total ("Including VAT"), so the rows add up.
func TestHandleOrderPaid_TaxIncludedShowsShelfAmounts(t *testing.T) {
	custRepo := &mockCustomerRepo{
		findByID: func(_ context.Context, id string) (*customer.Customer, error) {
			c, _ := customer.NewCustomer("cust-1", "alice@example.com")
			return &c, nil
		},
	}
	// 2 × 10.00 shelf, 2.00 off → 18.00 (VAT 3.37 inside); shipping 6.15
	// shown (5.00 + 1.15). Total 24.15.
	item, err := order.NewItem("v1", "SKU-1", "Item", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatal(err)
	}
	item.TaxIncluded = true
	if err := item.SetDiscount(shared.MustNewMoney(200, "EUR")); err != nil {
		t.Fatal(err)
	}
	if err := item.SetTax(shared.MustNewMoney(337, "EUR")); err != nil {
		t.Fatal(err)
	}
	o, err := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatal(err)
	}
	o.Language = "en"
	if err := o.SetShipping(shared.MustNewMoney(500, "EUR"), shared.MustNewMoney(115, "EUR")); err != nil {
		t.Fatal(err)
	}
	if err := o.SetTaxSnapshot("DE", shared.MustNewMoney(452, "EUR")); err != nil {
		t.Fatal(err)
	}
	ordRepo := &mockOrderRepo{
		findByID: func(_ context.Context, id string) (*order.Order, error) { return &o, nil },
	}
	st, err := store.NewStore("store-1", "main", "Main", "EUR", "DE", "en", "shop.example")
	if err != nil {
		t.Fatal(err)
	}
	evt := event.New(order.EventOrderPaid, "core.order", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "pending", NewStatus: "paid"})

	bodyHTML, err := os.ReadFile("../../../templates/emails/order_confirmed.html")
	if err != nil {
		t.Fatalf("read real email template: %v", err)
	}
	tmpl := mail.NewTemplates()
	tmpl.Register("order_confirmed", "Order {{.Data.OrderID}} — Confirmation", string(bodyHTML))
	q := &mockQueue{}
	svc := newTestService(t, tmpl, custRepo, ordRepo, q, notification.WithStoreIdentity(nil, &defaultStoreStub{st: &st}))
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	body, _ := q.enqueued[0].Payload["body"].(string)
	for _, want := range []string{"20,00 €", "-2,00 €", "6,15 €", "Including VAT", "4,52 €", "24,15 €"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
	if strings.Contains(body, ">Tax<") {
		t.Error("inclusive email must not label the VAT as Tax added on top")
	}
}
