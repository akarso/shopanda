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

// coreLanguages are the packs built into the binary (Q5, PR-2238): English,
// the source, and Polish. Other languages are installed packs.
var coreLanguages = []string{"en", "pl"}

// PR-2238: every core pack is complete: i18n check -strict passes (no
// missing or unused messages, the plural forms the language needs).
func TestCorePacks_Complete(t *testing.T) {
	packs, err := i18nfs.LoadFS(corei18n.Packs, corei18n.PacksDir)
	if err != nil {
		t.Fatal(err)
	}
	byLang := map[string]i18n.Pack{}
	for _, p := range packs {
		byLang[p.Language] = p
	}
	if len(byLang) != len(coreLanguages) {
		t.Errorf("core packs %v, want exactly %v", keys(byLang), coreLanguages)
	}
	source := byLang["en"]
	for _, lang := range coreLanguages {
		p, ok := byLang[lang]
		if !ok {
			t.Errorf("core pack %s.yaml is missing", lang)
			continue
		}
		for _, problem := range i18n.Check(source, p) {
			t.Errorf("%s: %v", p.Source, problem)
		}
	}
}

func keys(m map[string]i18n.Pack) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
