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

// ErrDocumentNotInLibrary means a URL is not the public URL of a PDF in the
// media library in the active storage (PR-1962c3).
var ErrDocumentNotInLibrary = errors.New("document URL is not a public PDF in the media library")

// AssetPathFinder finds an asset by its storage path (postgres.AssetRepo).
type AssetPathFinder interface {
	FindByPath(ctx context.Context, path string) (*domainMedia.Asset, error)
}

// URLResolver matches public media URLs to library assets (product CSV
// import: images PR-2131, documents PR-1962c3).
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
	asset, err := r.publicAsset(ctx, rawURL)
	if err != nil {
		return "", fmt.Errorf("media: resolve image url: %w", err)
	}
	if asset == nil || !strings.HasPrefix(asset.MimeType, "image/") {
		return "", ErrImageNotInLibrary
	}
	return asset.ID, nil
}

// ResolveDocumentURL is ResolveImageURL for a public PDF (product CSV
// documents, PR-1962c3); anything else returns ErrDocumentNotInLibrary.
func (r *URLResolver) ResolveDocumentURL(ctx context.Context, rawURL string) (string, error) {
	asset, err := r.publicAsset(ctx, rawURL)
	if err != nil {
		return "", fmt.Errorf("media: resolve document url: %w", err)
	}
	if asset == nil || asset.MimeType != "application/pdf" {
		return "", ErrDocumentNotInLibrary
	}
	return asset.ID, nil
}

// publicAsset returns the public asset whose storage URL is exactly rawURL
// (spaces trimmed), or nil.
func (r *URLResolver) publicAsset(ctx context.Context, rawURL string) (*domainMedia.Asset, error) {
	u := strings.TrimSpace(rawURL)
	prefix := strings.TrimSuffix(r.storage.URL("x"), "x")
	if u == "" || prefix == "" || !strings.HasPrefix(u, prefix) {
		return nil, nil
	}
	asset, err := r.assets.FindByPath(ctx, strings.TrimPrefix(u, prefix))
	if err != nil {
		return nil, err
	}
	if asset == nil || domainMedia.IsPrivatePath(asset.Path) || r.storage.URL(asset.Path) != u {
		return nil, nil
	}
	return asset, nil
}
