package cache_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	cacheApp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type tagMemCache struct {
	mu        sync.Mutex
	entries   map[string]any
	tags      map[string]map[string]struct{} // tag → keys
	deleteErr error
}

func newTagMemCache() *tagMemCache {
	return &tagMemCache{
		entries: make(map[string]any),
		tags:    make(map[string]map[string]struct{}),
	}
}

func (m *tagMemCache) Get(key string, dest any) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.entries[key]
	if !ok {
		return false, nil
	}
	if p, ok := dest.(*cacheApp.PageEntry); ok {
		if pe, ok := v.(cacheApp.PageEntry); ok {
			*p = pe
			return true, nil
		}
	}
	return true, nil
}
func (m *tagMemCache) Set(key string, value any, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[key] = value
	return nil
}
func (m *tagMemCache) Incr(string, int64, time.Duration) (int64, error) { return 0, nil }
func (m *tagMemCache) CompareAndSubtract(string, int64) (int64, error)  { return 0, nil }
func (m *tagMemCache) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deleteErr != nil {
		return m.deleteErr
	}
	delete(m.entries, key)
	return nil
}
func (m *tagMemCache) DeleteByPrefix(context.Context, string) error { return nil }
func (m *tagMemCache) SetWithTags(_ context.Context, key string, value any, ttl time.Duration, tags ...string) error {
	_ = m.Set(key, value, ttl)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, tag := range cache.UniqueTags(tags) {
		if m.tags[tag] == nil {
			m.tags[tag] = make(map[string]struct{})
		}
		m.tags[tag][key] = struct{}{}
	}
	return nil
}
func (m *tagMemCache) DeleteByTag(_ context.Context, tag string) (int64, error) {
	tag = cache.NormalizeTag(tag)
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := m.tags[tag]
	delete(m.tags, tag)
	var n int64
	for k := range keys {
		if _, ok := m.entries[k]; ok {
			delete(m.entries, k)
			n++
		}
		for t, set := range m.tags {
			delete(set, k)
			if len(set) == 0 {
				delete(m.tags, t)
			}
		}
	}
	return n, nil
}
func (m *tagMemCache) Stats(context.Context) (cache.Stats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cache.Stats{Backend: "mem", Keys: int64(len(m.entries))}, nil
}
func (m *tagMemCache) FlushAll(context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := int64(len(m.entries))
	m.entries = make(map[string]any)
	m.tags = make(map[string]map[string]struct{})
	return n, nil
}

