package notification_test

import (
	"context"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/notification"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-2237: a default email is written in the store's language when a pack
// translates it; the link lifetime too.
func TestHandlePasswordReset_InStoreLanguage(t *testing.T) {
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"Reset your password":          {Text: "Zresetuj hasło"},
		"Hi {name},":                   {Text: "Cześć {name},"},
		"This link expires in {time}.": {Text: "Link wygasa za {time}."},
		"{count} hour": {Plural: map[string]string{
			"one": "{count} godzinę", "few": "{count} godziny", "many": "{count} godzin", "other": "{count} godziny",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tmpl := mail.NewTemplates()
	tmpl.SetMessages(i18n.NewCatalog(i18n.NewPackLayer(pl)))
	notification.RegisterTemplates(tmpl)

	q := &mockQueue{}
	custRepo := &mockCustomerRepo{
		findByID: func(_ context.Context, id string) (*customer.Customer, error) {
			c, _ := customer.NewCustomer("cust-1", "alice@example.com")
			c.FirstName = "Alicja"
			return &c, nil
		},
	}
	svc := notification.New(tmpl, custRepo, &mockOrderRepo{}, q, mockLogger{},
		notification.WithResetBaseURL("https://shop.test/reset"),
		notification.WithFallbackLanguage("pl"),
	)
	evt := event.New(customer.EventPasswordResetRequested, "auth.service", customer.PasswordResetRequestedData{
		CustomerID: "cust-1", Token: "abc123",
	})
	if err := svc.HandlePasswordReset(context.Background(), evt); err != nil {
		t.Fatal(err)
	}
	if len(q.enqueued) != 1 {
		t.Fatalf("enqueued %d", len(q.enqueued))
	}
	job := q.enqueued[0]
	if subj, _ := job.Payload["subject"].(string); subj != "Zresetuj hasło" {
		t.Errorf("subject = %q", subj)
	}
	body, _ := job.Payload["body"].(string)
	for _, want := range []string{"Cześć Alicja,", "Link wygasa za 1 godzinę.", "Reset Password"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q:\n%s", want, body)
		}
	}
}
