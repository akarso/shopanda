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
	storeidentity "github.com/akarso/shopanda/internal/application/storeidentity"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type footerMenuRepo struct {
	data *cms.MenuWithItems
	err  error
}

func (m footerMenuRepo) List(context.Context) ([]*cms.Menu, error) { return nil, nil }
func (m footerMenuRepo) FindByID(context.Context, string) (*cms.MenuWithItems, error) {
	return nil, nil
}
func (m footerMenuRepo) FindByCode(_ context.Context, code string) (*cms.MenuWithItems, error) {
	if m.err != nil {
		return nil, m.err
	}
	if code != "footer" {
		return nil, nil
	}
	return m.data, nil
}
func (m footerMenuRepo) Save(context.Context, *cms.MenuWithItems) error { return nil }

type footerIdentityRepo struct {
	err error
	id  *store.Identity
}

func (m footerIdentityRepo) GetIdentity(context.Context, string) (*store.Identity, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.id, nil
}
func (footerIdentityRepo) SaveIdentity(context.Context, store.Identity) error { return nil }
func (footerIdentityRepo) MutateIdentity(context.Context, string, func(*store.Identity) (store.Identity, error)) (store.Identity, error) {
	return store.Identity{}, nil
}
func (footerIdentityRepo) GetAddress(context.Context, string, store.AddressRole) (*store.Address, error) {
	return nil, nil
}
func (footerIdentityRepo) ListAddresses(context.Context, string) ([]store.Address, error) {
	return nil, nil
}
func (footerIdentityRepo) SaveAddress(context.Context, store.Address) error { return nil }
func (footerIdentityRepo) MutateAddress(context.Context, string, store.AddressRole, func(*store.Address) (store.Address, error)) (store.Address, error) {
	return store.Address{}, nil
}
func (footerIdentityRepo) ListTaxIdentifiers(context.Context, string) ([]store.TaxIdentifier, error) {
	return nil, nil
}
func (footerIdentityRepo) UpsertTaxIdentifier(context.Context, store.TaxIdentifier) error {
	return nil
}
func (footerIdentityRepo) DeleteTaxIdentifier(context.Context, string, string) error {
	return apperror.NotFound("missing")
}