func TestFPCInvalidation_ProductPricePurgesTaggedPagesOnly(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	pdp := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	plp := cacheApp.Key(cacheApp.RoutePLP, "/products", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	other := cacheApp.Key(cacheApp.RoutePDP, "/products/other", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, pdp, cacheApp.PageEntry{HTML: "pdp"}, time.Minute, cacheApp.ProductTag("p1"))
	_ = backend.SetWithTags(ctx, plp, cacheApp.PageEntry{HTML: "plp"}, time.Minute, cacheApp.ProductTag("p1"), cacheApp.ProductTag("p2"))
	_ = backend.SetWithTags(ctx, other, cacheApp.PageEntry{HTML: "other"}, time.Minute, cacheApp.ProductTag("p2"))

	listingOnly := cacheApp.Key(cacheApp.RoutePLP, "/products?page=2", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, listingOnly, cacheApp.PageEntry{HTML: "listing"}, time.Minute, cacheApp.ListingTag())

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithVisibilityListingPurge(true)
	if err := sub.HandlePriceUpserted(ctx, event.New(pricing.EventPriceUpserted, "test", pricing.PriceUpsertedData{ProductID: "p1"})); err != nil {
		t.Fatal(err)
	}

	if _, ok := backend.entries[pdp]; ok {
		t.Fatal("PDP tagged with p1 must be purged")
	}
	if _, ok := backend.entries[plp]; ok {
		t.Fatal("PLP tagged with p1 must be purged")
	}
	if _, ok := backend.entries[listingOnly]; ok {
		t.Fatal("listing shell must be purged so restocked/priced products can reappear")
	}
	if _, ok := backend.entries[other]; !ok {
		t.Fatal("unrelated product page must remain")
	}
}

func TestFPCInvalidation_PriceDoesNotPurgeListingWhenEnforceOff(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	listingOnly := cacheApp.Key(cacheApp.RoutePLP, "/products?page=2", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, listingOnly, cacheApp.PageEntry{HTML: "listing"}, time.Minute, cacheApp.ListingTag())
	pdp := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, pdp, cacheApp.PageEntry{HTML: "pdp"}, time.Minute, cacheApp.ProductTag("p1"))

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}) // enforce off
	if err := sub.HandlePriceUpserted(ctx, event.New(pricing.EventPriceUpserted, "test", pricing.PriceUpsertedData{ProductID: "p1"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[pdp]; ok {
		t.Fatal("PDP tagged with p1 must still be purged")
	}
	if _, ok := backend.entries[listingOnly]; !ok {
		t.Fatal("listing shell must remain when visibility enforce is off")
	}
}

func TestFPCInvalidation_CategoryAndPageAndStock(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	catKey := cacheApp.Key(cacheApp.RouteCategory, "/categories/shoes", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	pageKey := cacheApp.Key(cacheApp.RouteCMS, "/pages/about", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, catKey, cacheApp.PageEntry{HTML: "c"}, time.Minute, cacheApp.CategoryTag("c1"))
	_ = backend.SetWithTags(ctx, pageKey, cacheApp.PageEntry{HTML: "p"}, time.Minute, cacheApp.PageTag("page-1"))

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{})
	if err := sub.HandleCategoryUpdated(ctx, event.New(catalog.EventCategoryUpdated, "test", catalog.CategoryUpdatedData{CategoryID: "c1"})); err != nil {
		t.Fatal(err)
	}
	if err := sub.HandlePageDeleted(ctx, event.New(cms.EventPageDeleted, "test", cms.PageDeletedData{PageID: "page-1"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[catKey]; ok {
		t.Fatal("category page must be purged")
	}
	if _, ok := backend.entries[pageKey]; ok {
		t.Fatal("CMS page must be purged")
	}
	pdp := cacheApp.Key(cacheApp.RoutePDP, "/products/x", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, pdp, cacheApp.PageEntry{HTML: "pdp"}, time.Minute, cacheApp.ProductTag("p9"))
	listing := cacheApp.Key(cacheApp.RoutePLP, "/products", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, listing, cacheApp.PageEntry{HTML: "plp"}, time.Minute, cacheApp.ListingTag())
	sub.WithVisibilityListingPurge(true)
	if err := sub.HandleStockUpdated(ctx, event.New(inventory.EventStockUpdated, "test", inventory.StockUpdatedData{ProductID: "p9"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[pdp]; ok {
		t.Fatal("stock update must purge product-tagged PDP")
	}
	if _, ok := backend.entries[listing]; ok {
		t.Fatal("stock update must purge listing shell when enforce on")
	}
}

func TestFPCInvalidation_FooterChromeFollowsLinkChanges(t *testing.T) {
	ctx := context.Background()
	const linked = "page-linked"
	shell := func(backend *tagMemCache) string {
		t.Helper()
		key := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
		if err := backend.SetWithTags(ctx, key, cacheApp.PageEntry{HTML: "pdp"}, time.Minute,
			cacheApp.ProductTag("widget"), cacheApp.FooterMenuTag(), cacheApp.IdentityTag("store-1")); err != nil {
			t.Fatal(err)
		}
		return key
	}

	t.Run("body edit keeps footer shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, Slug: "about", Active: true})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("body-only edit of a footer target must leave the storefront shell")
		}
	})

	t.Run("active change of footer target purges shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, ActiveChanged: true})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; ok {
			t.Fatal("active change of a footer target must purge pages tagged the way buildLayoutData tags them")
		}
	})

	t.Run("active change of unlinked page keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: "page-blog", ActiveChanged: true})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("active change of a page the footer does not link must leave the shell")
		}
	})

	t.Run("slug change of footer target purges shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, OldSlug: "about"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; ok {
			t.Fatal("slug change of a footer target must purge the footer shell")
		}
	})

	t.Run("slug change of unlinked page keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: "page-blog", OldSlug: "blog"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("slug change of a page the footer does not link must leave the shell")
		}
	})

	t.Run("menu lookup error purges shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{err: errors.New("db")})
		err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, OldSlug: "about"}))
		if err == nil {
			t.Fatal("lookup error must surface")
		}
		if _, ok := backend.entries[key]; ok {
			t.Fatal("lookup error must still purge the footer shell")
		}
	})

	t.Run("delete of footer target purges shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageDeleted(ctx, event.New(cms.EventPageDeleted, "test", cms.PageDeletedData{PageID: linked})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; ok {
			t.Fatal("deleting a footer target must purge the footer shell")
		}
	})

	t.Run("delete of unrelated page keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked})
		if err := sub.HandlePageDeleted(ctx, event.New(cms.EventPageDeleted, "test", cms.PageDeletedData{PageID: "page-other", Slug: "other"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("unrelated page delete must leave the footer shell")
		}
	})

	t.Run("delete of page url keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{url: "/pages/about"})
		if err := sub.HandlePageDeleted(ctx, event.New(cms.EventPageDeleted, "test", cms.PageDeletedData{PageID: "page-about", Slug: "about"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("a footer URL is copied into the href, so deleting the page must leave the shell")
		}
	})

	t.Run("inactive footer item keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(footerLinkMenus{pageID: linked, inactive: true})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, OldSlug: "about"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("a slug change of a page that is only on an inactive item must leave the shell")
		}
	})

	t.Run("child of inactive parent keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		now := time.Now().UTC()
		parent := cms.NewMenuItemFromDB("parent", "menu-footer", "", "Parent", cms.LinkTypeURL, "/", 0, false, now, now)
		child := cms.NewMenuItemFromDB("child", "menu-footer", "parent", "About", cms.LinkTypePage, linked, 1, true, now, now)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(fixedFooterMenu{active: true, items: []*cms.MenuItem{parent, child}})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, OldSlug: "about"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("a slug change of a hidden child must leave the shell")
		}
	})

	t.Run("child of inactive grandparent keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		now := time.Now().UTC()
		grand := cms.NewMenuItemFromDB("grand", "menu-footer", "", "Grand", cms.LinkTypeURL, "/", 0, false, now, now)
		parent := cms.NewMenuItemFromDB("parent", "menu-footer", "grand", "Parent", cms.LinkTypeURL, "/parent", 1, true, now, now)
		child := cms.NewMenuItemFromDB("child", "menu-footer", "parent", "About", cms.LinkTypePage, linked, 2, true, now, now)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(fixedFooterMenu{active: true, items: []*cms.MenuItem{grand, parent, child}})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, ActiveChanged: true})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("a change of a child under an inactive ancestor must leave the shell")
		}
	})

	t.Run("child of active parent purges shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		now := time.Now().UTC()
		parent := cms.NewMenuItemFromDB("parent", "menu-footer", "", "Parent", cms.LinkTypeURL, "/", 0, true, now, now)
		child := cms.NewMenuItemFromDB("child", "menu-footer", "parent", "About", cms.LinkTypePage, linked, 1, true, now, now)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(fixedFooterMenu{active: true, items: []*cms.MenuItem{parent, child}})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, OldSlug: "about"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; ok {
			t.Fatal("a slug change of a visible child must purge the footer shell")
		}
	})

	t.Run("inactive menu keeps shell", func(t *testing.T) {
		backend := newTagMemCache()
		key := shell(backend)
		now := time.Now().UTC()
		item := cms.NewMenuItemFromDB("item-page", "menu-footer", "", "About", cms.LinkTypePage, linked, 0, true, now, now)
		sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).WithMenus(fixedFooterMenu{active: false, items: []*cms.MenuItem{item}})
		if err := sub.HandlePageUpdated(ctx, event.New(cms.EventPageUpdated, "test", cms.PageUpdatedData{PageID: linked, OldSlug: "about"})); err != nil {
			t.Fatal(err)
		}
		if _, ok := backend.entries[key]; !ok {
			t.Fatal("an inactive footer menu must leave the shell")
		}
	})
}

