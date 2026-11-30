package store

import "context"

// SiteIdentityRepository persists store branding (title, tagline, media ids).
type SiteIdentityRepository interface {
	// Get returns the branding row, or (nil, nil) when missing.
	Get(ctx context.Context, storeID string) (*SiteIdentity, error)
	// Save upserts the branding row.
	Save(ctx context.Context, id SiteIdentity) error
	// Mutate locks the row (FOR UPDATE), applies fn to the current value
	// (nil when missing), and saves the result in one transaction.
	Mutate(ctx context.Context, storeID string, fn func(current *SiteIdentity) (SiteIdentity, error)) (SiteIdentity, error)
}
