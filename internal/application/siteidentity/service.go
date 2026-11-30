package siteidentity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// PublicAssetURL resolves a media asset id to a permanent public URL.
type PublicAssetURL interface {
	PublicURL(ctx context.Context, assetID string) (string, error)
}

// Service orchestrates store branding (title, tagline, logo/favicon media).
type Service struct {
	repo          store.SiteIdentityRepository
	stores        store.StoreRepository
	assets        PublicAssetURL
	config        legal.ConfigGetter // optional store.logo backfill
	publicBaseURL string             // optional; absolutizes root-relative media URLs
}

// NewService constructs a site-identity application service.
func NewService(
	repo store.SiteIdentityRepository,
	stores store.StoreRepository,
	assets PublicAssetURL,
) *Service {
	if repo == nil {
		panic("siteidentity.NewService: nil repository")
	}
	if stores == nil {
		panic("siteidentity.NewService: nil store repository")
	}
	if assets == nil {
		panic("siteidentity.NewService: nil asset URL resolver")
	}
	return &Service{repo: repo, stores: stores, assets: assets}
}

// WithConfig enables legacy store.logo URL backfill until a media id is set
// or the merchant explicitly clears.
func (s *Service) WithConfig(cfg legal.ConfigGetter) *Service {
	if s != nil {
		s.config = cfg
	}
	return s
}

// WithPublicBaseURL absolutizes root-relative media URLs (mail + public JSON).
func (s *Service) WithPublicBaseURL(base string) *Service {
	if s != nil {
		s.publicBaseURL = strings.TrimSpace(base)
	}
	return s
}