type fixedFooterMenu struct {
	active bool
	items  []*cms.MenuItem
}

func (fixedFooterMenu) List(context.Context) ([]*cms.Menu, error) { return nil, nil }
func (fixedFooterMenu) FindByID(context.Context, string) (*cms.MenuWithItems, error) {
	return nil, nil
}
func (m fixedFooterMenu) FindByCode(_ context.Context, code string) (*cms.MenuWithItems, error) {
	if code != "footer" {
		return nil, nil
	}
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", m.active, now, now)
	return &cms.MenuWithItems{Menu: menu, Items: m.items}, nil
}
func (fixedFooterMenu) Save(context.Context, *cms.MenuWithItems) error { return nil }

type footerLinkMenus struct {
	pageID   string
	url      string
	inactive bool
	err      error
}

func (footerLinkMenus) List(context.Context) ([]*cms.Menu, error) { return nil, nil }
func (footerLinkMenus) FindByID(context.Context, string) (*cms.MenuWithItems, error) {
	return nil, nil
}
func (m footerLinkMenus) FindByCode(_ context.Context, code string) (*cms.MenuWithItems, error) {
	if m.err != nil {
		return nil, m.err
	}
	if code != "footer" || (m.pageID == "" && m.url == "") {
		return nil, nil
	}
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, time.Now().UTC(), time.Now().UTC())
	var items []*cms.MenuItem
	if m.pageID != "" {
		now := time.Now().UTC()
		item := cms.NewMenuItemFromDB("item-page", menu.ID(), "", "About", cms.LinkTypePage, m.pageID, 0, !m.inactive, now, now)
		items = append(items, item)
	}
	if m.url != "" {
		item, err := cms.NewMenuItem("item-url", menu.ID(), "", "About", cms.LinkTypeURL, m.url, 1)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return &cms.MenuWithItems{Menu: menu, Items: items}, nil
}
func (footerLinkMenus) Save(context.Context, *cms.MenuWithItems) error { return nil }

