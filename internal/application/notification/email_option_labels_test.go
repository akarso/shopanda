package notification_test

import (
	"context"
	"strings"
	"testing"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	"github.com/akarso/shopanda/internal/application/notification"
	"github.com/akarso/shopanda/internal/domain/customer"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1957: an enum line value shows its option label in the order
// language, with no order.line.display hooks wired; Extensions keeps the
// raw value for templates and plugins.
func TestHandleOrderPaid_EnumOptionLabelInOrderLanguage(t *testing.T) {
	for lang, want := range map[string]string{"pl": "Opakowanie:Czerwony", "en": "Opakowanie:Red"} {
		t.Run(lang, func(t *testing.T) {
			body := orderPaidEnumBody(t, lang)
			if !strings.Contains(body, want) || !strings.Contains(body, "raw=red|") {
				t.Fatalf("body = %q, want %q and the raw value", body, want)
			}
		})
	}
}

func orderPaidEnumBody(t *testing.T, lang string) string {
	t.Helper()
	tmpl := mail.NewTemplates()
	tmpl.Register("order_confirmed",
		"Order {{.Data.OrderID}}",
		`{{range .Data.Items}}raw={{index .Extensions "acme.gift.wrap"}}|{{range .ExtensionsList}}{{.Label}}:{{.Value}}{{end}}{{end}}`,
	)
	item, err := order.NewItem("var-1", "SKU-1", "Widget", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	o, err := order.NewOrder("ord-1", "cust-1", "", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	o.Language = lang
	reg := extensionapp.NewRegistry()
	if err := reg.Register(domainext.FieldDef{
		Code:        "acme.gift.wrap",
		Label:       "Opakowanie",
		Type:        domainext.FieldTypeEnum,
		Scope:       domainext.TargetOrderItem,
		StorageMode: domainext.StorageSnapshot,
		Validation: domainext.Validation{
			Options: []string{"red"},
			OptionLabels: map[string]domainext.OptionLabel{
				"red": {Label: "Red", Labels: map[string]string{"pl": "Czerwony"}},
			},
		},
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	extRepo := &notifExtMemRepo{values: map[string]domainext.Value{}}
	red := "red"
	target := domainext.OrderItemTarget("ord-1", "var-1")
	extRepo.values[string(target.Type)+":"+target.ID+":acme.gift.wrap"] = domainext.Value{
		FieldCode:  "acme.gift.wrap",
		TargetType: target.Type,
		TargetID:   target.ID,
		Payload:    domainext.ValuePayload{StringValue: &red},
	}
	q := &mockQueue{}
	custRepo := &mockCustomerRepo{
		findByID: func(_ context.Context, _ string) (*customer.Customer, error) {
			c, _ := customer.NewCustomer("cust-1", "alice@example.com")
			return &c, nil
		},
	}
	ordRepo := &mockOrderRepo{
		findByID: func(_ context.Context, _ string) (*order.Order, error) {
			return &o, nil
		},
	}
	svc := newTestService(t, tmpl, custRepo, ordRepo, q, notification.WithOrderExtensions(extensionapp.NewValueService(reg, extRepo)))
	evt := event.New(order.EventOrderPaid, "core.order", order.OrderStatusChangedData{OrderID: "ord-1", OldStatus: "pending", NewStatus: "paid"})
	if err := svc.HandleOrderPaid(context.Background(), evt); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	if len(q.enqueued) != 1 {
		t.Fatalf("enqueued = %d", len(q.enqueued))
	}
	body, _ := q.enqueued[0].Payload["body"].(string)
	return body
}
