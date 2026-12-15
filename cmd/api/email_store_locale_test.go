package main

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/store"
)

type localeStoreRepoStub struct {
	store.StoreRepository
	byID map[string]*store.Store
	def  *store.Store
}

func (r localeStoreRepoStub) FindByID(_ context.Context, id string) (*store.Store, error) {
	return r.byID[id], nil
}

func (r localeStoreRepoStub) FindDefault(context.Context) (*store.Store, error) {
	return r.def, nil
}

// PR-2125: back-in-stock emails resolve the sign-up's store; an empty or
// deleted store id resolves to the default store.
func TestStoreIDAndLocale(t *testing.T) {
	def := &store.Store{ID: "main", Language: "en-GB"}
	pl := &store.Store{ID: "store-pl", Language: "pl-PL"}
	resolve := storeIDAndLocale(localeStoreRepoStub{byID: map[string]*store.Store{"main": def, "store-pl": pl}, def: def})
	ctx := context.Background()
	for _, tc := range []struct{ in, id, locale string }{
		{"store-pl", "store-pl", "pl"},
		{"", "main", "en"},
		{"deleted", "main", "en"},
	} {
		id, locale, err := resolve(ctx, tc.in)
		if err != nil || id != tc.id || locale != tc.locale {
			t.Fatalf("%q → %q/%q (%v), want %q/%q", tc.in, id, locale, err, tc.id, tc.locale)
		}
	}
	if id, locale, err := storeIDAndLocale(nil)(ctx, "store-pl"); err != nil || id != "" || locale != "" {
		t.Fatalf("nil stores → %q/%q (%v)", id, locale, err)
	}
}

// PR-2201: the recovery email gets the default store's country for its money
// format; no repo gives an empty store.
func TestDefaultRecoveryStore(t *testing.T) {
	ctx := context.Background()
	def := &store.Store{ID: "main", Language: "pl-PL", Country: "PL"}
	got, err := defaultRecoveryStore(localeStoreRepoStub{def: def})(ctx)
	if err != nil || got.ID != "main" || got.Locale != "pl" || got.Country != "PL" {
		t.Fatalf("defaultRecoveryStore = %+v, %v", got, err)
	}
	if got, err := defaultRecoveryStore(nil)(ctx); err != nil || got.ID != "" || got.Country != "" {
		t.Fatalf("nil repo = %+v, %v", got, err)
	}
}