func TestPageUpdate_RewriteFailureStillPurgesFooter(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	key := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	if err := backend.SetWithTags(ctx, key, cacheApp.PageEntry{HTML: "pdp"}, time.Minute,
		cacheApp.ProductTag("widget"), cacheApp.FooterMenuTag(), cacheApp.IdentityTag("store-1")); err != nil {
		t.Fatal(err)
	}

	bus := event.NewBus(logger.NewWithWriter(io.Discard, "error"))
	bus.On(cms.EventPageUpdated, func(context.Context, event.Event) error {
		return errors.New("slug claimed")
	})
	cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).
		WithMenus(footerLinkMenus{pageID: "page-1"}).
		Register(bus)

	now := time.Now().UTC()
	page := cms.NewPageFromDB("page-1", "about", "About", "<p>Hello</p>", "", true, now, now)
	h := admin.NewPageAdminHandler(pageRepoStub{page: page}, bus)
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/v1/admin/pages/{id}", h.Update())
	raw, _ := json.Marshal(map[string]string{"slug": "about-2"})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/v1/admin/pages/page-1", bytes.NewReader(raw)))
	bus.Drain(2 * time.Second)

	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.Bytes())
	}
	if _, ok := backend.entries[key]; ok {
		t.Fatal("a failed rewrite must still remove the product page tagged fpc:footer")
	}
}

type pageRepoStub struct {
	page *cms.Page
}

func (s pageRepoStub) FindByID(context.Context, string) (*cms.Page, error) { return s.page, nil }
func (pageRepoStub) FindBySlug(context.Context, string) (*cms.Page, error) { return nil, nil }
func (pageRepoStub) FindActiveBySlug(context.Context, string) (*cms.Page, error) {
	return nil, nil
}
func (pageRepoStub) List(context.Context, int, int) ([]*cms.Page, error) { return nil, nil }
func (pageRepoStub) Create(context.Context, *cms.Page) error             { return nil }
func (pageRepoStub) Update(context.Context, *cms.Page) error             { return nil }
func (pageRepoStub) Delete(context.Context, string) error                { return nil }

