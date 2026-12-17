package main

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type pathAssets map[string]*media.Asset

func (p pathAssets) FindByPath(_ context.Context, path string) (*media.Asset, error) {
	return p[path], nil
}

// PR-2131: import:products matches image URLs against the active media
// storage; without one the importer gets no resolver and logs why.
func TestImportImageResolver(t *testing.T) {
	cfg := &config.Config{Media: config.MediaConfig{Storage: "local", Local: config.LocalStorageConfig{
		BasePath: t.TempDir(), BaseURL: "https://shop.example/media", SignSecret: "0123456789abcdef0123456789abcdef",
	}}}
	assets := pathAssets{"uploads/a1/mug.png": {ID: "a1", Path: "uploads/a1/mug.png", MimeType: "image/png"}}
	log := &memLogger{}
	r := importImageResolver(&plugin.App{Config: cfg}, cfg, assets, log)
	if r == nil {
		t.Fatalf("resolver = nil, warnings %v", log.warn)
	}
	if id, err := r.ResolveImageURL(context.Background(), "https://shop.example/media/uploads/a1/mug.png"); err != nil || id != "a1" {
		t.Fatalf("ResolveImageURL = %q, %v", id, err)
	}

	bad := &config.Config{Media: config.MediaConfig{Storage: "ftp"}}
	log = &memLogger{}
	if r := importImageResolver(nil, bad, assets, log); r != nil {
		t.Fatal("resolver for unsupported storage, want nil")
	}
	if len(log.warn) != 1 || log.warn[0] != "import.products.media_storage_unavailable" {
		t.Fatalf("warnings = %v", log.warn)
	}
}
