package siteidentity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type memRepo struct {
	row *store.SiteIdentity
}

func (m *memRepo) Get(context.Context, string) (*store.SiteIdentity, error) {
	if m.row == nil {
		return nil, nil
	}
	cp := *m.row
	return &cp, nil
}

func (m *memRepo) Save(_ context.Context, id store.SiteIdentity) error {
	cp := id
	m.row = &cp
	return nil
}

func (m *memRepo) Mutate(_ context.Context, storeID string, fn func(*store.SiteIdentity) (store.SiteIdentity, error)) (store.SiteIdentity, error) {
	var cur *store.SiteIdentity
	if m.row != nil {
		cp := *m.row
		cur = &cp
	}
	next, err := fn(cur)
	if err != nil {
		return store.SiteIdentity{}, err
	}
	cp := next
	m.row = &cp
	return next, nil
}

type memStores struct {
	id string
}

func (m memStores) FindByID(_ context.Context, id string) (*store.Store, error) {
	if id != m.id {
		return nil, nil
	}
	return &store.Store{ID: m.id, Name: "Test"}, nil
}
func (m memStores) FindByCode(context.Context, string) (*store.Store, error)   { return nil, nil }
func (m memStores) FindByDomain(context.Context, string) (*store.Store, error) { return nil, nil }
func (m memStores) FindDefault(context.Context) (*store.Store, error)          { return nil, nil }
func (m memStores) FindAll(context.Context) ([]store.Store, error)             { return nil, nil }
func (m memStores) Create(context.Context, *store.Store) error                 { return nil }
func (m memStores) Update(context.Context, *store.Store) error                 { return nil }

type memAssets struct {
	urls map[string]string
	err  error
}

func (m memAssets) PublicImageURL(_ context.Context, assetID string) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	u, ok := m.urls[assetID]
	if !ok {
		return "", apperror.Validation("media asset not found")
	}
	return u, nil
}

type memConfig map[string]interface{}

func (m memConfig) Get(_ context.Context, key string) (interface{}, error) {
	return m[key], nil
}

