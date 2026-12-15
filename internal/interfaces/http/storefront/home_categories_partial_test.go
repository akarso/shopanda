package storefront_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

// PR-1336: home category tiles come from _home_categories.html inside the
// home.categories slot, and vanish (slot included) when there are none.
func TestStorefrontHome_CategoriesPartialAndSlot(t *testing.T) {
	engine, err := themeapp.Load(filepath.Join(repoThemesRoot(t), "default"), theme.WithSlotSource(anchorMarkerSlots{anchor: "home.categories"}))
	if err != nil {
		t.Fatal(err)
	}
	render := func(cats []storefront.StorefrontCategoryNavItem) string {
		t.Helper()
		var buf bytes.Buffer
		page := storefront.StorefrontHomePageData{Layout: storefront.StorefrontLayoutData{SiteName: "Shop", Categories: cats}}
		if err := engine.Render(&buf, "en", "home", page); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	body := render([]storefront.StorefrontCategoryNavItem{{Label: "Audio", URL: "/categories/audio"}})
	order := []string{
		`data-slot="home.categories:before"`,
		`<section class="home-categories"`,
		`data-slot="home.categories:prepend"`,
		`id="home-categories-label"`,
		`href="/categories/audio"`,
		`data-slot="home.categories:append"`,
		`data-slot="home.categories:after"`,
	}
	// The header category menu links the same URL, so search forward only.
	at := 0
	for _, needle := range order {
		i := strings.Index(body[at:], needle)
		if i < 0 {
			t.Fatalf("%q missing after offset %d", needle, at)
		}
		at += i
	}
	if empty := render(nil); strings.Contains(empty, "home.categories") || strings.Contains(empty, "home-categories") {
		t.Fatal("no categories must render neither the tiles nor the slot")
	}
	withImage := render([]storefront.StorefrontCategoryNavItem{{
		Label: "Audio", URL: "/categories/audio", ImageURL: "/media/uploads/audio.jpg",
	}})
	if !strings.Contains(withImage, `class="home-categories__tile home-categories__tile--image"`) ||
		!strings.Contains(withImage, `src="/media/uploads/audio.jpg"`) {
		t.Fatal("category image missing from the home tile")
	}
	if strings.Contains(body, "<img") {
		t.Fatal("tile without an image must not render an img")
	}
}