func TestDeleteTagRetry_DetachesAndRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	backend := newTagMemCache()
	key := cacheApp.Key(cacheApp.RouteHome, "/", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	if err := backend.SetWithTags(context.Background(), key, cacheApp.PageEntry{HTML: "old"}, time.Minute, cacheApp.IdentityTag("s1")); err != nil {
		t.Fatal(err)
	}
	flaky := &flakyTagCache{inner: backend, fail: 1}
	n, err := cacheApp.DeleteTagRetry(ctx, flaky, cacheApp.IdentityTag("s1"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deleted %d", n)
	}
	if _, ok := backend.entries[key]; ok {
		t.Fatal("identity tag must be gone after the retry")
	}
	if flaky.calls != 2 {
		t.Fatalf("calls %d", flaky.calls)
	}
	if flaky.errAtCall != nil {
		t.Fatal("retry must run on a detached context")
	}
	if len(flaky.ctxs) != 2 || flaky.ctxs[0] == flaky.ctxs[1] {
		t.Fatal("each attempt must have its own context")
	}
	for _, attempt := range flaky.ctxs {
		if _, ok := attempt.Deadline(); !ok {
			t.Fatal("each attempt must have a deadline")
		}
	}

	always := &flakyTagCache{inner: newTagMemCache(), fail: 2}
	if _, err := cacheApp.DeleteTagRetry(context.Background(), always, cacheApp.FooterMenuTag()); err == nil {
		t.Fatal("two failures must surface")
	}

	timedOut := &flakyTagCache{inner: newTagMemCache(), fail: 1, failErr: context.DeadlineExceeded}
	if _, err := cacheApp.DeleteTagRetry(context.Background(), timedOut, cacheApp.FooterMenuTag()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline error = %v", err)
	}
	if timedOut.calls != 1 {
		t.Fatalf("deadline calls %d, want 1", timedOut.calls)
	}
}

// PR-2120: each menu save purges the pages that read that menu only.
func TestMenuSaveTag_PurgesItsOwnMenu(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	footerPage := cacheApp.Key(cacheApp.RouteHome, "/", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	headerPage := cacheApp.Key(cacheApp.RouteHome, "/en/", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	if err := backend.SetWithTags(ctx, footerPage, cacheApp.PageEntry{HTML: "footer"}, time.Minute, cacheApp.FooterMenuTag()); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetWithTags(ctx, headerPage, cacheApp.PageEntry{HTML: "header"}, time.Minute, cacheApp.HeaderMenuTag()); err != nil {
		t.Fatal(err)
	}
	if got := cacheApp.MenuSaveTag("other"); got != "" {
		t.Fatalf("other menu tag = %q", got)
	}
	if !cacheApp.IsFPCTag(cacheApp.HeaderMenuTag()) {
		t.Fatal("fpc:header must count as a full-page tag")
	}
	if _, err := backend.DeleteByTag(ctx, cacheApp.MenuSaveTag(" header ")); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[headerPage]; ok {
		t.Fatal("header save must drop fpc:header")
	}
	if _, ok := backend.entries[footerPage]; !ok {
		t.Fatal("header save must leave fpc:footer")
	}
	if _, err := backend.DeleteByTag(ctx, cacheApp.MenuSaveTag("footer")); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[footerPage]; ok {
		t.Fatal("footer save must drop fpc:footer")
	}
}

type flakyTagCache struct {
	inner     *tagMemCache
	fail      int
	failErr   error
	calls     int
	ctxs      []context.Context
	errAtCall error
}

func (f *flakyTagCache) Get(key string, dest any) (bool, error) { return f.inner.Get(key, dest) }
func (f *flakyTagCache) Set(key string, value any, ttl time.Duration) error {
	return f.inner.Set(key, value, ttl)
}
func (f *flakyTagCache) Incr(string, int64, time.Duration) (int64, error) { return 0, nil }
func (f *flakyTagCache) CompareAndSubtract(string, int64) (int64, error)  { return 0, nil }
func (f *flakyTagCache) SetWithTags(ctx context.Context, key string, value any, ttl time.Duration, tags ...string) error {
	return f.inner.SetWithTags(ctx, key, value, ttl, tags...)
}
func (f *flakyTagCache) Delete(key string) error { return f.inner.Delete(key) }
func (f *flakyTagCache) DeleteByTag(ctx context.Context, tag string) (int64, error) {
	f.calls++
	f.ctxs = append(f.ctxs, ctx)
	f.errAtCall = ctx.Err()
	if f.calls <= f.fail {
		if f.failErr != nil {
			return 0, f.failErr
		}
		return 0, errors.New("purge blip")
	}
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	return f.inner.DeleteByTag(ctx, tag)
}
func (f *flakyTagCache) Stats(ctx context.Context) (cache.Stats, error) {
	return f.inner.Stats(ctx)
}
func (f *flakyTagCache) FlushAll(ctx context.Context) (int64, error)  { return f.inner.FlushAll(ctx) }
func (f *flakyTagCache) DeleteByPrefix(context.Context, string) error { return nil }

// decodeErrCache returns a Get error for configured keys while still
// storing them so Delete can clear corrupt entries.
type decodeErrCache struct {
	*tagMemCache
	errKeys map[string]error
}

func (c *decodeErrCache) Get(key string, dest any) (bool, error) {
	if err, ok := c.errKeys[key]; ok {
		return false, err
	}
	return c.tagMemCache.Get(key, dest)
}

func TestPurgeURL_DeletesDespiteGetDecodeError(t *testing.T) {
	inner := newTagMemCache()
	stores := []cacheApp.StoreVary{{ID: "s1", Language: "en", Currency: "EUR"}}
	path := "/products/widget"
	guest := cacheApp.Key(cacheApp.RoutePDP, path, "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	auth := cacheApp.Key(cacheApp.RoutePDP, path, "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthAuthenticated})
	_ = inner.Set(guest, cacheApp.PageEntry{HTML: "g"}, time.Minute)
	_ = inner.Set(auth, cacheApp.PageEntry{HTML: "a"}, time.Minute)

	decodeErr := errors.New("corrupt page entry")
	backend := &decodeErrCache{tagMemCache: inner, errKeys: map[string]error{guest: decodeErr}}
	svc := cacheApp.NewAdminService(backend, nil)

	res, err := svc.PurgeURL(context.Background(), path, stores)
	if !errors.Is(err, decodeErr) {
		t.Fatalf("err = %v, want decode error", err)
	}
	if res.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1 (auth hit only; corrupt guest not counted)", res.Deleted)
	}
	if _, ok := inner.entries[guest]; ok {
		t.Fatal("corrupt guest key must still be deleted")
	}
	if _, ok := inner.entries[auth]; ok {
		t.Fatal("auth key must be deleted")
	}
}

func TestPurgeURL_DeletesVaryKeysOnly(t *testing.T) {
	backend := newTagMemCache()
	svc := cacheApp.NewAdminService(backend, nil)
	stores := []cacheApp.StoreVary{{ID: "s1", Language: "en", Currency: "EUR"}}
	path := "/products/widget"
	route := cacheApp.RoutePDP
	guest := cacheApp.Key(route, path, "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	auth := cacheApp.Key(route, path, "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthAuthenticated})
	other := cacheApp.Key(route, "/products/other", "", cacheApp.Vary{Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest})
	_ = backend.Set(guest, cacheApp.PageEntry{HTML: "g"}, time.Minute)
	_ = backend.Set(auth, cacheApp.PageEntry{HTML: "a"}, time.Minute)
	_ = backend.Set(other, cacheApp.PageEntry{HTML: "o"}, time.Minute)

	res, err := svc.PurgeURL(context.Background(), path, stores)
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 2 {
		t.Fatalf("deleted = %d, want 2", res.Deleted)
	}
	if _, ok := backend.entries[guest]; ok {
		t.Fatal("guest key must be deleted")
	}
	if _, ok := backend.entries[auth]; ok {
		t.Fatal("auth key must be deleted")
	}
	if _, ok := backend.entries[other]; !ok {
		t.Fatal("other path must remain")
	}
}

