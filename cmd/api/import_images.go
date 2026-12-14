package main

import (
	"github.com/akarso/shopanda/internal/application/importer"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

// importImageResolver matches import:products image URLs against the active
// media storage (plugin-registered when app has one). It returns nil and logs
// a warning when storage is unavailable: rows that set image_url or
// gallery_images then fail, other rows import as before.
func importImageResolver(app *plugin.App, cfg *config.Config, assets mediaApp.AssetPathFinder, log logger.Logger) importer.ImageResolver {
	if app == nil {
		app = &plugin.App{Logger: log, Config: cfg}
	}
	st, err := resolveMediaStorage(app, cfg)
	if err != nil {
		log.Warn("import.products.media_storage_unavailable", map[string]interface{}{"error": err.Error()})
		return nil
	}
	return mediaApp.NewURLResolver(st, assets)
}
