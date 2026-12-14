package storefront

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/theme"
)

type failingHeaderMenuRepo struct{ headerMenuRepo }

func (failingHeaderMenuRepo) FindByCode(_ context.Context, code string) (*cms.MenuWithItems, error) {
	if code == "header" {
		return nil, errors.New("menu down")
	}
	return nil, nil
}

func hasPageTag(ctx context.Context, want string) bool {
	for _, tag := range cacheapp.PageTags(ctx) {
		if tag == want {
			return true
		}
	}
	return false
}

// PR-2120: pages whose chrome read the header menu carry fpc:header, so a
// header menu save can purge them — also when the menu was missing, since
// creating it changes the nav.
func TestBuildPrimaryNav_HeaderMenuTag(t *testing.T) {
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-header", "header", "Header", true, now, now)
	item, err := cms.NewMenuItem("m1", menu.ID(), "", "Sale", cms.LinkTypeURL, "/sale", 0)
	if err != nil {
		t.Fatal(err)
	}

	render := func(h *StorefrontHandler) (*http.Request, []StorefrontNavLink) {
		ctx := cacheapp.ContextWithPageTagBag(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
		return req, h.buildPrimaryNav(req, theme.StorefrontConfig{}, "/account")
	}

	h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithMenus(headerMenuRepo{data: &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{item}}}, cmsApp.NewMenuResolver(nil, nil))
	req, nav := render(h)
	if len(nav) != 1 || nav[0].URL != "/sale" {
		t.Fatalf("nav = %+v", nav)
	}
	if !hasPageTag(req.Context(), cacheapp.HeaderMenuTag()) || cacheapp.StoreSkipped(req.Context()) {
		t.Fatalf("menu: tags = %v skipped = %v", cacheapp.PageTags(req.Context()), cacheapp.StoreSkipped(req.Context()))
	}

	h = NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithMenus(headerMenuRepo{}, cmsApp.NewMenuResolver(nil, nil))
	req, nav = render(h)
	if len(nav) != 3 || nav[0].URL != "/" {
		t.Fatalf("default nav = %+v", nav)
	}
	if !hasPageTag(req.Context(), cacheapp.HeaderMenuTag()) {
		t.Fatalf("no menu must still tag: %v", cacheapp.PageTags(req.Context()))
	}

	log := &fpcWarnLog{}
	h = NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithLog(log).
		WithMenus(failingHeaderMenuRepo{}, cmsApp.NewMenuResolver(nil, nil))
	req, nav = render(h)
	if len(nav) != 3 {
		t.Fatalf("failure must fall back to the default nav: %+v", nav)
	}
	if !cacheapp.StoreSkipped(req.Context()) || hasPageTag(req.Context(), cacheapp.HeaderMenuTag()) {
		t.Fatalf("load failure must SkipStore without the tag: tags = %v", cacheapp.PageTags(req.Context()))
	}
	if len(log.events) != 1 || log.events[0] != "storefront.header_menu.load_failed" {
		t.Fatalf("warn events = %v", log.events)
	}
}