func TestPurgeURLKeys_KeepsAttrQuery(t *testing.T) {
	path, keys, err := cacheApp.PurgeURLKeys("/products?page=2&attr_color=red&utm_source=x", []cacheApp.StoreVary{{ID: "s1", Language: "en", Currency: "EUR"}})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/products" {
		t.Fatalf("path = %q", path)
	}
	// guest+auth × enforce off/on
	if len(keys) != 4 {
		t.Fatalf("keys = %d, want 4", len(keys))
	}
	want := cacheApp.Key(cacheApp.RoutePLP, "/products", "page=2&attr_color=red&utm_source=x", cacheApp.Vary{
		Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest,
	}, "attr_color")
	found := false
	for _, k := range keys {
		if k == want {
			found = true
		}
		if strings.Contains(k, "utm_source") {
			t.Fatalf("tracking param leaked into key: %q", k)
		}
	}
	if !found {
		t.Fatalf("missing attr_/page key among %#v (want %q)", keys, want)
	}
}

func TestPurgeURLKeys_ExpandsQueryLang(t *testing.T) {
	_, keys, err := cacheApp.PurgeURLKeys("/products/widget?lang=de", []cacheApp.StoreVary{{ID: "s1", Language: "en", Currency: "EUR"}})
	if err != nil {
		t.Fatal(err)
	}
	wantDE := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{
		Store: "s1", Language: "de", Currency: "EUR", AuthState: cacheApp.AuthGuest,
	})
	wantEN := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{
		Store: "s1", Language: "en", Currency: "EUR", AuthState: cacheApp.AuthGuest,
	})
	var haveDE, haveEN bool
	for _, k := range keys {
		if k == wantDE {
			haveDE = true
		}
		if k == wantEN {
			haveEN = true
		}
	}
	if !haveDE || !haveEN {
		t.Fatalf("want both en and de guest keys among %#v", keys)
	}
}

