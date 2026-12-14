package storeidentity_test

import (
	"context"
	"strings"
	"testing"

	storeidentity "github.com/akarso/shopanda/internal/application/storeidentity"
	"github.com/akarso/shopanda/internal/domain/store"
)

type memConfig map[string]interface{}

func (m memConfig) Get(_ context.Context, key string) (interface{}, error) {
	return m[key], nil
}

func TestEmailBrandSource_FillsGeneralAddress(t *testing.T) {
	st := testStore()
	st.Name = "DBA Shop"
	mem := newMemIdentity()
	general, _ := store.NewAddress(st.ID, store.AddressRoleGeneral, "Ul. Test 1", "", "Warszawa", "", "00-001", "PL", "")
	_ = mem.SaveAddress(context.Background(), general)

	svc := storeidentity.NewService(
		mem,
		&memStoreRepo{byID: map[string]*store.Store{st.ID: st}},
		store.DefaultTaxIdentifierTypeRegistry(),
	)
	// FindDefault for brand source
	stores := &memStoreRepoDefault{memStoreRepo: memStoreRepo{byID: map[string]*store.Store{st.ID: st}}, def: st}

	brand := storeidentity.EmailBrandSource{
		Identity: svc,
		Stores:   stores,
		Config:   memConfig{"store::" + st.ID + "::store.logo": "https://cdn.example/logo.png"},
	}
	ed := brand.BrandEmailData(context.Background(), "https://shop.example")
	if ed.StoreName != "DBA Shop" {
		t.Fatalf("StoreName=%q", ed.StoreName)
	}
	if ed.StoreURL != "https://shop.example" {
		t.Fatalf("StoreURL=%q", ed.StoreURL)
	}
	if !strings.Contains(ed.StoreAddress, "Ul. Test 1") || !strings.Contains(ed.StoreAddress, "00-001 Warszawa") {
		t.Fatalf("StoreAddress=%q", ed.StoreAddress)
	}
	if ed.LogoURL != "https://cdn.example/logo.png" {
		t.Fatalf("LogoURL=%q", ed.LogoURL)
	}
}

type stubSiteLogo struct{ url string }

func (s stubSiteLogo) LogoURL(context.Context, string) string { return s.url }

func TestEmailBrandSource_PrefersSiteLogo(t *testing.T) {
	st := testStore()
	stores := &memStoreRepoDefault{memStoreRepo: memStoreRepo{byID: map[string]*store.Store{st.ID: st}}, def: st}
	brand := storeidentity.EmailBrandSource{
		Stores: stores,
		Config: memConfig{"store.logo": "https://legacy.example/old.png"},
		Site:   stubSiteLogo{url: "https://shop.example/media/uploads/logo.png"},
	}
	ed := brand.BrandEmailData(context.Background(), "https://shop.example")
	if ed.LogoURL != "https://shop.example/media/uploads/logo.png" {
		t.Fatalf("LogoURL=%q", ed.LogoURL)
	}
}

type memStoreRepoDefault struct {
	memStoreRepo
	def *store.Store
}

func (m *memStoreRepoDefault) FindDefault(context.Context) (*store.Store, error) {
	return m.def, nil
}

// PR-2125: back-in-stock emails brand the sign-up's store; an unknown id
// (deleted store) falls back to the default store.
func TestEmailBrandSource_StoreBrand(t *testing.T) {
	def := testStore()
	def.Name = "Main Shop"
	pl := testStore()
	pl.ID, pl.Name = "store-pl", "Sklep PL"
	stores := &memStoreRepoDefault{memStoreRepo: memStoreRepo{byID: map[string]*store.Store{def.ID: def, pl.ID: pl}}, def: def}
	brand := storeidentity.EmailBrandSource{
		Stores: stores,
		Config: memConfig{"store::store-pl::store.logo": "https://cdn.example/pl.png"},
	}
	ctx := context.Background()
	if ed := brand.BrandStoreEmailData(ctx, "store-pl", "https://shop.example"); ed.StoreName != "Sklep PL" || ed.LogoURL != "https://cdn.example/pl.png" {
		t.Fatalf("pl store = %+v", ed)
	}
	for _, id := range []string{"", "gone"} {
		if ed := brand.BrandStoreEmailData(ctx, id, "https://shop.example"); ed.StoreName != "Main Shop" {
			t.Fatalf("store %q = %+v, want default", id, ed)
		}
	}
}
