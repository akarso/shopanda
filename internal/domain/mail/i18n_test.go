package mail_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/mail"
)

func mailCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"Your order {id}": {Text: "Twoje zamówienie {id}"},
		"Hello, {name}":   {Text: "Cześć, {name}"},
		"{count} item": {Plural: map[string]string{
			"one": "{count} produkt", "few": "{count} produkty", "many": "{count} produktów", "other": "{count} produktu",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	en, err := i18n.NewPack("en.yaml", "en", map[string]i18n.Message{
		"{count} item": {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return i18n.NewCatalog(i18n.NewPackLayer(pl, en))
}

// PR-2237: t / tn in an email follow the email's locale, for registry
// templates and merchant overrides alike.
func TestRenderWithOverrides_TranslatesInLocale(t *testing.T) {
	tm := mail.NewTemplates()
	tm.SetMessages(mailCatalog(t))
	tm.Register("greet", `{{ t "Your order {id}" "id" .Data.ID }}`,
		`<p>{{ t "Hello, {name}" "name" .Data.Name }}</p><p>{{ tn "{count} item" .Data.N }}</p>`)
	data := mail.EmailData{Data: map[string]interface{}{"ID": "A1", "Name": "<Ola>", "N": 3}}

	for _, c := range []struct{ locale, subject, body string }{
		{"pl", "Twoje zamówienie A1", "<p>Cześć, &lt;Ola&gt;</p><p>3 produkty</p>"},
		{"en", "Your order A1", "<p>Hello, &lt;Ola&gt;</p><p>3 items</p>"},
		{"pl", "Twoje zamówienie A1", "<p>Cześć, &lt;Ola&gt;</p><p>3 produkty</p>"}, // again: masters stay usable
		{"", "Your order A1", "<p>Hello, &lt;Ola&gt;</p><p>3 items</p>"},            // no locale: English pack
	} {
		res, err := mail.RenderWithOverrides(context.Background(), tm, nil, "", "greet", c.locale, "a@example.com", data)
		if err != nil {
			t.Fatal(err)
		}
		if res.Message.Subject != c.subject || res.Message.Body != c.body {
			t.Errorf("%q: got %q / %q", c.locale, res.Message.Subject, res.Message.Body)
		}
	}

	src := &overrideStub{rows: map[string][2]string{
		"s1|order_confirmed|pl": {`{{ t "Your order {id}" "id" .Data.ID }}`, `<b>{{ t "Hello, {name}" "name" .Data.Name }}</b>`},
	}}
	res, err := mail.RenderWithOverrides(context.Background(), tm, src, "s1", "order_confirmed", "pl", "a@example.com", data)
	if err != nil {
		t.Fatal(err)
	}
	if res.Message.Subject != "Twoje zamówienie A1" || res.Message.Body != "<b>Cześć, &lt;Ola&gt;</b>" {
		t.Errorf("override: got %q / %q", res.Message.Subject, res.Message.Body)
	}
}

// PR-2237: wording built in Go for an email (link lifetimes) uses the same
// catalog.
func TestTemplates_T(t *testing.T) {
	tm := mail.NewTemplates()
	if got := tm.Tn("pl", "{count} item", 2); got != "2 item" {
		t.Errorf("no catalog: %q", got)
	}
	tm.SetMessages(mailCatalog(t))
	if got := tm.T("pl", "Hello, {name}", "name", "Ola"); got != "Cześć, Ola" {
		t.Errorf("T = %q", got)
	}
	if got := tm.Tn("pl", "{count} item", 5); got != "5 produktów" {
		t.Errorf("Tn = %q", got)
	}
	var none *mail.Templates
	if got := none.T("pl", "Hi"); got != "Hi" {
		t.Errorf("nil = %q", got)
	}
}