func TestFPCInvalidation_ProductCreatedPurgesListingTag(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	plp := cacheApp.Key(cacheApp.RoutePLP, "/products", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, plp, cacheApp.PageEntry{HTML: "plp"}, time.Minute, cacheApp.ListingTag())

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{})
	if err := sub.HandleProductCreated(ctx, event.New(catalog.EventProductCreated, "test", catalog.ProductCreatedData{ProductID: "brand-new"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[plp]; ok {
		t.Fatal("listing shell must be purged on product create")
	}
}

func TestFPCInvalidation_CategoryCreatedPurgesNavigationTag(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	home := cacheApp.Key(cacheApp.RouteHome, "/", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, home, cacheApp.PageEntry{HTML: "home"}, time.Minute, cacheApp.NavigationTag())

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{})
	if err := sub.HandleCategoryCreated(ctx, event.New(catalog.EventCategoryCreated, "test", catalog.CategoryCreatedData{CategoryID: "new-cat"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[home]; ok {
		t.Fatal("navigation shell must be purged on category create")
	}
}

func TestFPCInvalidation_AfterProductsIndexed(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	plp := cacheApp.Key(cacheApp.RoutePLP, "/products", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	pdp := cacheApp.Key(cacheApp.RoutePDP, "/products/widget", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, plp, cacheApp.PageEntry{HTML: "plp"}, time.Minute, cacheApp.ListingTag())
	_ = backend.SetWithTags(ctx, pdp, cacheApp.PageEntry{HTML: "pdp"}, time.Minute, cacheApp.ProductTag("p1"))

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{})
	if err := sub.AfterProductsIndexed(ctx, []string{"p1"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[plp]; ok {
		t.Fatal("listing must be purged after index")
	}
	if _, ok := backend.entries[pdp]; ok {
		t.Fatal("product page must be purged after index")
	}
}

// TestFPCInvalidation_ProductUpdated_FansOutToBundleParents pins PR-1080:
// leaf product updates also purge parent kit PDP tags.
func TestFPCInvalidation_ProductUpdated_FansOutToBundleParents(t *testing.T) {
	backend := newTagMemCache()
	ctx := context.Background()
	leafPDP := cacheApp.Key(cacheApp.RoutePDP, "/products/leaf", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	parentPDP := cacheApp.Key(cacheApp.RoutePDP, "/products/kit", "", cacheApp.Vary{AuthState: cacheApp.AuthGuest})
	_ = backend.SetWithTags(ctx, leafPDP, cacheApp.PageEntry{HTML: "leaf"}, time.Minute, cacheApp.ProductTag("leaf"))
	_ = backend.SetWithTags(ctx, parentPDP, cacheApp.PageEntry{HTML: "kit"}, time.Minute, cacheApp.ProductTag("parent"))

	sub := cacheApp.NewFPCInvalidationSubscriber(backend, &mockLogger{}).
		WithBundleParents(&fakeBundleParents{byComponent: map[string][]string{
			"leaf": {"parent"},
		}})
	if err := sub.HandleProductUpdated(ctx, event.New(catalog.EventProductUpdated, "test", catalog.ProductUpdatedData{ProductID: "leaf"})); err != nil {
		t.Fatal(err)
	}
	if _, ok := backend.entries[leafPDP]; ok {
		t.Fatal("leaf PDP must be purged")
	}
	if _, ok := backend.entries[parentPDP]; ok {
		t.Fatal("parent kit PDP must be purged")
	}
}
