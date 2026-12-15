package storefront

import (
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/locale"
)

func TestStorefrontProductPurchaseSummary_UsesOfferWhenFormHasNoPrice(t *testing.T) {
	amount := int64(4999)
	product := &catalog.Product{Name: "Mouse", Attributes: map[string]interface{}{"image_url": "/media/mouse.jpg"}}
	ctx := composition.NewProductContext(product)
	ctx.Currency = "PLN"
	ctx.Meta[composition.MetaOffer] = composition.PublicOffer{Amount: &amount, Currency: "PLN", InStock: true}

	imageURL, priceText, availability, stockKnown, inStock := storefrontProductPurchaseSummary(storefrontText{}, locale.New(""), product, &StorefrontCartFormData{}, ctx)
	if imageURL != "/media/mouse.jpg" || priceText != "PLN\u00a049.99" || availability != "In stock" || !stockKnown || !inStock {
		t.Fatalf("image=%q price=%q availability=%q known=%v inStock=%v", imageURL, priceText, availability, stockKnown, inStock)
	}
}

func TestStorefrontProductPurchaseSummary_KeepsFormPriceAndRangeWithoutAmount(t *testing.T) {
	ctx := composition.NewProductContext(&catalog.Product{Name: "Shirt"})
	ctx.Meta[composition.MetaOffer] = composition.PublicOffer{InStock: true}

	_, priceText, availability, stockKnown, inStock := storefrontProductPurchaseSummary(storefrontText{}, locale.New(""), nil, &StorefrontCartFormData{PriceText: "From EUR 10.00 to EUR 20.00"}, ctx)
	if priceText != "From EUR 10.00 to EUR 20.00" || availability != "In stock" || !stockKnown || !inStock {
		t.Fatalf("price=%q availability=%q known=%v inStock=%v", priceText, availability, stockKnown, inStock)
	}
}

func TestStorefrontProductPurchaseSummary_RangeFollowsOmnibusSellPrice(t *testing.T) {
	ctx := composition.NewProductContext(&catalog.Product{Name: "Shirt"})
	ctx.Meta[composition.MetaOffer] = composition.PublicOffer{InStock: true}
	ctx.Blocks = []composition.Block{{
		Type: "price_indication",
		Data: map[string]interface{}{
			"sell_price":       "From EUR 10.00 to EUR 25.00",
			"current_price":    "1.00",
			"lowest_30d_price": "0.50",
			"currency":         "EUR",
			"reference_offer":  true,
		},
	}}

	_, priceText, availability, stockKnown, inStock := storefrontProductPurchaseSummary(storefrontText{}, locale.New(""), nil, &StorefrontCartFormData{}, ctx)
	if priceText != "From EUR 10.00 to EUR 25.00" || availability != "In stock" || !stockKnown || !inStock {
		t.Fatalf("price=%q availability=%q known=%v inStock=%v", priceText, availability, stockKnown, inStock)
	}
}

func TestStorefrontProductPurchaseSummary_HideCatalogPriceDropsPrice(t *testing.T) {
	amount := int64(100)
	ctx := composition.NewProductContext(&catalog.Product{Name: "Shirt"})
	ctx.Meta[composition.MetaOffer] = composition.PublicOffer{Amount: &amount, Currency: "EUR", InStock: true}

	_, priceText, availability, stockKnown, inStock := storefrontProductPurchaseSummary(storefrontText{}, locale.New(""), nil, &StorefrontCartFormData{
		PriceText:        "EUR 1.00",
		HideCatalogPrice: true,
	}, ctx)
	if priceText != "" || availability != "" || stockKnown || inStock {
		t.Fatalf("hidden catalog price leaked: price=%q availability=%q known=%v inStock=%v", priceText, availability, stockKnown, inStock)
	}
}
