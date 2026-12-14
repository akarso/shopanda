package storeidentity

import (
	"context"
	"strings"

	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/domain/mail"
	"github.com/akarso/shopanda/internal/domain/store"
)

// LogoResolver prefers Site Identity media logo, else legacy store.logo.
type LogoResolver interface {
	LogoURL(ctx context.Context, storeID string) string
}

// EmailBrandSource fills mail.EmailData brand fields for async jobs
// (cart recovery) that are outside the notification service.
type EmailBrandSource struct {
	Identity *Service
	Stores   store.StoreRepository
	Config   legal.ConfigGetter // optional legacy store.logo when Site unset
	Site     LogoResolver       // optional Site Identity (PR-1222)
}

// BrandEmailData returns StoreName/StoreAddress/LogoURL/StoreURL for templates.
// Failures are best-effort — StoreURL is always set from the argument.
func (b EmailBrandSource) BrandEmailData(ctx context.Context, storeURL string) mail.EmailData {
	return b.BrandStoreEmailData(ctx, "", storeURL)
}

// BrandStoreEmailData is BrandEmailData for one store. An empty or unknown
// storeID uses the default store.
func (b EmailBrandSource) BrandStoreEmailData(ctx context.Context, storeID, storeURL string) mail.EmailData {
	ed := mail.EmailData{StoreURL: storeURL}
	if b.Stores == nil {
		return ed
	}
	var st *store.Store
	var err error
	if storeID != "" {
		st, err = b.Stores.FindByID(ctx, storeID)
	}
	if err == nil && st == nil {
		st, err = b.Stores.FindDefault(ctx)
	}
	if err != nil || st == nil {
		return ed
	}
	ed.StoreName = strings.TrimSpace(st.Name)
	if b.Identity != nil {
		addr, err := b.Identity.FormattedGeneralAddress(ctx, st.ID)
		if err == nil {
			ed.StoreAddress = addr
		}
	}
	if b.Site != nil {
		ed.LogoURL = b.Site.LogoURL(ctx, st.ID)
	} else {
		ed.LogoURL = logoURL(ctx, b.Config, st.ID)
	}
	return ed
}

func logoURL(ctx context.Context, cfg legal.ConfigGetter, storeID string) string {
	if cfg == nil {
		return ""
	}
	read := func(key string) string {
		v, err := cfg.Get(ctx, key)
		if err != nil || v == nil {
			return ""
		}
		t, ok := v.(string)
		if !ok {
			return ""
		}
		return strings.TrimSpace(t)
	}
	if storeID != "" {
		if u := read(legal.ScopedConfigKey(storeID, "store.logo")); u != "" {
			return u
		}
	}
	return read("store.logo")
}
