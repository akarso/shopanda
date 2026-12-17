package main

import (
	"context"
	"database/sql"
	"testing"

	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type pathAssets map[string]*media.Asset

func (p pathAssets) FindByPath(_ context.Context, path string) (*media.Asset, error) {
	return p[path], nil
}

// PR-2131: import:products matches image URLs against the active media
// storage; without one the importer gets no resolver and logs why.
// PR-1962c3: the same resolver matches document URLs.
func TestImportMediaResolver(t *testing.T) {
	cfg := &config.Config{Media: config.MediaConfig{Storage: "local", Local: config.LocalStorageConfig{
		BasePath: t.TempDir(), BaseURL: "https://shop.example/media", SignSecret: "0123456789abcdef0123456789abcdef",
	}}}
	assets := pathAssets{"uploads/a1/mug.png": {ID: "a1", Path: "uploads/a1/mug.png", MimeType: "image/png"}}
	log := &memLogger{}
	r := importMediaResolver(&plugin.App{Config: cfg}, cfg, assets, log)
	if r == nil {
		t.Fatalf("resolver = nil, warnings %v", log.warn)
	}
	if id, err := r.ResolveImageURL(context.Background(), "https://shop.example/media/uploads/a1/mug.png"); err != nil || id != "a1" {
		t.Fatalf("ResolveImageURL = %q, %v", id, err)
	}
	if _, err := r.ResolveDocumentURL(context.Background(), "https://shop.example/media/uploads/a1/mug.png"); err == nil {
		t.Fatal("an image is not a document")
	}

	bad := &config.Config{Media: config.MediaConfig{Storage: "ftp"}}
	log = &memLogger{}
	if r := importMediaResolver(nil, bad, assets, log); r != nil {
		t.Fatal("resolver for unsupported storage, want nil")
	}
	if len(log.warn) != 1 || log.warn[0] != "import.products.media_storage_unavailable" {
		t.Fatalf("warnings = %v", log.warn)
	}
}

// PR-1962c3: export:products lists documents through the active media
// storage; without one the column stays empty and the export logs why.
func TestExportDocumentLister(t *testing.T) {
	conn, err := sql.Open("pgx", "postgres://unused@127.0.0.1:1/none") // never queried
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	products, err := postgres.NewProductRepo(conn)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Media: config.MediaConfig{Storage: "local", Local: config.LocalStorageConfig{
		BasePath: t.TempDir(), BaseURL: "https://shop.example/media", SignSecret: "0123456789abcdef0123456789abcdef",
	}}}
	log := &memLogger{}
	lister, err := exportDocumentLister(&plugin.App{Config: cfg}, cfg, conn, products, log)
	if err != nil || lister == nil || len(log.warn) != 0 {
		t.Fatalf("lister = %v, %v, warnings %v", lister, err, log.warn)
	}
	bad := &config.Config{Media: config.MediaConfig{Storage: "ftp"}}
	lister, err = exportDocumentLister(nil, bad, conn, products, log)
	if err != nil || lister != nil {
		t.Fatalf("unsupported storage: lister = %v, %v", lister, err)
	}
	if len(log.warn) != 1 || log.warn[0] != "export.products.media_storage_unavailable" {
		t.Fatalf("warnings = %v", log.warn)
	}
}
