package storefront_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontProduct_BuyBox(t *testing.T) {
	body := renderProductPage(t, storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{
			Product: &catalog.Product{
				Name:        "Wireless Mouse",
				Slug:        "wireless-mouse",
				Description: "A quiet mouse.",
				Status:      catalog.StatusActive,
			},
			Blocks: []composition.Block{
				{Type: "price_indication", Data: map[string]interface{}{"currency": "PLN", "lowest_30d_price": "40.00", "current_price": "49.99"}},
				{Type: "weee_disclosure", Data: map[string]interface{}{"symbol_visible": true, "category_label": "Small equipment"}},
				{Type: "gpsr_safety_disclosure", Data: map[string]interface{}{"manufacturer_name": "Acme"}},
			},
		},
		ImageURL:     "/media/mouse.jpg",
		PriceText:    "PLN 49.99",
		Availability: "In stock",
		StockKnown:   true,
		InStock:      true,
		CartForm: &storefront.StorefrontCartFormData{
			Action:     "/cart/add",
			VariantID:  "v1",
			Quantity:   1,
			RedirectTo: "/products/wireless-mouse",
		},
	})
	for _, needle := range []string{
		"<h1>Wireless Mouse</h1>",
		`class="product-detail-card__price"`,
		"PLN 49.99",
		`product-card__badge--in`,
		"In stock",
		`src="/media/mouse.jpg"`,
		`alt="Wireless Mouse"`,
		"A quiet mouse.",
		"Lowest price in the last 30 days",
		"WEEE category: Small equipment",
		"Manufacturer: Acme",
		`type="number" name="quantity" min="1" step="1"`,
		`hx-post="/cart/add"`,
		"cart-updated",
		">Add to cart</button>",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("product page missing %q", needle)
		}
	}
	if strings.Contains(body, `disabled>Add to cart</button>`) {
		t.Fatal("in-stock add was disabled")
	}
	if !strings.Contains(body, `id="product-description-label"`) || !strings.Contains(body, "No reviews yet.") {
		t.Fatal("product page is missing the description and reviews sections")
	}
	for _, gone := range []string{
		"Server-rendered product pages",
		"Back to home",
		"Composition blocks",
		"Slug:",
		"No merchandising description",
		"Not resolved",
	} {
		if strings.Contains(body, gone) {
			t.Fatalf("product page still has %q", gone)
		}
	}
}

func TestStorefrontProduct_NoImageShowsPlaceholder(t *testing.T) {
	body := renderProductPage(t, storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{
			Product: &catalog.Product{Name: "Wireless Mouse", Slug: "wireless-mouse"},
		},
		PriceText:    "PLN 49.99",
		Availability: "In stock",
		StockKnown:   true,
		InStock:      true,
		CartForm:     &storefront.StorefrontCartFormData{Action: "/cart/add", VariantID: "v1", Quantity: 1},
	})
	// D14 (PR-1332): a missing image shows a quiet placeholder, not an <img>.
	if !strings.Contains(body, `product-detail-card__media product-detail-card__media--empty" aria-hidden="true"`) {
		t.Fatal("missing image must render the placeholder media cell")
	}
	if strings.Contains(body, `<img src=""`) {
		t.Fatal("missing image must not render an empty <img>")
	}
}

func TestStorefrontProduct_UnavailableOmitsAdd(t *testing.T) {
	body := renderProductPage(t, storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{
			Product: &catalog.Product{Name: "Empty Kit", Slug: "empty-kit"},
		},
		CartForm: &storefront.StorefrontCartFormData{Unavailable: true},
	})
	if !strings.Contains(body, "This product is not for sale.") || strings.Contains(body, ">Add to cart</button>") {
		t.Fatalf("unavailable product:\n%s", body)
	}
}

func TestStorefrontProduct_SpecificationsAndReviews(t *testing.T) {
	body := renderProductPage(t, storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{
			Product: &catalog.Product{ID: "p1", Name: "Wireless Mouse", Slug: "wireless-mouse"},
			Blocks: []composition.Block{{
				Type: "product_reviews",
				Data: map[string]interface{}{
					"average_rating": 4.5,
					"review_count":   2,
					"reviews": []interface{}{
						map[string]interface{}{"reviewer_name": "Ada", "rating": 5, "title": "Quiet", "body": "No click.", "created_at": "2026-12-01"},
					},
				},
			}},
		},
		Properties: []storefront.StorefrontProductProperty{{Label: "Brand", Value: "Northline"}},
		Layout:     storefront.StorefrontLayoutData{AccountSignedIn: true},
	})
	for _, needle := range []string{
		`id="product-specs-label"`,
		"<dt>Brand</dt>",
		"<dd>Northline</dd>",
		"Ada",
		"No click.",
		"4.5 / 5",
		`data-review-form`,
		`action="/api/v1/products/p1/reviews"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("missing %q\n%s", needle, body)
		}
	}
	if strings.Contains(body, "No reviews yet.") {
		t.Fatal("empty review copy showed beside published reviews")
	}
}

func TestStorefrontProduct_OutOfStockBadge(t *testing.T) {
	body := renderProductPage(t, storefront.StorefrontProductPageData{
		ProductContext: &composition.ProductContext{
			Product: &catalog.Product{Name: "Empty Shelf", Slug: "empty-shelf"},
		},
		PriceText:    "PLN 10.00",
		Availability: "Out of stock",
		StockKnown:   true,
		CartForm:     &storefront.StorefrontCartFormData{Action: "/cart/add", VariantID: "v1", Quantity: 1},
	})
	if !strings.Contains(body, `product-card__badge--out`) || !strings.Contains(body, "Out of stock") || !strings.Contains(body, `data-out-of-stock="1"`) || !strings.Contains(body, `disabled>Add to cart</button>`) {
		t.Fatalf("out of stock badge:\n%s", body)
	}
}

func renderProductPage(t *testing.T, page storefront.StorefrontProductPageData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := loadDefaultTheme(t).Render(&buf, "en", "product", page); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}
