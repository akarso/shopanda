package storefront

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/search"
)

type fixedZeroStockDisplays map[string]inventory.ZeroStockDisplay

func (f fixedZeroStockDisplays) ZeroStockDisplays(_ context.Context, ids []string) (map[string]inventory.ZeroStockDisplay, error) {
	out := map[string]inventory.ZeroStockDisplay{}
	for _, id := range ids {
		if d, ok := f[id]; ok {
			out[id] = d
		} else {
			out[id] = inventory.ZeroStockOutOfStock
		}
	}
	return out, nil
}

// PR-1983: listing cards say "Available on backorder" for a backorder
// product and "0 in stock" for show_zero; others keep "Out of stock".
func TestStorefrontCards_ZeroStockLabels(t *testing.T) {
	products := []*catalog.Product{
		{ID: "bo", Name: "Backorder", Slug: "bo"},
		{ID: "zero", Name: "Zero", Slug: "zero"},
		{ID: "out", Name: "Out", Slug: "out"},
		{ID: "in", Name: "In", Slug: "in"},
	}
	indexed := []search.Product{{ID: "bo"}, {ID: "zero"}, {ID: "out"}, {ID: "in", InStock: true}}
	offers := map[string]composition.PublicOffer{"bo": {Backorder: true}}
	cards := storefrontCards(storefrontText{}, locale.New(""), products, indexed, "PLN", nil, offers)
	h := &StorefrontHandler{}
	h.WithZeroStockDisplay(fixedZeroStockDisplays{"zero": inventory.ZeroStockShowZero, "in": inventory.ZeroStockShowZero})
	cards = h.withZeroStockLabels(context.Background(), cards)

	want := map[string]string{
		"bo":   "Available on backorder",
		"zero": storefrontZeroQuantityLabel,
		"out":  "Out of stock",
		"in":   "In stock",
	}
	for _, c := range cards {
		if c.Availability != want[c.Slug] {
			t.Errorf("%s: Availability = %q, want %q", c.Slug, c.Availability, want[c.Slug])
		}
	}
	if !cards[0].Backorder {
		t.Error("backorder card: Backorder = false")
	}
}

// PR-1983: listings, search and suggest always ask the engine to leave out
// products hidden at zero stock.
func TestStorefrontBuildSearchQuery_HidesZeroStock(t *testing.T) {
	q := storefrontBuildSearchQuery(storefrontListingParams{}, nil)
	if !search.FilterBoolTrue(q.Filters[search.FilterHideZeroStock]) {
		t.Fatalf("filters = %v, want %s", q.Filters, search.FilterHideZeroStock)
	}
}
