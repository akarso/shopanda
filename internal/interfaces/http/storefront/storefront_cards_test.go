package storefront

import (
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/search"
)

func TestStorefrontCards_UnindexedOmitsPriceLine(t *testing.T) {
	cards := storefrontCards([]*catalog.Product{{
		ID:          "p-missing",
		Name:        "Loose",
		Slug:        "loose",
		Description: "not on the card",
	}}, nil, "PLN", nil)
	if len(cards) != 1 {
		t.Fatalf("len=%d", len(cards))
	}
	card := cards[0]
	if card.PriceText != "" || card.StockKnown || card.Availability != "" {
		t.Fatalf("unindexed listing card invented a price: %+v", card)
	}
}

func TestStorefrontCards_IndexedPriceIsTheLine(t *testing.T) {
	cards := storefrontCards([]*catalog.Product{{
		ID:          "p1",
		Name:        "Mouse",
		Slug:        "mouse",
		Description: "not on the card",
	}}, []search.Product{{
		ID: "p1", Price: 4999, InStock: false,
	}}, "PLN", nil)
	if len(cards) != 1 {
		t.Fatalf("len=%d", len(cards))
	}
	card := cards[0]
	if card.PriceText != "PLN 49.99" || card.InStock || !card.StockKnown || card.Availability != "Out of stock" {
		t.Fatalf("indexed card: %+v", card)
	}
}
