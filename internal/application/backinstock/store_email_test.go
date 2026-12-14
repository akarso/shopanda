package backinstock_test

import (
	"context"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/backinstock"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// storeOverrides serves a notify override per store and locale.
type storeOverrides map[string][2]string

func (o storeOverrides) Get(_ context.Context, storeID, name, locale string) (string, string, error) {
	if name != backinstock.TemplateNotify {
		return "", "", nil
	}
	if v, ok := o[storeID+"/"+locale]; ok {
		return v[0], v[1], nil
	}
	return "", "", nil
}

type storeBrand map[string]string

func (b storeBrand) BrandStoreEmailData(_ context.Context, storeID, storeURL string) mail.EmailData {
	return mail.EmailData{StoreURL: storeURL, StoreName: b[storeID]}
}

// stores resolves like the wiring: a known id is that store, anything else
// the default store "main" (language en).
func storeResolver(asked *[]string) func(context.Context, string) (string, string, error) {
	langs := map[string]string{"main": "en", "pl-store": "pl"}
	return func(_ context.Context, storeID string) (string, string, error) {
		*asked = append(*asked, storeID)
		if l, ok := langs[storeID]; ok {
			return storeID, l, nil
		}
		return "main", "en", nil
	}
}

func storeFixture(t *testing.T, asked *[]string) *fixture {
	return newFixture(t, func(c *backinstock.Config) {
		c.Overrides = storeOverrides{
			"pl-store/pl": {"{{.StoreName}}: wrócił", "<p>{{.Data.ProductName}} jest znowu dostępny</p>"},
			"pl-store/en": {"{{.StoreName}}: back", "<p>{{.Data.ProductName}} is back (PL shop)</p>"},
			"main/en":     {"{{.StoreName}}: back", "<p>{{.Data.ProductName}} is back (main shop)</p>"},
		}
		c.ResolveStore = storeResolver(asked)
		c.Brand = storeBrand{"main": "Main Shop", "pl-store": "Sklep PL"}
	})
}

func notifyEmail(t *testing.T, f *fixture, in backinstock.SubscribeInput) map[string]interface{} {
	t.Helper()
	ctx := context.Background()
	if _, err := f.svc.Subscribe(ctx, in); err != nil {
		t.Fatal(err)
	}
	f.repo.inStock["p1"] = true
	if _, err := f.svc.NotifyReady(ctx, ""); err != nil {
		t.Fatal(err)
	}
	emails := f.q.ofType(backinstock.JobTypeEmailSend)
	if len(emails) == 0 {
		t.Fatal("no email queued")
	}
	return emails[len(emails)-1].Payload
}

// PR-2125: the email uses the sign-up's store (branding and templates) in
// the sign-up's language.
func TestNotify_UsesSignupStoreAndLanguage(t *testing.T) {
	var asked []string
	f := storeFixture(t, &asked)
	p := notifyEmail(t, f, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1", StoreID: "pl-store", Language: "pl-PL"})
	if p["subject"] != "Sklep PL: wrócił" || !strings.Contains(p["body"].(string), "Blue Mug jest znowu dostępny") {
		t.Fatalf("email = %+v", p)
	}
	if len(asked) == 0 || asked[len(asked)-1] != "pl-store" {
		t.Fatalf("store resolved for %v, want pl-store", asked)
	}
	sub := f.repo.subs[f.repo.order[0]]
	if sub.StoreID != "pl-store" || sub.Language != "pl" {
		t.Fatalf("stored store/language = %q/%q, want pl-store/pl", sub.StoreID, sub.Language)
	}
}

func TestNotify_NoLanguageUsesTheStoreLanguage(t *testing.T) {
	var asked []string
	f := storeFixture(t, &asked)
	p := notifyEmail(t, f, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1", StoreID: "pl-store"})
	if p["subject"] != "Sklep PL: wrócił" {
		t.Fatalf("subject = %v, want the store language (pl)", p["subject"])
	}
}

func TestNotify_ShopperLanguageBeatsStoreLanguage(t *testing.T) {
	var asked []string
	f := storeFixture(t, &asked)
	p := notifyEmail(t, f, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1", StoreID: "pl-store", Language: "en"})
	if p["subject"] != "Sklep PL: back" || !strings.Contains(p["body"].(string), "(PL shop)") {
		t.Fatalf("email = %+v", p)
	}
}

func TestNotify_UnknownOrMissingStoreUsesDefault(t *testing.T) {
	for _, storeID := range []string{"", "deleted-store"} {
		var asked []string
		f := storeFixture(t, &asked)
		p := notifyEmail(t, f, backinstock.SubscribeInput{ProductID: "p1", CustomerID: "c1", StoreID: storeID})
		if p["subject"] != "Main Shop: back" || !strings.Contains(p["body"].(string), "(main shop)") {
			t.Fatalf("store %q: email = %+v", storeID, p)
		}
	}
}

func TestConfirmation_UsesSignupStoreBrand(t *testing.T) {
	var asked []string
	f := storeFixture(t, &asked)
	f.svc = backinstock.New(backinstock.Config{
		Repo: f.repo, Offers: offers{"p1": true},
		Products:     products{"p1": {ID: "p1", Name: "Blue Mug", Slug: "blue-mug", Status: catalog.StatusActive}},
		Queue:        f.q,
		Templates:    confirmTemplates(),
		ResolveStore: storeResolver(&asked),
		Brand:        storeBrand{"main": "Main Shop", "pl-store": "Sklep PL"},
		StoreURL:     "https://shop.example",
		Secret:       "s3cret",
		Log:          logger.New("error"),
	})
	if _, err := f.svc.Subscribe(context.Background(), backinstock.SubscribeInput{
		ProductID: "p1", Email: "guest@example.test", Consent: true, StoreID: "pl-store", Language: "pl",
	}); err != nil {
		t.Fatal(err)
	}
	emails := f.q.ofType(backinstock.JobTypeEmailSend)
	if len(emails) != 1 || !strings.Contains(emails[0].Payload["subject"].(string), "Sklep PL") {
		t.Fatalf("confirmation = %+v", emails)
	}
}

func confirmTemplates() *mail.Templates {
	tpl := mail.NewTemplates()
	backinstock.RegisterTemplates(tpl)
	tpl.Register(backinstock.TemplateConfirm, "{{.StoreName}}: confirm", "<a href=\"{{.Data.ConfirmURL}}\">ok</a>")
	return tpl
}
