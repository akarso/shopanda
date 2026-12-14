package main

import (
	"context"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
)

// defaultStoreIDAndLocale returns store id and primary-language locale from one
// FindDefault call so claim / recovery / notification wiring cannot diverge.
func defaultStoreIDAndLocale(stores store.StoreRepository) func(context.Context) (storeID, locale string, err error) {
	return func(ctx context.Context) (string, string, error) {
		if stores == nil {
			return "", "", nil
		}
		st, err := stores.FindDefault(ctx)
		if err != nil {
			return "", "", err
		}
		if st == nil {
			return "", "", nil
		}
		return st.ID, translation.PrimaryLanguage(st.Language), nil
	}
}

// storeIDAndLocale is defaultStoreIDAndLocale for a given store: an empty id,
// or one that no longer exists, resolves to the default store (PR-2125).
func storeIDAndLocale(stores store.StoreRepository) func(context.Context, string) (resolvedID, locale string, err error) {
	byDefault := defaultStoreIDAndLocale(stores)
	return func(ctx context.Context, storeID string) (string, string, error) {
		if stores == nil || storeID == "" {
			return byDefault(ctx)
		}
		st, err := stores.FindByID(ctx, storeID)
		if err != nil {
			return "", "", err
		}
		if st == nil {
			return byDefault(ctx)
		}
		return st.ID, translation.PrimaryLanguage(st.Language), nil
	}
}
