package i18n_test

import (
	"testing"

	corei18n "github.com/akarso/shopanda/i18n"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
)

// Every core pack must load: a broken pack would stop every server at boot.
func TestCorePacksLoad(t *testing.T) {
	packs, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range packs {
		if p.Language == "en" {
			found = true
		}
	}
	if !found {
		t.Fatalf("core packs = %+v, want en", packs)
	}
}
