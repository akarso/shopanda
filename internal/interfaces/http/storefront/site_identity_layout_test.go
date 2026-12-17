package storefront_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	corei18n "github.com/akarso/shopanda/i18n"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/application/siteidentity"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

func repoThemesRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
	themes := filepath.Join(root, "themes")
	if _, err := os.Stat(filepath.Join(themes, "default", "theme.yaml")); err != nil {
		t.Fatalf("themes/default: %v", err)
	}
	return themes
}

// loadDefaultTheme loads the default theme with the core packs, as serve
// does (PR-2234): English plural forms come from i18n/packs/en.yaml.
func loadDefaultTheme(t *testing.T) *theme.Engine {
	t.Helper()
	engine, err := themeapp.Load(filepath.Join(repoThemesRoot(t), "default"), theme.WithSlotSource(nil), theme.WithMessages(corePackCatalog(t)))
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func corePackCatalog(t *testing.T) *i18n.Catalog {
	t.Helper()
	packs, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		t.Fatal(err)
	}
	return i18n.NewCatalog(i18n.NewPackLayer(packs...))
}

func loadStarterTheme(t *testing.T) *theme.Engine {
	t.Helper()
	engine, err := themeapp.Load(filepath.Join(repoThemesRoot(t), "_starter"), theme.WithSlotSource(nil))
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

type layoutSiteRepo struct {
	row *store.SiteIdentity
	err error
}

func (m *layoutSiteRepo) Get(context.Context, string) (*store.SiteIdentity, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.row == nil {
		return nil, nil
	}
	cp := *m.row
	return &cp, nil
}
func (m *layoutSiteRepo) Save(context.Context, store.SiteIdentity) error { return nil }
func (m *layoutSiteRepo) Mutate(context.Context, string, func(*store.SiteIdentity) (store.SiteIdentity, error)) (store.SiteIdentity, error) {
	return store.SiteIdentity{}, nil
}

type layoutStores struct{ st *store.Store }

func (m layoutStores) FindByID(_ context.Context, id string) (*store.Store, error) {
	if m.st != nil && m.st.ID == id {
		return m.st, nil
	}
	return nil, nil
}
func (m layoutStores) FindByCode(context.Context, string) (*store.Store, error) {
	return nil, nil
}
func (m layoutStores) FindByDomain(context.Context, string) (*store.Store, error) {
	return nil, nil
}
func (m layoutStores) FindDefault(context.Context) (*store.Store, error) { return m.st, nil }
func (m layoutStores) FindAll(context.Context) ([]store.Store, error)    { return nil, nil }
func (m layoutStores) Create(context.Context, *store.Store) error        { return nil }
func (m layoutStores) Update(context.Context, *store.Store) error        { return nil }

type layoutAssets struct {
	urls map[string]string
}

func (m layoutAssets) PublicImageURL(_ context.Context, id string) (string, error) {
	u, ok := m.urls[id]
	if !ok {
		return "", apperror.Validation("media asset not found")
	}
	return u, nil
}

type warnLog struct {
	events []string
}

func (w *warnLog) Info(string, map[string]interface{})           {}
func (w *warnLog) Error(string, error, map[string]interface{})   {}
func (w *warnLog) Warn(event string, _ map[string]interface{}) {
	w.events = append(w.events, event)
}

func testStore(t *testing.T) store.Store {
	t.Helper()
	st, err := store.NewStore("store-1", "pl", "DBA Name", "PLN", "PL", "pl", "pl.example.com")
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func homeWithBranding(t *testing.T, engine *theme.Engine, svc *siteidentity.Service, st *store.Store, log logger.Logger) string {
	t.Helper()
	h := storefront.NewStorefrontHandler(
		engine,
		&mockStorefrontRepo{},
		newStorefrontCategoryMock(),
		composition.NewPipeline[composition.ProductContext](),
		composition.NewPipeline[composition.ListingContext](),
		newStorefrontSearchMock(),
	).WithSiteIdentity(svc)
	if log != nil {
		h = h.WithLog(log)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(store.WithStore(req.Context(), st))
	rec := httptest.NewRecorder()
	newStorefrontRouter(h).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestStorefrontHandler_Home_DefaultTheme_RootRelativeMedia(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	row := store.NewSiteIdentityFromDB(st.ID, "Acme Title", "Friendly tagline", "logo-1", "fav-1", false, false, now)
	svc := siteidentity.NewService(
		&layoutSiteRepo{row: row},
		layoutStores{st: &st},
		layoutAssets{urls: map[string]string{
			"logo-1": "/media/uploads/logo.png",
			"fav-1":  "/media/uploads/favicon.ico",
		}},
	) // empty public base — Absolutize must not blank storefront URLs

	body := homeWithBranding(t, loadDefaultTheme(t), svc, &st, nil)
	for _, want := range []string{
		`src="/media/uploads/logo.png"`,
		`Acme Title`,
		`Friendly tagline`,
		`href="/media/uploads/favicon.ico"`,
		`type="image/x-icon"`,
		`alt=""`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
	if strings.Contains(body, `site-brand__mark`) || strings.Contains(body, "Merchant-ready") {
		t.Fatalf("unexpected fallback mark or hardcoded tagline:\n%s", body)
	}
}

func TestStorefrontHandler_Home_DefaultTheme_KeepsRelativeWhenBaseSet(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	row := store.NewSiteIdentityFromDB(st.ID, "Acme", "Tag", "logo-1", "fav-1", false, false, now)
	svc := siteidentity.NewService(
		&layoutSiteRepo{row: row},
		layoutStores{st: &st},
		layoutAssets{urls: map[string]string{
			"logo-1": "/media/uploads/logo.png",
			"fav-1":  "/media/uploads/favicon.svg",
		}},
	).WithPublicBaseURL("https://shop.example")

	body := homeWithBranding(t, loadDefaultTheme(t), svc, &st, nil)
	// Storefront ResolvePublic does not Absolutize — relative stays relative.
	if !strings.Contains(body, `src="/media/uploads/logo.png"`) {
		t.Fatalf("storefront must keep root-relative even when public base is set:\n%s", body)
	}
	// html/template escapes '+' in attribute values.
	if !strings.Contains(body, `type="image/svg`) || !strings.Contains(body, `xml"`) {
		t.Fatalf("missing svg favicon type:\n%s", body)
	}
	if got := svc.LogoURL(context.Background(), st.ID); got != "https://shop.example/media/uploads/logo.png" {
		t.Fatalf("mail LogoURL=%q", got)
	}
}

func TestStorefrontHandler_Home_StarterInheritsBranding(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	row := store.NewSiteIdentityFromDB(st.ID, "Starter Brand", "Child inherits", "logo-1", "", false, false, now)
	svc := siteidentity.NewService(
		&layoutSiteRepo{row: row},
		layoutStores{st: &st},
		layoutAssets{urls: map[string]string{"logo-1": "/media/logo.png"}},
	)
	body := homeWithBranding(t, loadStarterTheme(t), svc, &st, nil)
	if !strings.Contains(body, `src="/media/logo.png"`) || !strings.Contains(body, "Starter Brand") || !strings.Contains(body, "Child inherits") {
		t.Fatalf("starter did not inherit branding chrome:\n%s", body)
	}
}

func TestStorefrontHandler_Home_EmptyTaglineAndMissingLogo(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	row := store.NewSiteIdentityFromDB(st.ID, "Title Only", "", "", "", false, false, now)
	svc := siteidentity.NewService(&layoutSiteRepo{row: row}, layoutStores{st: &st}, layoutAssets{})
	body := homeWithBranding(t, loadDefaultTheme(t), svc, &st, nil)
	if !strings.Contains(body, "Title Only") {
		t.Fatal("expected site title")
	}
	if !strings.Contains(body, `site-brand__mark`) {
		t.Fatal("expected S mark when logo missing")
	}
	if strings.Contains(body, "<small>") {
		t.Fatal("empty tagline must omit <small>")
	}
	if strings.Contains(body, `rel="icon"`) {
		t.Fatal("no favicon link when unset")
	}
}

func TestStorefrontHandler_Home_EmptyTitleFallsBackToStoreName(t *testing.T) {
	st := testStore(t)
	now := time.Now().UTC()
	row := store.NewSiteIdentityFromDB(st.ID, "", "Just tag", "", "", false, false, now)
	svc := siteidentity.NewService(&layoutSiteRepo{row: row}, layoutStores{st: &st}, layoutAssets{})
	body := homeWithBranding(t, loadDefaultTheme(t), svc, &st, nil)
	if !strings.Contains(body, "DBA Name") {
		t.Fatalf("empty title should keep store name:\n%s", body)
	}
	if !strings.Contains(body, "Just tag") {
		t.Fatalf("expected tagline:\n%s", body)
	}
}

func TestStorefrontHandler_Home_ResolvePublicErrorLogsAndFallsBack(t *testing.T) {
	st := testStore(t)
	svc := siteidentity.NewService(
		&layoutSiteRepo{err: errors.New("db down")},
		layoutStores{st: &st},
		layoutAssets{},
	)
	log := &warnLog{}
	body := homeWithBranding(t, loadDefaultTheme(t), svc, &st, log)
	if !strings.Contains(body, "DBA Name") {
		t.Fatalf("expected store-name fallback:\n%s", body)
	}
	if !strings.Contains(body, `site-brand__mark`) {
		t.Fatal("expected S mark on resolver failure")
	}
	found := false
	for _, e := range log.events {
		if e == "storefront.site_identity.load_failed" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected warn log, got %v", log.events)
	}
}
