package media

import (
	"context"
	"errors"
	"fmt"
	"strings"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
)

// ErrImageNotInLibrary means a URL is not the public URL of a media library
// asset in the active storage.
var ErrImageNotInLibrary = errors.New("image URL is not a public image in the media library")

// AssetPathFinder finds an asset by its storage path (postgres.AssetRepo).
type AssetPathFinder interface {
	FindByPath(ctx context.Context, path string) (*domainMedia.Asset, error)
}

// URLResolver matches public media URLs to library assets (product CSV
// import, PR-2131).
type URLResolver struct {
	storage domainMedia.Storage
	assets  AssetPathFinder
}

// NewURLResolver returns a resolver for URLs built by storage.
func NewURLResolver(storage domainMedia.Storage, assets AssetPathFinder) *URLResolver {
	if storage == nil || assets == nil {
		panic("media.NewURLResolver: nil dependency")
	}
	return &URLResolver{storage: storage, assets: assets}
}

// ResolveImageURL returns the id of the public asset whose storage URL is
// exactly rawURL (surrounding spaces ignored). Unknown, foreign or private
// URLs, and public files that are not images (a PDF, PR-1962c), return
// ErrImageNotInLibrary.
func (r *URLResolver) ResolveImageURL(ctx context.Context, rawURL string) (string, error) {
	u := strings.TrimSpace(rawURL)
	prefix := strings.TrimSuffix(r.storage.URL("x"), "x")
	if u == "" || prefix == "" || !strings.HasPrefix(u, prefix) {
		return "", ErrImageNotInLibrary
	}
	asset, err := r.assets.FindByPath(ctx, strings.TrimPrefix(u, prefix))
	if err != nil {
		return "", fmt.Errorf("media: resolve image url: %w", err)
	}
	if asset == nil || domainMedia.IsPrivatePath(asset.Path) || r.storage.URL(asset.Path) != u ||
		!strings.HasPrefix(asset.MimeType, "image/") {
		return "", ErrImageNotInLibrary
	}
	return asset.ID, nil
}
