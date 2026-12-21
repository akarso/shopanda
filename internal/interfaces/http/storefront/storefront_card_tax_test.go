package storefront

import (
	"context"
	"errors"
	"testing"

	pricingApp "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/tax"
)

type cardShelfStub struct {
	shelves map[string]pricingApp.ShelfTax
	err     error
}

func (s cardShelfStub) ForProduct(context.Context, *catalog.Product, string, string) (pricingApp.ShelfTax, error) {
	return pricingApp.ShelfTax{}, errors.New("not used")
}

func (s cardShelfStub) ForProducts(context.Context, []*catalog.Product, string, string) (map[string]pricingApp.ShelfTax, error) {
	return s.shelves, s.err
}

func cardTaxCards() []StorefrontProductCard {
	return []StorefrontProductCard{
		{productID: "net", PriceText: "$100.00", priceAmount: 10000, priceCurrency: "USD", ShowOmnibus: true, OmnibusLowest30d: "90.00", OmnibusCurrency: "USD", OmnibusText: "$90.00"},
		{productID: "gross", PriceText: "$100.00", priceAmount: 10000, priceCurrency: "USD"},
		{productID: "norate", PriceText: "$100.00", priceAmount: 10000, priceCurrency: "USD"},
		{productID: "noprice"},
	}
}

// PR-1913h: cards follow the product page rule.
func TestWithCardShelfTax(t *testing.T) {
	shown := tax.DisplaySettings{TaxRate: true, NetPrice: true, TaxAmount: true}
	h := &StorefrontHandler{shelfTax: cardShelfStub{shelves: map[string]pricingApp.ShelfTax{
		"net":     {RateBps: 2300, Display: shown},
		"gross":   {RateBps: 800, Included: true, Display: shown},
		"norate":  {RateBps: 0, Display: shown},
		"noprice": {RateBps: 2300, Display: shown},
	}}}
	ctx := store.WithStore(context.Background(), &store.Store{ID: "s1", Language: "en", Country: "US", Currency: "USD"})
	cards := h.withCardShelfTax(ctx, cardTaxCards(), nil)

	net := cards[0]
	if net.PriceText != "$123.00" || net.OmnibusLowest30d != "110.70" || net.OmnibusText != "$110.70" || net.TaxRateText != "incl. 23% VAT" {
		t.Fatalf("net card = %+v", net)
	}
	if g := cards[1]; g.PriceText != "$100.00" || g.TaxRateText != "incl. 8% VAT" {
		t.Fatalf("gross card = %+v", g)
	}
	if c := cards[2]; c.PriceText != "$100.00" || c.TaxRateText != "" {
		t.Fatalf("no-rate card = %+v", c)
	}
	if c := cards[3]; c.TaxRateText != "" || c.PriceText != "" {
		t.Fatalf("no-price card = %+v", c)
	}
}

func TestWithCardShelfTax_RateOffAndFallbacks(t *testing.T) {
	ctx := store.WithStore(context.Background(), &store.Store{ID: "s1", Language: "en", Country: "US"})
	off := &StorefrontHandler{shelfTax: cardShelfStub{shelves: map[string]pricingApp.ShelfTax{"net": {RateBps: 2300}}}}
	if c := off.withCardShelfTax(ctx, cardTaxCards(), nil)[0]; c.PriceText != "$123.00" || c.TaxRateText != "" {
		t.Fatalf("rate switch off: %+v", c)
	}
	for name, h := range map[string]*StorefrontHandler{
		"not wired": {},
		"error":     {shelfTax: cardShelfStub{err: errors.New("rates down")}},
	} {
		if c := h.withCardShelfTax(ctx, cardTaxCards(), nil)[0]; c.PriceText != "$100.00" || c.OmnibusText != "$90.00" || c.TaxRateText != "" {
			t.Fatalf("%s: %+v", name, c)
		}
	}
	h := &StorefrontHandler{shelfTax: cardShelfStub{shelves: map[string]pricingApp.ShelfTax{"net": {RateBps: 2300}}}}
	if c := h.withCardShelfTax(context.Background(), cardTaxCards(), nil)[0]; c.PriceText != "$100.00" {
		t.Fatalf("no store: %+v", c)
	}
}

func (s cardShelfStub) Settings(context.Context, string) (pricingApp.ShelfTax, error) {
	return pricingApp.ShelfTax{}, s.err
}
