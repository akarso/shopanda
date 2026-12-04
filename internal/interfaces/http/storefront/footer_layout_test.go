package storefront_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cmsApp "github.com/akarso/shopanda/internal/application/cms"
	"github.com/akarso/shopanda/internal/application/composition"
	storeidentity "github.com/akarso/shopanda/internal/application/storeidentity"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/interfaces/http/storefront"
)

func TestStorefrontHandler_Home_RendersFooterMenuAndIdentity(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	about, err := cms.NewPage("page-about", "about", "About", "<p>a</p>")
	if err != nil {
		t.Fatal(err)
	}
	privacy, err := cms.NewPage("page-privacy", "privacy", "Privacy", "<p>p</p>")
	if err != nil {
		t.Fatal(err)
	}
	privacy.SetActive(false)
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	aboutItem, err := cms.NewMenuItem("item-about", menu.ID(), "", "About us", cms.LinkTypePage, about.ID(), 0)
	if err != nil {
		t.Fatal(err)
	}
	child, err := cms.NewMenuItem("item-child", menu.ID(), aboutItem.ID(), "Sub page", cms.LinkTypeURL, "https://example.com/sub", 0)
	if err != nil {
		t.Fatal(err)
	}
	privItem, err := cms.NewMenuItem("item-priv", menu.ID(), "", "Privacy", cms.LinkTypePage, privacy.ID(), 1)
	if err != nil {
		t.Fatal(err)
	}
	repo := &mockMenuRepo{
		findByCodeFn: func(_ context.Context, code string) (*cms.MenuWithItems, error) {
			if code != "footer" {
				return nil, nil
			}
			return &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{aboutItem, child, privItem}}, nil
		},
	}
	resolver := cmsApp.NewMenuResolver(nil, menuTestPageRepo{byID: map[string]*cms.Page{
		about.ID():   about,
		privacy.ID(): privacy,
	}})
	idty, _ := store.NewIdentity(st.ID, "Acme Sp. z o.o.", "+48111222", "Mon–Fri\n9–17", "hello@acme.test", "", "")
	addr, _ := store.NewAddress(st.ID, store.AddressRoleGeneral, "Ul. Test 1", "", "Warszawa", "", "00-001", "PL", "")
	nip, _ := store.NewTaxIdentifier(st.ID, "pl_nip", "5252344022")
	ein, _ := store.NewTaxIdentifier(st.ID, "us_ein", "12-3456789")
	identity := storeidentity.NewService(
		&pubIdentityRepo{id: &idty, addr: &addr, tax: []store.TaxIdentifier{nip, ein}},
		&pubStoreRepo{st: &st},
		store.DefaultTaxIdentifierTypeRegistry(),
	)
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithMenus(repo, resolver).WithStoreIdentity(identity)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		`aria-label="Footer"`,
		`href="/pages/about"`,
		`About us`,
		`href="https://example.com/sub"`,
		`Sub page`,
		`Acme Sp. z o.o.`,
		`Ul. Test 1`,
		`48111222`,
		`NIP: 5252344022`,
		`mailto:hello@acme.test`,
		`class="site-footer__hours"`,
		"Mon–Fri\n9–17",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, "/pages/privacy") || strings.Contains(body, ">Privacy<") {
		t.Fatalf("inactive privacy page must stay off the footer:\n%s", body)
	}
	if strings.Contains(body, ">Legal<") || strings.Contains(body, "12-3456789") {
		t.Fatalf("hardcoded legal label or non-imprint tax leaked:\n%s", body)
	}
	css, err := os.ReadFile(filepath.Join(repoThemesRoot(t), "default", "static", "css", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(css), ".site-footer__hours") || !strings.Contains(string(css), "white-space: pre-line") {
		t.Fatal("hours must keep newlines")
	}
}

func TestStorefrontHandler_Home_OmitsEmptyFooterColumn(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	repo := &mockMenuRepo{
		findByCodeFn: func(_ context.Context, code string) (*cms.MenuWithItems, error) {
			if code != "footer" {
				return nil, nil
			}
			return &cms.MenuWithItems{Menu: menu}, nil
		},
	}
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithMenus(repo, cmsApp.NewMenuResolver(nil, menuTestPageRepo{})).
		WithLegalConfig(stubLegalConfig{
			legal.ScopedConfigKey(st.ID, legal.WeeeEnabledConfigKey):              true,
			legal.ScopedConfigKey(st.ID, legal.WeeeProducerRegistrationConfigKey): "PL-WEEE-1",
		})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "site-footer__menu") || strings.Contains(body, ">Legal<") || strings.Contains(body, ">Privacy<") {
		t.Fatalf("empty footer must omit the legal column:\n%s", body)
	}
	if !strings.Contains(body, "WEEE producer reg.: PL-WEEE-1") || !strings.Contains(body, "©") {
		t.Fatalf("weee line and copyright must stay:\n%s", body)
	}
}

func TestStorefrontHandler_Home_StarterInheritsFooterMenu(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	item, err := cms.NewMenuItem("item-1", menu.ID(), "", "Imprint", cms.LinkTypeURL, "/pages/imprint", 0)
	if err != nil {
		t.Fatal(err)
	}
	repo := &mockMenuRepo{
		findByCodeFn: func(_ context.Context, code string) (*cms.MenuWithItems, error) {
			if code != "footer" {
				return nil, nil
			}
			return &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{item}}, nil
		},
	}
	h := storefront.NewStorefrontHandler(
		loadStarterTheme(t),
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithMenus(repo, cmsApp.NewMenuResolver(nil, menuTestPageRepo{}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `href="/pages/imprint"`) || !strings.Contains(body, "Imprint") {
		t.Fatalf("starter did not inherit the footer menu:\n%s", body)
	}
	assertDisplayFontPreload(t, body)
}

func TestStorefrontHandler_Home_DropsChildOfUnresolvedParent(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	parentPage, err := cms.NewPage("page-parent", "privacy", "Privacy", "<p>p</p>")
	if err != nil {
		t.Fatal(err)
	}
	parentPage.SetActive(false)
	childPage, err := cms.NewPage("page-child", "cookies", "Cookies", "<p>c</p>")
	if err != nil {
		t.Fatal(err)
	}
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	parent, err := cms.NewMenuItem("item-parent", menu.ID(), "", "Privacy", cms.LinkTypePage, parentPage.ID(), 0)
	if err != nil {
		t.Fatal(err)
	}
	child, err := cms.NewMenuItem("item-child", menu.ID(), parent.ID(), "Cookies", cms.LinkTypePage, childPage.ID(), 0)
	if err != nil {
		t.Fatal(err)
	}
	repo := &mockMenuRepo{
		findByCodeFn: func(_ context.Context, code string) (*cms.MenuWithItems, error) {
			if code != "footer" {
				return nil, nil
			}
			return &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{parent, child}}, nil
		},
	}
	h := storefront.NewStorefrontHandler(
		loadDefaultTheme(t),
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithMenus(repo, cmsApp.NewMenuResolver(nil, menuTestPageRepo{byID: map[string]*cms.Page{
		parentPage.ID(): parentPage,
		childPage.ID():  childPage,
	}}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), &st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "/pages/cookies") || strings.Contains(body, "Cookies") || strings.Contains(body, "site-footer__menu") {
		t.Fatalf("published child under an unpublished parent must stay off the footer:\n%s", body)
	}
}
