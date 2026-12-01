package store

import (
	"fmt"
	"time"
	"unicode/utf8"
)

// Site branding field caps (API and DB columns in PR-1222 must use these).
const (
	MaxSiteTitleLen   = 255
	MaxSiteTaglineLen = 255
	MaxMediaIDLen     = 64
)

// SiteIdentity is storefront branding for one store (WordPress Site Identity).
// Distinct from Identity (legal / contact).
//
// Logo states:
//   - LogoMediaID set → serve that asset
//   - LogoCleared → explicit Clear (no legacy store.logo)
//   - otherwise empty media id → inherit legacy store.logo
type SiteIdentity struct {
	StoreID        string    `json:"store_id"`
	Title          string    `json:"title"`
	Tagline        string    `json:"tagline"`
	LogoMediaID    string    `json:"logo_media_id"`
	FaviconMediaID string    `json:"favicon_media_id"`
	LogoCleared    bool      `json:"logo_cleared"`
	FaviconCleared bool      `json:"favicon_cleared"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// NewSiteIdentity constructs validated branding. Media ids may be empty.
func NewSiteIdentity(
	storeID, title, tagline, logoMediaID, faviconMediaID string,
	logoCleared, faviconCleared bool,
) (SiteIdentity, error) {
	sid, err := normalizeStoreID(storeID)
	if err != nil {
		return SiteIdentity{}, fmt.Errorf("site identity: %w", err)
	}
	titleNorm, err := normalizeSingleLine(title, MaxSiteTitleLen, "title")
	if err != nil {
		return SiteIdentity{}, fmt.Errorf("site identity: %w", err)
	}
	taglineNorm, err := normalizeSingleLine(tagline, MaxSiteTaglineLen, "tagline")
	if err != nil {
		return SiteIdentity{}, fmt.Errorf("site identity: %w", err)
	}
	logoID, err := normalizeOptionalMediaID(logoMediaID)
	if err != nil {
		return SiteIdentity{}, fmt.Errorf("site identity: %w", err)
	}
	faviconID, err := normalizeOptionalMediaID(faviconMediaID)
	if err != nil {
		return SiteIdentity{}, fmt.Errorf("site identity: %w", err)
	}
	if logoID != "" {
		logoCleared = false
	}
	if faviconID != "" {
		faviconCleared = false
	}
	return SiteIdentity{
		StoreID:        sid,
		Title:          titleNorm,
		Tagline:        taglineNorm,
		LogoMediaID:    logoID,
		FaviconMediaID: faviconID,
		LogoCleared:    logoCleared,
		FaviconCleared: faviconCleared,
		UpdatedAt:      time.Now().UTC(),
	}, nil
}

// NewSiteIdentityFromDB reconstructs SiteIdentity from persistence (no re-validation).
func NewSiteIdentityFromDB(
	storeID, title, tagline, logoMediaID, faviconMediaID string,
	logoCleared, faviconCleared bool,
	updatedAt time.Time,
) *SiteIdentity {
	return &SiteIdentity{
		StoreID:        storeID,
		Title:          title,
		Tagline:        tagline,
		LogoMediaID:    logoMediaID,
		FaviconMediaID: faviconMediaID,
		LogoCleared:    logoCleared,
		FaviconCleared: faviconCleared,
		UpdatedAt:      updatedAt,
	}
}

func normalizeOptionalMediaID(v string) (string, error) {
	v, err := normalizeSingleLine(v, MaxMediaIDLen, "media id")
	if err != nil {
		return "", err
	}
	if v == "" {
		return "", nil
	}
	// Reject path-like or whitespace-broken ids; assets use opaque tokens.
	for _, r := range v {
		if r == '/' || r == '\\' || r == '?' || r == '#' {
			return "", fmt.Errorf("media id contains invalid characters")
		}
		if utf8.RuneLen(r) == 1 && r < 0x20 {
			return "", fmt.Errorf("media id contains invalid characters")
		}
	}
	return v, nil
}
