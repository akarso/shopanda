package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/store"
)

// PR-2202: storefront money follows the request store's language + country.
func TestStorefrontLocale_MoneyByStore(t *testing.T) {
	cases := []struct {
		st   *store.Store
		cur  string
		want string
	}{
		{&store.Store{Language: "pl", Country: "PL"}, "PLN", "1234,50 zł"},
		{&store.Store{Language: "en", Country: "US"}, "USD", "$1,234.50"},
		{&store.Store{Language: "de", Country: "DE"}, "EUR", "1.234,50 €"},
		{nil, "EUR", "€1,234.50"},
	}
	for _, c := range cases {
		ctx := context.Background()
		if c.st != nil {
			ctx = store.WithStore(ctx, c.st)
		}
		if got := formatStorefrontMoney(storefrontLocale(ctx), 123450, c.cur); got != c.want {
			t.Errorf("store %+v: %q, want %q", c.st, got, c.want)
		}
	}
}

func TestFormatStorefrontMoney_CurrencyDecimals(t *testing.T) {
	en := locale.New("en-US")
	for _, c := range []struct {
		amount int64
		cur    string
		want   string
	}{
		{1235, "JPY", "¥1,235"},
		{1234, "KWD", "KWD 1.234"},
		{1299, "", "€12.99"},
		{1299, "eur", "eur 12.99"}, // not a currency code: old text
	} {
		if got := formatStorefrontMoney(en, c.amount, c.cur); got != c.want {
			t.Errorf("%d %q = %q, want %q", c.amount, c.cur, got, c.want)
		}
	}
}

// The Omnibus line gets display text; the machine strings stay for the API.
func TestWithOmnibusText(t *testing.T) {
	blocks := []composition.Block{
		{Type: "price_indication", Data: map[string]interface{}{"currency": "PLN", "lowest_30d_price": "1234.50", "current_price": "1299.00"}},
		{Type: "price_indication", Data: map[string]interface{}{"currency": "PLN", "lowest_30d_price": "n/a"}},
		{Type: "jsonld", Data: map[string]interface{}{"current_price": "1.00"}},
	}
	withOmnibusText(locale.New("pl-PL"), blocks)
	d := blocks[0].Data
	if d["lowest_30d_text"] != "1234,50 zł" || d["current_text"] != "1299,00 zł" {
		t.Fatalf("texts = %q / %q", d["lowest_30d_text"], d["current_text"])
	}
	if d["lowest_30d_price"] != "1234.50" || d["current_price"] != "1299.00" {
		t.Fatalf("machine values changed: %v", d)
	}
	if _, ok := blocks[1].Data["lowest_30d_text"]; ok {
		t.Fatal("unparsable value must not get a text")
	}
	if _, ok := blocks[2].Data["current_text"]; ok {
		t.Fatal("other block types are left alone")
	}
}
