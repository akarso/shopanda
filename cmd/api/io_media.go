package main

import (
	"database/sql"

	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	"github.com/akarso/shopanda/internal/application/exporter"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

// ioMediaStorage is the active media storage of an import or export
// (plugin-registered when app has one). It returns nil and logs warnEvent
// when storage is unavailable.
func ioMediaStorage(app *plugin.App, cfg *config.Config, log logger.Logger, warnEvent string) media.Storage {
	if app == nil {
		app = &plugin.App{Logger: log, Config: cfg}
	}
	st, err := resolveMediaStorage(app, cfg)
	if err != nil {
		log.Warn(warnEvent, map[string]interface{}{"error": err.Error()})
		return nil
	}
	return st
}

// importMediaResolver matches import:products image and document URLs
// against the active media storage. Nil (with a warning) when storage is
// unavailable: rows that set image_url, gallery_images or documents then
// fail, other rows import as before.
func importMediaResolver(app *plugin.App, cfg *config.Config, assets mediaApp.AssetPathFinder, log logger.Logger) *mediaApp.URLResolver {
	st := ioMediaStorage(app, cfg, log, "import.products.media_storage_unavailable")
	if st == nil {
		return nil
	}
	return mediaApp.NewURLResolver(st, assets)
}

// exportDocumentLister reads product documents with their public URLs for
// export:products (PR-1962c3). Nil (with a warning) when media storage is
// unavailable: the documents column stays empty.
func exportDocumentLister(app *plugin.App, cfg *config.Config, conn *sql.DB, products catalogApp.RelatedProductLister, log logger.Logger) (exporter.DocumentLister, error) {
	st := ioMediaStorage(app, cfg, log, "export.products.media_storage_unavailable")
	if st == nil {
		return nil, nil
	}
	assets, err := postgres.NewAssetRepo(conn)
	if err != nil {
		return nil, err
	}
	docs, err := postgres.NewProductDocumentRepo(conn)
	if err != nil {
		return nil, err
	}
	files := mediaApp.NewService(st, assets, event.NewBus(log), log)
	return catalogApp.NewProductDocuments(docs, products, files), nil
}