// View is the admin site-identity payload (ids + resolved URLs).
type View struct {
	StoreID        string     `json:"store_id"`
	Title          string     `json:"title"`
	Tagline        string     `json:"tagline"`
	LogoMediaID    string     `json:"logo_media_id"`
	FaviconMediaID string     `json:"favicon_media_id"`
	LogoCleared    bool       `json:"logo_cleared"`
	FaviconCleared bool       `json:"favicon_cleared"`
	LogoURL        string     `json:"logo_url"`
	FaviconURL     string     `json:"favicon_url"`
	LogoLegacyURL  string     `json:"logo_legacy_url,omitempty"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
	Persisted      bool       `json:"persisted"`
}

// PublicBranding is the storefront-facing branding slice.
type PublicBranding struct {
	Title      string `json:"title"`
	Tagline    string `json:"tagline"`
	LogoURL    string `json:"logo_url"`
	FaviconURL string `json:"favicon_url"`
}

// Get returns branding for the store (draft when missing).
func (s *Service) Get(ctx context.Context, storeID string) (View, error) {
	storeID, err := s.requireStore(ctx, storeID)
	if err != nil {
		return View{}, err
	}
	row, err := s.repo.Get(ctx, storeID)
	if err != nil {
		return View{}, err
	}
	return s.toView(ctx, storeID, row), nil
}

// Patch is a partial branding update.
// Omitted logo_media_id / favicon_media_id leave the prior media state alone
// (including legacy inherit). Set to a media id picks; set to "" clears.
type Patch struct {
	Title          OptionalString `json:"title"`
	Tagline        OptionalString `json:"tagline"`
	LogoMediaID    OptionalString `json:"logo_media_id"`
	FaviconMediaID OptionalString `json:"favicon_media_id"`
}

// OptionalString distinguishes omitted, null, and set JSON string fields.
type OptionalString struct {
	Set   bool
	Value string
}

// UnmarshalJSON marks the field present; null becomes "".
func (o *OptionalString) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = ""
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

// HasChanges reports whether any field is present.
func (p Patch) HasChanges() bool {
	return p.Title.Set || p.Tagline.Set || p.LogoMediaID.Set || p.FaviconMediaID.Set
}

// ChangedFields returns JSON field names present in the patch (for audit).
func (p Patch) ChangedFields() []string {
	out := make([]string, 0, 4)
	if p.Title.Set {
		out = append(out, "title")
	}
	if p.Tagline.Set {
		out = append(out, "tagline")
	}
	if p.LogoMediaID.Set {
		out = append(out, "logo_media_id")
	}
	if p.FaviconMediaID.Set {
		out = append(out, "favicon_media_id")
	}
	return out
}

// Apply patches branding for the store.
func (s *Service) Apply(ctx context.Context, storeID string, patch Patch) (View, error) {
	storeID, err := s.requireStore(ctx, storeID)
	if err != nil {
		return View{}, err
	}
	if !patch.HasChanges() {
		return View{}, apperror.Validation("no fields to update")
	}
	if patch.LogoMediaID.Set && patch.LogoMediaID.Value != "" {
		if err := s.requirePublicAsset(ctx, patch.LogoMediaID.Value); err != nil {
			return View{}, err
		}
	}
	if patch.FaviconMediaID.Set && patch.FaviconMediaID.Value != "" {
		if err := s.requirePublicAsset(ctx, patch.FaviconMediaID.Value); err != nil {
			return View{}, err
		}
	}

	saved, err := s.repo.Mutate(ctx, storeID, func(current *store.SiteIdentity) (store.SiteIdentity, error) {
		title, tagline, logoID, faviconID := "", "", "", ""
		logoCleared, faviconCleared := false, false
		if current != nil {
			title = current.Title
			tagline = current.Tagline
			logoID = current.LogoMediaID
			faviconID = current.FaviconMediaID
			logoCleared = current.LogoCleared
			faviconCleared = current.FaviconCleared
		}
		if patch.Title.Set {
			title = patch.Title.Value
		}
		if patch.Tagline.Set {
			tagline = patch.Tagline.Value
		}
		if patch.LogoMediaID.Set {
			logoID = patch.LogoMediaID.Value
			logoCleared = logoID == ""
		}
		if patch.FaviconMediaID.Set {
			faviconID = patch.FaviconMediaID.Value
			faviconCleared = faviconID == ""
		}
		return store.NewSiteIdentity(storeID, title, tagline, logoID, faviconID, logoCleared, faviconCleared)
	})
	if err != nil {
		return View{}, err
	}
	return s.toView(ctx, storeID, &saved), nil
}

// ResolvePublic returns branding URLs for storefront / email consumers.
// URLs are absolutized when publicBaseURL is configured. Asset lookup failures
// leave logo/favicon empty but still return title and tagline.
func (s *Service) ResolvePublic(ctx context.Context, storeID string) (PublicBranding, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return PublicBranding{}, apperror.Validation("store id must not be empty")
	}
	row, err := s.repo.Get(ctx, storeID)
	if err != nil {
		return PublicBranding{}, err
	}
	view := s.toView(ctx, storeID, row)
	return PublicBranding{
		Title:      view.Title,
		Tagline:    view.Tagline,
		LogoURL:    Absolutize(s.publicBaseURL, view.LogoURL),
		FaviconURL: Absolutize(s.publicBaseURL, view.FaviconURL),
	}, nil
}

// LogoURL prefers media logo (absolutized), else safe legacy store.logo.
// Explicit clear returns "". Asset infra failures return "" (not legacy).
// Repo failures return "" (do not invent a logo for a failed read).
func (s *Service) LogoURL(ctx context.Context, storeID string) string {
	b, err := s.ResolvePublic(ctx, storeID)
	if err != nil {
		return ""
	}
	return b.LogoURL
}

func (s *Service) toView(ctx context.Context, storeID string, row *store.SiteIdentity) View {
	out := View{StoreID: storeID, Persisted: false}
	if row != nil {
		updated := row.UpdatedAt
		out.Title = row.Title
		out.Tagline = row.Tagline
		out.LogoMediaID = row.LogoMediaID
		out.FaviconMediaID = row.FaviconMediaID
		out.LogoCleared = row.LogoCleared
		out.FaviconCleared = row.FaviconCleared
		out.UpdatedAt = &updated
		out.Persisted = true
	}

	legacy := legacyLogoURL(ctx, s.config, storeID)
	out.LogoLegacyURL = legacy

	out.LogoURL = s.resolveLogoURL(ctx, out.LogoMediaID, out.LogoCleared, legacy)
	out.FaviconURL = s.resolveFaviconURL(ctx, out.FaviconMediaID, out.FaviconCleared)
	return out
}

func (s *Service) resolveLogoURL(ctx context.Context, mediaID string, cleared bool, legacy string) string {
	if mediaID != "" {
		u, err := s.assets.PublicURL(ctx, mediaID)
		if err != nil {
			if isMissingAsset(err) && !cleared {
				// Deleted asset, never cleared: fall back to legacy.
				return legacy
			}
			// Private asset or infra error: empty (do not publish legacy).
			return ""
		}
		return u
	}
	if cleared {
		return ""
	}
	return legacy
}

func (s *Service) resolveFaviconURL(ctx context.Context, mediaID string, cleared bool) string {
	if mediaID == "" || cleared {
		return ""
	}
	u, err := s.assets.PublicURL(ctx, mediaID)
	if err != nil {
		return ""
	}
	return u
}

func isMissingAsset(err error) bool {
	var ae *apperror.Error
	if !errors.As(err, &ae) {
		return false
	}
	if ae.Code != apperror.CodeValidation && ae.Code != apperror.CodeNotFound {
		return false
	}
	msg := strings.ToLower(ae.Message)
	// Private / not publicly addressable is not "missing" — do not fall back to legacy.
	if strings.Contains(msg, "not publicly") {
		return false
	}
	return strings.Contains(msg, "not found") || strings.Contains(msg, "must not be empty")
}

func (s *Service) requirePublicAsset(ctx context.Context, assetID string) error {
	_, err := s.assets.PublicURL(ctx, assetID)
	return err
}

func (s *Service) requireStore(ctx context.Context, storeID string) (string, error) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return "", apperror.Validation("store id must not be empty")
	}
	st, err := s.stores.FindByID(ctx, storeID)
	if err != nil {
		return "", err
	}
	if st == nil {
		return "", apperror.NotFound("store not found")
	}
	return st.ID, nil
}

func legacyLogoURL(ctx context.Context, cfg legal.ConfigGetter, storeID string) string {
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
	var raw string
	if storeID != "" {
		raw = read(legal.ScopedConfigKey(storeID, "store.logo"))
	}
	if raw == "" {
		raw = read("store.logo")
	}
	if !isSafePublicURL(raw) {
		return ""
	}
	return raw
}
