package storefront

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cacheapp "github.com/akarso/shopanda/internal/application/cache"
	"github.com/akarso/shopanda/internal/application/composition"
	"github.com/akarso/shopanda/internal/application/siteidentity"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type fpcSiteRepo struct {
	row *store.SiteIdentity
	err error
}

func (m *fpcSiteRepo) Get(context.Context, string) (*store.SiteIdentity, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.row == nil {
		return nil, nil
	}
	cp := *m.row
	return &cp, nil
}
func (m *fpcSiteRepo) Save(context.Context, store.SiteIdentity) error { return nil }
func (m *fpcSiteRepo) Mutate(context.Context, string, func(*store.SiteIdentity) (store.SiteIdentity, error)) (store.SiteIdentity, error) {
	return store.SiteIdentity{}, nil
}

type fpcStores struct{ id string }

func (m fpcStores) FindByID(_ context.Context, id string) (*store.Store, error) {
	if id != m.id {
		return nil, nil
	}
	return &store.Store{ID: m.id, Name: "DBA"}, nil
}
func (m fpcStores) FindByCode(context.Context, string) (*store.Store, error) {
	return nil, nil
}
func (m fpcStores) FindByDomain(context.Context, string) (*store.Store, error) {
	return nil, nil
}
func (m fpcStores) FindDefault(context.Context) (*store.Store, error) { return nil, nil }
func (m fpcStores) FindAll(context.Context) ([]store.Store, error)    { return nil, nil }
func (m fpcStores) Create(context.Context, *store.Store) error        { return nil }
func (m fpcStores) Update(context.Context, *store.Store) error        { return nil }

type fpcAssets map[string]string

func (m fpcAssets) PublicImageURL(_ context.Context, id string) (string, error) {
	u, ok := m[id]
	if !ok {
		return "", apperror.Validation("media asset not found")
	}
	return u, nil
}

type fpcWarnLog struct {
	events []string
}

func (w *fpcWarnLog) Info(string, map[string]interface{})         {}
func (w *fpcWarnLog) Error(string, error, map[string]interface{}) {}
func (w *fpcWarnLog) Warn(event string, _ map[string]interface{}) {
	w.events = append(w.events, event)
}

var _ logger.Logger = (*fpcWarnLog)(nil)

func TestBuildLayoutData_SiteIdentityFPCTagAndSkip(t *testing.T) {
	st, err := store.NewStore("store-1", "pl", "DBA Name", "PLN", "PL", "pl", "pl.example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	row := store.NewSiteIdentityFromDB(st.ID, "Acme", "Tag", "logo-1", "", false, false, now)
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()

	t.Run("success_tags_and_does_not_skip", func(t *testing.T) {
		svc := siteidentity.NewService(
			&fpcSiteRepo{row: row},
			fpcStores{id: st.ID},
			fpcAssets{"logo-1": "/media/logo.png"},
		)
		h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).WithSiteIdentity(svc)

		ctx := cacheapp.ContextWithPageTagBag(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(ctx, &st))
		layout := h.buildLayoutData(req, nil, true)
		if layout.SiteName != "Acme" || layout.LogoURL != "/media/logo.png" {
			t.Fatalf("layout=%+v", layout)
		}
		wantTag := cacheapp.BrandingTag(st.ID)
		found := false
		for _, tag := range cacheapp.PageTags(req.Context()) {
			if tag == wantTag {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %q in %v", wantTag, cacheapp.PageTags(req.Context()))
		}
		if cacheapp.StoreSkipped(req.Context()) {
			t.Fatal("success must not SkipStore")
		}
	})

	t.Run("error_skips_store_and_does_not_tag", func(t *testing.T) {
		svc := siteidentity.NewService(
			&fpcSiteRepo{err: errors.New("db down")},
			fpcStores{id: st.ID},
			fpcAssets{},
		)
		log := &fpcWarnLog{}
		h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).WithSiteIdentity(svc).WithLog(log)

		ctx := cacheapp.ContextWithPageTagBag(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(ctx, &st))
		layout := h.buildLayoutData(req, nil, true)
		if layout.SiteName != "DBA Name" || layout.LogoURL != "" {
			t.Fatalf("expected store-name fallback, got %+v", layout)
		}
		if !cacheapp.StoreSkipped(req.Context()) {
			t.Fatal("branding failure must SkipStore")
		}
		for _, tag := range cacheapp.PageTags(req.Context()) {
			if tag == cacheapp.BrandingTag(st.ID) {
				t.Fatal("failure must not record BrandingTag")
			}
		}
		foundWarn := false
		for _, e := range log.events {
			if e == "storefront.site_identity.load_failed" {
				foundWarn = true
				break
			}
		}
		if !foundWarn {
			t.Fatalf("expected warn, got %v", log.events)
		}
	})
}
