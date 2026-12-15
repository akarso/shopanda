package storefront

import (
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/search"
)

func TestStorefrontCards_UnindexedOmitsPriceLine(t *testing.T) {
	cards := storefrontCards(storefrontText{}, locale.New(""), []*catalog.Product{{
		ID:          "p-missing",
		Name:        "Loose",
		Slug:        "loose",
		Description: "not on the card",
	}}, nil, "PLN", nil, nil)
	if len(cards) != 1 {
		t.Fatalf("len=%d", len(cards))
	}
	card := cards[0]
	if card.PriceText != "" || card.StockKnown || card.Availability != "" {
		t.Fatalf("unindexed listing card invented a price: %+v", card)
	}
}

func TestStorefrontCards_IndexedPriceIsTheLine(t *testing.T) {
	cards := storefrontCards(storefrontText{}, locale.New(""), []*catalog.Product{{
		ID:          "p1",
		Name:        "Mouse",
		Slug:        "mouse",
		Description: "not on the card",
	}}, []search.Product{{
		ID: "p1", Price: 4999, InStock: false,
	}}, "PLN", nil, nil)
	if len(cards) != 1 {
		t.Fatalf("len=%d", len(cards))
	}
	card := cards[0]
	if card.PriceText != "PLN\u00a049.99" || card.InStock || !card.StockKnown || card.Availability != "Out of stock" {
		t.Fatalf("indexed card: %+v", card)
	}
}

// PR-1972: the index amount is not printed with the store currency when the
// offer step found no price row in that currency.
func TestStorefrontCards_NoPriceInCurrencyOmitsPriceLine(t *testing.T) {
	amount := int64(4999)
	cards := storefrontCards(storefrontText{}, locale.New(""), []*catalog.Product{
		{ID: "p-eur", Name: "Euro only", Slug: "euro-only"},
		{ID: "p-pln", Name: "Zloty", Slug: "zloty"},
		{ID: "p-unknown", Name: "No offer entry", Slug: "no-offer"},
	}, []search.Product{
		{ID: "p-eur", Price: 1299, InStock: true},
		{ID: "p-pln", Price: 4999, InStock: true},
		{ID: "p-unknown", Price: 700, InStock: true},
	}, "PLN", nil, map[string]composition.PublicOffer{
		"p-eur": {InStock: true},
		"p-pln": {VariantID: "v1", Amount: &amount, Currency: "PLN", InStock: true},
	})
	if len(cards) != 3 {
		t.Fatalf("len=%d", len(cards))
	}
	if cards[0].PriceText != "" || !cards[0].StockKnown || !cards[0].InStock {
		t.Fatalf("no PLN row: card = %+v, want no price line and stock kept", cards[0])
	}
	if cards[1].PriceText != "PLN\u00a049.99" {
		t.Fatalf("PLN row: card = %+v", cards[1])
	}
	if cards[2].PriceText != "PLN\u00a07.00" {
		t.Fatalf("product missing from offers keeps the index line: %+v", cards[2])
	}
}
