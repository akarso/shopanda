package siteidentity

import "context"

// BrandingAdapter exposes ResolvePublic in the shape storeidentity.BrandingSource expects.
// Logo/favicon URLs are absolutized for headless / cross-origin public JSON.
type BrandingAdapter struct {
	Svc *Service
}

// ResolvePublic returns title, tagline, logo URL, and favicon URL for a store.
func (a BrandingAdapter) ResolvePublic(ctx context.Context, storeID string) (title, tagline, logoURL, faviconURL string, err error) {
	if a.Svc == nil {
		return "", "", "", "", nil
	}
	b, err := a.Svc.ResolvePublic(ctx, storeID)
	if err != nil {
		return "", "", "", "", err
	}
	return b.Title, b.Tagline, a.Svc.AbsolutizePublic(b.LogoURL), a.Svc.AbsolutizePublic(b.FaviconURL), nil
}
