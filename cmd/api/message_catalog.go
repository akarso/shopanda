package main

import (
	"fmt"

	corei18n "github.com/akarso/shopanda/i18n"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// loadMessageCatalog builds the shop wording catalog at boot (PR-2231):
// installed packs from packsDir (when set) above the core packs in the
// binary. A missing directory or an invalid pack is a startup error that
// names the file and the message.
func loadMessageCatalog(packsDir string, log logger.Logger) (*i18n.Catalog, error) {
	var layers []i18n.Layer
	langs := map[string]interface{}{}
	if packsDir != "" {
		installed, err := i18nfs.LoadDir(packsDir)
		if err != nil {
			return nil, fmt.Errorf("i18n packs_dir: %w", err)
		}
		layer := i18n.NewPackLayer(installed...)
		layers = append(layers, layer)
		langs["installed"] = layer.Languages()
	}
	core, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		return nil, fmt.Errorf("i18n core packs: %w", err)
	}
	coreLayer := i18n.NewPackLayer(core...)
	layers = append(layers, coreLayer)
	langs["core"] = coreLayer.Languages()
	if log != nil {
		log.Info("i18n.catalog.loaded", langs)
	}
	return i18n.NewCatalog(layers...), nil
}
