package i18n_test

import (
	"testing"

	corei18n "github.com/akarso/shopanda/i18n"
	"github.com/akarso/shopanda/internal/domain/i18n"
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

// en.yaml lists exactly the msgids the default theme and the Go code use
// (PR-2233), and every core pack passes i18n check without errors.
func TestCorePacks_SourceUpToDate(t *testing.T) {
	res, err := i18nfs.Extract(i18nfs.ExtractOptions{
		TemplateDirs: []string{"../themes/default/templates", "../templates/emails"},
		JSDirs:       []string{"../themes/default/static/js"},
		GoDirs:       []string{"../internal", "../cmd"},
	})
	if err != nil {
		t.Fatal(err)
	}
	packs, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		t.Fatal(err)
	}
	var source i18n.Pack
	for _, p := range packs {
		if p.Language == "en" {
			source = p
		}
	}
	_, changes, err := i18n.MergeSource(res.Msgids, source.Messages)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes.Added) > 0 || len(changes.Removed) > 0 {
		t.Fatalf("i18n/packs/en.yaml is out of date (added %q, removed %q): run `shopanda i18n extract` from the repository root", changes.Added, changes.Removed)
	}
	for _, p := range packs {
		if problems := i18n.Check(source, p); i18n.HasErrors(problems) {
			t.Errorf("%s: %v", p.Source, problems)
		}
	}
}
