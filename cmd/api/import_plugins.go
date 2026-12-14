package main

import (
	importctxApp "github.com/akarso/shopanda/internal/application/importctx"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

// bootstrapImportRegistry loads plugins and returns the shared import row hook registry.
// bootstrapImportRegistry initialises plugins for an import CLI and returns
// their row-hook registry and the app (media storage for import:products).
func bootstrapImportRegistry(cfg *config.Config, log logger.Logger) (*importctxApp.Registry, *plugin.App, error) {
	importRegistry := importctxApp.NewRegistry(log)
	pluginRegistry := plugin.NewRegistry(log)
	registerPlugins(pluginRegistry, cfg)
	app := &plugin.App{
		Logger: log,
		Config: cfg,
	}
	app.SetImportRegistry(importRegistry)
	preparePermissionRegistry(app)
	summary := pluginRegistry.InitAll(app)
	freezePermissionRegistry(app) // import CLI: freeze only (no BindRuntime)
	if err := plugin.InitSummaryError(summary); err != nil {
		return nil, nil, err
	}
	if summary.Failed > 0 {
		log.Warn("import.plugins.init", map[string]interface{}{
			"registered":  summary.Registered,
			"initialized": summary.Initialized,
			"failed":      summary.Failed,
		})
	}
	return importRegistry, app, nil
}