func TestService_TitleOnlyKeepsLegacyLogo(t *testing.T) {
	repo := &memRepo{}
	cfg := memConfig{"store.logo": "https://legacy.example/old.png"}
	svc := NewService(repo, memStores{id: "s1"}, memAssets{urls: map[string]string{}}).
		WithConfig(cfg).
		WithPublicBaseURL("https://shop.example")

	patch := Patch{}
	_ = patch.Title.UnmarshalJSON([]byte(`"Acme"`))
	saved, err := svc.Apply(context.Background(), "s1", patch)
	if err != nil {
		t.Fatal(err)
	}
	if saved.LogoURL != "https://legacy.example/old.png" || saved.LogoCleared || saved.Title != "Acme" {
		t.Fatalf("after title-only apply: %+v", saved)
	}

	got, err := svc.Get(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if got.LogoURL != "https://legacy.example/old.png" {
		t.Fatalf("Get LogoURL=%q", got.LogoURL)
	}
	pub, err := svc.ResolvePublic(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if pub.LogoURL != "https://legacy.example/old.png" || pub.Title != "Acme" {
		t.Fatalf("ResolvePublic=%+v", pub)
	}
	if svc.LogoURL(context.Background(), "s1") != "https://legacy.example/old.png" {
		t.Fatalf("LogoURL=%q", svc.LogoURL(context.Background(), "s1"))
	}
}

func TestService_ClearStopsLegacyBackfill(t *testing.T) {
	repo := &memRepo{}
	cfg := memConfig{"store.logo": "https://legacy.example/old.png"}
	svc := NewService(repo, memStores{id: "s1"}, memAssets{urls: map[string]string{}}).WithConfig(cfg)

	set := Patch{}
	_ = set.Title.UnmarshalJSON([]byte(`"T"`))
	if _, err := svc.Apply(context.Background(), "s1", set); err != nil {
		t.Fatal(err)
	}
	clear := Patch{}
	_ = clear.LogoMediaID.UnmarshalJSON([]byte(`""`))
	view, err := svc.Apply(context.Background(), "s1", clear)
	if err != nil {
		t.Fatal(err)
	}
	if !view.LogoCleared || view.LogoURL != "" {
		t.Fatalf("cleared view=%+v", view)
	}
	if view.LogoLegacyURL != "https://legacy.example/old.png" {
		t.Fatalf("legacy note=%q", view.LogoLegacyURL)
	}
	if got := svc.LogoURL(context.Background(), "s1"); got != "" {
		t.Fatalf("mail LogoURL after clear=%q", got)
	}
}

func TestService_MediaLogoAbsolutizedForMail(t *testing.T) {
	repo := &memRepo{}
	assets := memAssets{urls: map[string]string{"asset-1": "/media/uploads/logo.png"}}
	svc := NewService(repo, memStores{id: "s1"}, assets).
		WithConfig(memConfig{"store.logo": "https://legacy.example/old.png"}).
		WithPublicBaseURL("https://shop.example")

	patch := Patch{}
	_ = patch.LogoMediaID.UnmarshalJSON([]byte(`"asset-1"`))
	saved, err := svc.Apply(context.Background(), "s1", patch)
	if err != nil {
		t.Fatal(err)
	}
	if saved.LogoURL != "/media/uploads/logo.png" {
		t.Fatalf("admin view=%q", saved.LogoURL)
	}
	if got := svc.LogoURL(context.Background(), "s1"); got != "https://shop.example/media/uploads/logo.png" {
		t.Fatalf("mail LogoURL=%q", got)
	}
}

func TestService_ResolverInfraErrorEmptyLogoKeepsTitle(t *testing.T) {
	now := time.Now().UTC()
	repo := &memRepo{row: store.NewSiteIdentityFromDB("s1", "Custom", "Tag", "asset-1", "", false, false, now)}
	assets := memAssets{err: errors.New("db down")}
	cfg := memConfig{"store.logo": "https://legacy.example/old.png"}
	svc := NewService(repo, memStores{id: "s1"}, assets).WithConfig(cfg).WithPublicBaseURL("https://shop.example")

	view, err := svc.Get(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if view.Title != "Custom" || view.Tagline != "Tag" || view.LogoURL != "" {
		t.Fatalf("%+v", view)
	}
	if got := svc.LogoURL(context.Background(), "s1"); got != "" {
		t.Fatalf("LogoURL must not fall back to legacy on infra error: %q", got)
	}
	pub, err := svc.ResolvePublic(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if pub.Title != "Custom" || pub.Tagline != "Tag" || pub.LogoURL != "" {
		t.Fatalf("%+v", pub)
	}
}

func TestService_PrivateAssetNoLegacyFallback(t *testing.T) {
	now := time.Now().UTC()
	repo := &memRepo{row: store.NewSiteIdentityFromDB("s1", "T", "", "priv", "", false, false, now)}
	assets := memAssets{err: apperror.Validation("media asset is not publicly addressable")}
	svc := NewService(repo, memStores{id: "s1"}, assets).
		WithConfig(memConfig{"store.logo": "https://legacy.example/old.png"})
	view, err := svc.Get(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if view.LogoURL != "" {
		t.Fatalf("private must not fall back: %q", view.LogoURL)
	}
}

func TestService_MissingAssetFallsBackToLegacy(t *testing.T) {
	now := time.Now().UTC()
	repo := &memRepo{row: store.NewSiteIdentityFromDB("s1", "T", "", "gone", "", false, false, now)}
	svc := NewService(repo, memStores{id: "s1"}, memAssets{urls: map[string]string{}}).
		WithConfig(memConfig{"store.logo": "https://legacy.example/old.png"})
	view, err := svc.Get(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if view.LogoURL != "https://legacy.example/old.png" {
		t.Fatalf("logo_url=%q", view.LogoURL)
	}
}

func TestService_PartialPatchKeepsFavicon(t *testing.T) {
	now := time.Now().UTC()
	repo := &memRepo{row: store.NewSiteIdentityFromDB("s1", "Old", "Tag", "", "fav-1", false, false, now)}
	assets := memAssets{urls: map[string]string{"fav-1": "/media/fav.png"}}
	svc := NewService(repo, memStores{id: "s1"}, assets)
	patch := Patch{}
	_ = patch.Title.UnmarshalJSON([]byte(`"New"`))
	view, err := svc.Apply(context.Background(), "s1", patch)
	if err != nil {
		t.Fatal(err)
	}
	if view.Title != "New" || view.FaviconMediaID != "fav-1" || view.Tagline != "Tag" {
		t.Fatalf("%+v", view)
	}
}

func TestAbsolutize_RequiresBaseForRelative(t *testing.T) {
	if Absolutize("", "/media/x.png") != "" {
		t.Fatal("relative without base must be empty")
	}
	if got := Absolutize("https://shop.example/", "/media/x.png"); got != "https://shop.example/media/x.png" {
		t.Fatalf("got %q", got)
	}
}

func TestService_ResolvePublicKeepsRootRelativeWithoutBase(t *testing.T) {
	now := time.Now().UTC()
	repo := &memRepo{row: store.NewSiteIdentityFromDB("s1", "Acme", "Tag", "logo-1", "fav-1", false, false, now)}
	svc := NewService(repo, memStores{id: "s1"}, memAssets{urls: map[string]string{
		"logo-1": "/media/uploads/logo.png",
		"fav-1":  "/media/uploads/favicon.ico",
	}})
	pub, err := svc.ResolvePublic(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if pub.LogoURL != "/media/uploads/logo.png" || pub.FaviconURL != "/media/uploads/favicon.ico" {
		t.Fatalf("ResolvePublic must keep root-relative: %+v", pub)
	}
	if got := svc.LogoURL(context.Background(), "s1"); got != "" {
		t.Fatalf("mail LogoURL without public base must be empty, got %q", got)
	}
	svc.WithPublicBaseURL("https://shop.example")
	svc.InvalidateBrandCache("s1")
	if got := svc.LogoURL(context.Background(), "s1"); got != "https://shop.example/media/uploads/logo.png" {
		t.Fatalf("mail LogoURL=%q", got)
	}
}

type countingConfig struct {
	vals map[string]interface{}
	gets *int
}

func (m countingConfig) Get(_ context.Context, key string) (interface{}, error) {
	if m.gets != nil {
		*m.gets++
	}
	return m.vals[key], nil
}

func TestService_ResolvePublicSkipsLegacyConfigWhenMediaOK(t *testing.T) {
	now := time.Now().UTC()
	repo := &memRepo{row: store.NewSiteIdentityFromDB("s1", "T", "", "logo-1", "", false, false, now)}
	gets := 0
	cfg := countingConfig{vals: map[string]interface{}{"store.logo": "https://legacy.example/old.png"}, gets: &gets}
	svc := NewService(repo, memStores{id: "s1"}, memAssets{urls: map[string]string{"logo-1": "/media/logo.png"}}).WithConfig(cfg)
	pub, err := svc.ResolvePublic(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if pub.LogoURL != "/media/logo.png" {
		t.Fatalf("%+v", pub)
	}
	if gets != 0 {
		t.Fatalf("legacy store.logo reads=%d, want 0", gets)
	}
}

func TestService_ApplyInvalidatesBrandCache(t *testing.T) {
	repo := &memRepo{}
	assets := memAssets{urls: map[string]string{"a1": "/media/a.png", "a2": "/media/b.png"}}
	svc := NewService(repo, memStores{id: "s1"}, assets)
	patch := Patch{}
	_ = patch.LogoMediaID.UnmarshalJSON([]byte(`"a1"`))
	if _, err := svc.Apply(context.Background(), "s1", patch); err != nil {
		t.Fatal(err)
	}
	pub, err := svc.ResolvePublic(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if pub.LogoURL != "/media/a.png" {
		t.Fatalf("%+v", pub)
	}
	patch2 := Patch{}
	_ = patch2.LogoMediaID.UnmarshalJSON([]byte(`"a2"`))
	if _, err := svc.Apply(context.Background(), "s1", patch2); err != nil {
		t.Fatal(err)
	}
	pub2, err := svc.ResolvePublic(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if pub2.LogoURL != "/media/b.png" {
		t.Fatalf("cache not invalidated: %+v", pub2)
	}
}
