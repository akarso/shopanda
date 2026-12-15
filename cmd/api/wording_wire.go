package main

import (
	"context"
	"database/sql"
	"fmt"

	corei18n "github.com/akarso/shopanda/i18n"
	"github.com/akarso/shopanda/internal/application/wording"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// newWording wires merchant wording overrides (PR-2239) over packs, the
// catalog from loadMessageCatalog. It returns the service and the catalog
// to serve from: packs with the override layer on top. The overrides are
// read once here; callers run svc.RunReload so changes from other
// processes apply.
func newWording(ctx context.Context, packs *i18n.Catalog, repo translation.TranslationRepository, stores store.StoreRepository, afterChange func(context.Context, string), log logger.Logger) (*wording.Service, *i18n.Catalog, error) {
	source, err := coreSourcePack()
	if err != nil {
		return nil, nil, err
	}
	layer := i18n.NewOverrideLayer()
	svc := wording.NewService(wording.Config{
		Repo:        repo,
		Stores:      stores,
		Source:      source,
		Packs:       packs,
		Layer:       layer,
		AfterChange: afterChange,
		Log:         log,
	})
	if err := svc.Reload(ctx); err != nil {
		return nil, nil, fmt.Errorf("wording overrides: %w", err)
	}
	return svc, packs.WithOverrides(layer), nil
}

// coreSourcePack is the core en.yaml, the pack of every msgid.
func coreSourcePack() (i18n.Pack, error) {
	packs, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		return i18n.Pack{}, fmt.Errorf("i18n core packs: %w", err)
	}
	for _, p := range packs {
		if p.Language == "en" {
			return p, nil
		}
	}
	return i18n.Pack{}, fmt.Errorf("i18n core packs: en.yaml is missing")
}

// newWorkerWording is newWording for the worker: no page cache to purge,
// since saves happen in serve.
func newWorkerWording(conn *sql.DB, cfg *config.Config, log logger.Logger) (*wording.Service, *i18n.Catalog, error) {
	packs, err := loadMessageCatalog(cfg.I18n.PacksDir, log)
	if err != nil {
		return nil, nil, err
	}
	translations, err := postgres.NewTranslationRepo(conn)
	if err != nil {
		return nil, nil, err
	}
	stores, err := postgres.NewStoreRepo(conn)
	if err != nil {
		return nil, nil, err
	}
	return newWording(context.Background(), packs, translations, stores, nil, log)
}