func TestBuildLayoutData_FooterAndIdentityTags(t *testing.T) {
	st, err := store.NewStore("store-1", "pl", "DBA Name", "PLN", "PL", "pl", "pl.example.com")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	menu := cms.NewMenuFromDB("menu-footer", "footer", "Footer", true, now, now)
	item, err := cms.NewMenuItem("item-1", menu.ID(), "", "About", cms.LinkTypeURL, "/pages/about", 0)
	if err != nil {
		t.Fatal(err)
	}
	idty, err := store.NewIdentity(st.ID, "Legal Co", "+48", "", "a@b.test", "", "")
	if err != nil {
		t.Fatal(err)
	}
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	identity := storeidentity.NewService(&footerIdentityRepo{id: &idty}, fpcStores{id: st.ID}, store.DefaultTaxIdentifierTypeRegistry())
	h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithStoreIdentity(identity).
		WithMenus(footerMenuRepo{data: &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{item}}}, cmsApp.NewMenuResolver(nil, nil))

	ctx := cacheapp.ContextWithPageTagBag(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(ctx, &st))
	layout := h.buildLayoutData(req, nil, true)
	if layout.LegalName != "Legal Co" || len(layout.Footer) != 1 || layout.Footer[0].URL != "/pages/about" {
		t.Fatalf("layout=%+v", layout)
	}
	tags := map[string]bool{}
	for _, tag := range cacheapp.PageTags(req.Context()) {
		tags[tag] = true
	}
	if !tags[cacheapp.IdentityTag(st.ID)] || !tags[cacheapp.FooterMenuTag()] {
		t.Fatalf("tags=%v", tags)
	}
	if cacheapp.StoreSkipped(req.Context()) {
		t.Fatal("success must not SkipStore")
	}

	log := &fpcWarnLog{}
	broken := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
		WithLog(log).
		WithStoreIdentity(storeidentity.NewService(&footerIdentityRepo{err: errors.New("db down")}, fpcStores{id: st.ID}, store.DefaultTaxIdentifierTypeRegistry())).
		WithMenus(footerMenuRepo{err: errors.New("menu down")}, cmsApp.NewMenuResolver(nil, nil))
	ctx = cacheapp.ContextWithPageTagBag(context.Background())
	req = httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(ctx, &st))
	layout = broken.buildLayoutData(req, nil, true)
	if layout.LegalName != "" || layout.Footer != nil {
		t.Fatalf("failure layout=%+v", layout)
	}
	if !cacheapp.StoreSkipped(req.Context()) {
		t.Fatal("load failure must SkipStore")
	}
	for _, tag := range cacheapp.PageTags(req.Context()) {
		if tag == cacheapp.IdentityTag(st.ID) || tag == cacheapp.FooterMenuTag() {
			t.Fatalf("failure recorded %q", tag)
		}
	}

	t.Run("identity failure still renders footer and skips cache", func(t *testing.T) {
		h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
			WithStoreIdentity(storeidentity.NewService(&footerIdentityRepo{err: errors.New("db down")}, fpcStores{id: st.ID}, store.DefaultTaxIdentifierTypeRegistry())).
			WithMenus(footerMenuRepo{data: &cms.MenuWithItems{Menu: menu, Items: []*cms.MenuItem{item}}}, cmsApp.NewMenuResolver(nil, nil))
		ctx := cacheapp.ContextWithPageTagBag(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(ctx, &st))
		layout := h.buildLayoutData(req, nil, true)
		if layout.LegalName != "" || len(layout.Footer) != 1 {
			t.Fatalf("layout=%+v", layout)
		}
		if !cacheapp.StoreSkipped(req.Context()) {
			t.Fatal("identity failure must SkipStore")
		}
		sawFooter, sawIdentity := false, false
		for _, tag := range cacheapp.PageTags(req.Context()) {
			if tag == cacheapp.FooterMenuTag() {
				sawFooter = true
			}
			if tag == cacheapp.IdentityTag(st.ID) {
				sawIdentity = true
			}
		}
		if !sawFooter || sawIdentity {
			t.Fatalf("footer tag %v identity tag %v", sawFooter, sawIdentity)
		}
	})

	t.Run("footer failure still renders imprint and skips cache", func(t *testing.T) {
		h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).
			WithStoreIdentity(identity).
			WithMenus(footerMenuRepo{err: errors.New("menu down")}, cmsApp.NewMenuResolver(nil, nil))
		ctx := cacheapp.ContextWithPageTagBag(context.Background())
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(ctx, &st))
		layout := h.buildLayoutData(req, nil, true)
		if layout.LegalName != "Legal Co" || layout.Footer != nil {
			t.Fatalf("layout=%+v", layout)
		}
		if !cacheapp.StoreSkipped(req.Context()) {
			t.Fatal("footer failure must SkipStore")
		}
		sawFooter, sawIdentity := false, false
		for _, tag := range cacheapp.PageTags(req.Context()) {
			if tag == cacheapp.FooterMenuTag() {
				sawFooter = true
			}
			if tag == cacheapp.IdentityTag(st.ID) {
				sawIdentity = true
			}
		}
		if sawFooter || !sawIdentity {
			t.Fatalf("footer tag %v identity tag %v", sawFooter, sawIdentity)
		}
	})
}

func TestBuildLayoutData_RereadAfterOtherProcessWrite(t *testing.T) {
	st, err := store.NewStore("store-1", "pl", "DBA Name", "PLN", "PL", "pl", "pl.example.com")
	if err != nil {
		t.Fatal(err)
	}
	repo := &footerIdentityRepo{}
	idty, err := store.NewIdentity(st.ID, "Old Legal", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	repo.id = &idty
	pdp := composition.NewPipeline[composition.ProductContext]()
	plp := composition.NewPipeline[composition.ListingContext]()
	identity := storeidentity.NewService(repo, fpcStores{id: st.ID}, store.DefaultTaxIdentifierTypeRegistry())
	h := NewStorefrontHandler(nil, nil, nil, pdp, plp, nil).WithStoreIdentity(identity)
	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(context.Background(), &st))
	if got := h.buildLayoutData(req, nil, true).LegalName; got != "Old Legal" {
		t.Fatalf("first render %q", got)
	}
	next, err := store.NewIdentity(st.ID, "New Legal", "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	repo.id = &next
	req = httptest.NewRequest(http.MethodGet, "/", nil).WithContext(store.WithStore(context.Background(), &st))
	if got := h.buildLayoutData(req, nil, true).LegalName; got != "New Legal" {
		t.Fatalf("later render stored %q", got)
	}
}
