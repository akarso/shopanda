package wording_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/akarso/shopanda/internal/application/wording"
	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeRepo struct {
	mu   sync.Mutex
	rows map[[2]string]string // key, language -> value
	err  error
}

func newFakeRepo() *fakeRepo { return &fakeRepo{rows: map[[2]string]string{}} }

func (r *fakeRepo) FindByKeyAndLanguage(_ context.Context, key, lang string) (*translation.Translation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.rows[[2]string{key, lang}]
	if !ok {
		return nil, nil
	}
	return &translation.Translation{Key: key, Language: lang, Value: v}, nil
}

func (r *fakeRepo) ListByLanguage(_ context.Context, lang string) ([]translation.Translation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return nil, r.err
	}
	var out []translation.Translation
	for k, v := range r.rows {
		if k[1] == lang {
			out = append(out, translation.Translation{Key: k[0], Language: k[1], Value: v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (r *fakeRepo) Upsert(_ context.Context, t *translation.Translation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows[[2]string{t.Key, t.Language}] = t.Value
	return nil
}

func (r *fakeRepo) Delete(_ context.Context, key, lang string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := [2]string{key, lang}
	if _, ok := r.rows[k]; !ok {
		return translation.ErrNotFound
	}
	delete(r.rows, k)
	return nil
}

type fakeStores struct {
	store.StoreRepository
	stores []store.Store
}

func (f fakeStores) FindAll(context.Context) ([]store.Store, error) { return f.stores, nil }

type fixture struct {
	svc     *wording.Service
	repo    *fakeRepo
	catalog *i18n.Catalog
	purged  []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	source, err := i18n.NewPack("en.yaml", "en", map[string]i18n.Message{
		"Add to cart":   {Text: "Add to cart"},
		"Hello, {name}": {Text: "Hello, {name}"},
		"{count} item":  {Plural: map[string]string{"one": "{count} item", "other": "{count} items"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pl, err := i18n.NewPack("pl.yaml", "pl", map[string]i18n.Message{
		"Add to cart": {Text: "Dodaj do koszyka"},
	})
	if err != nil {
		t.Fatal(err)
	}
	packs := i18n.NewCatalog(i18n.NewPackLayer(pl), i18n.NewPackLayer(source))
	layer := i18n.NewOverrideLayer()
	f := &fixture{repo: newFakeRepo()}
	f.catalog = packs.WithOverrides(layer)
	stores := fakeStores{stores: []store.Store{
		{ID: "s1", Language: "en", ExtraLanguages: []string{"pl"}},
		{ID: "s2", Language: "pl-PL"},
	}}
	f.svc = wording.NewService(wording.Config{
		Repo:   f.repo,
		Stores: stores,
		Source: source,
		Packs:  packs,
		Layer:  layer,
		AfterChange: func(_ context.Context, lang string) {
			f.purged = append(f.purged, lang)
		},
	})
	return f
}

func TestService_Languages(t *testing.T) {
	f := newFixture(t)
	langs, err := f.svc.Languages(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(langs, ",") != "en,pl,pl-PL" {
		t.Fatalf("languages = %v, want en,pl,pl-PL", langs)
	}
}

func TestService_SetAppliesAtOnceAndPurges(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.svc.Set(ctx, "PL", "Add to cart", i18n.Message{Text: "  Kup teraz "}); err != nil {
		t.Fatal(err)
	}
	if got := f.catalog.Lookup("pl", "Add to cart"); got != "Kup teraz" {
		t.Errorf("after Set: %q, want Kup teraz", got)
	}
	if got := f.catalog.Lookup("pl-PL", "Add to cart"); got != "Kup teraz" {
		t.Errorf("pl-PL falls back to the pl override: got %q", got)
	}
	if strings.Join(f.purged, ",") != "pl" {
		t.Errorf("purged %v, want [pl]", f.purged)
	}

	listing, err := f.svc.List(ctx, "pl")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(listing.PluralForms, ",") != "one,few,many,other" {
		t.Errorf("plural forms = %v", listing.PluralForms)
	}
	byID := map[string]wording.Entry{}
	for _, e := range listing.Entries {
		byID[e.Msgid] = e
	}
	add := byID["Add to cart"]
	if add.Pack.Text != "Dodaj do koszyka" || !add.Translated || add.Override == nil || add.Override.Text != "Kup teraz" {
		t.Errorf("Add to cart entry = %+v", add)
	}
	hello := byID["Hello, {name}"]
	if hello.Translated || hello.Pack.Text != "Hello, {name}" || hello.Override != nil {
		t.Errorf("untranslated entry = %+v", hello)
	}
	if !byID["{count} item"].Plural {
		t.Error("{count} item must be plural")
	}
	if listing.Entries[0].Msgid != "Add to cart" || listing.Entries[2].Msgid != "{count} item" {
		t.Errorf("entries not sorted by msgid: %v", listing.Entries)
	}

	if err := f.svc.Delete(ctx, "pl", "Add to cart"); err != nil {
		t.Fatal(err)
	}
	if got := f.catalog.Lookup("pl", "Add to cart"); got != "Dodaj do koszyka" {
		t.Errorf("after Delete: %q, want the pack text", got)
	}
	if err := f.svc.Delete(ctx, "pl", "Add to cart"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Errorf("second Delete: %v, want not found", err)
	}
}

func TestService_SetPlural(t *testing.T) {
	f := newFixture(t)
	forms := map[string]string{"one": "{count} rzecz", "few": "{count} rzeczy", "many": "{count} rzeczy", "other": "{count} rzeczy"}
	if err := f.svc.Set(context.Background(), "pl", "{count} item", i18n.Message{Plural: forms}); err != nil {
		t.Fatal(err)
	}
	if got := f.catalog.Plural("pl", "{count} item", 1); got != "{count} rzecz" {
		t.Errorf("plural one: %q", got)
	}
	if v := f.repo.rows[[2]string{"{count} item", "pl"}]; !strings.HasPrefix(v, "{") {
		t.Errorf("stored plural value %q, want a JSON object", v)
	}
}

func TestService_SetRejects(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name, lang, msgid string
		m                 i18n.Message
		code              apperror.Code
		want              string
	}{
		{"language not used by a store", "de", "Add to cart", i18n.Message{Text: "x"}, apperror.CodeNotFound, "language"},
		{"unknown msgid", "pl", "Buy", i18n.Message{Text: "x"}, apperror.CodeValidation, "unknown"},
		{"placeholder", "pl", "Hello, {name}", i18n.Message{Text: "Cześć"}, apperror.CodeValidation, "{name}"},
		{"plural forms", "pl", "{count} item", i18n.Message{Plural: map[string]string{"one": "a", "other": "{count}"}}, apperror.CodeValidation, "few, many"},
		{"empty", "pl", "Add to cart", i18n.Message{Text: " "}, apperror.CodeValidation, "empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := f.svc.Set(ctx, tc.lang, tc.msgid, tc.m)
			if !apperror.Is(err, tc.code) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %s containing %q", err, tc.code, tc.want)
			}
		})
	}
	if len(f.repo.rows) != 0 || len(f.purged) != 0 {
		t.Errorf("rejected sets wrote %v, purged %v", f.repo.rows, f.purged)
	}
}

// Another process saved: Reload picks it up; rows that no longer fit the
// source are skipped, and a failed read keeps what is loaded.
func TestService_Reload(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.repo.rows[[2]string{"Add to cart", "pl"}] = "Kup"
	f.repo.rows[[2]string{"Gone msgid", "pl"}] = "x"
	f.repo.rows[[2]string{"Hello, {name}", "pl"}] = "Cześć" // placeholder lost
	f.repo.rows[[2]string{"Add to cart", "de"}] = "Kaufen"  // no store sells in de
	if err := f.svc.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.catalog.Lookup("pl", "Add to cart"); got != "Kup" {
		t.Errorf("reloaded: %q, want Kup", got)
	}
	if got := f.catalog.Lookup("pl", "Hello, {name}"); got != "Hello, {name}" {
		t.Errorf("invalid row applied: %q", got)
	}
	if got := f.catalog.Lookup("de", "Add to cart"); got != "Add to cart" {
		t.Errorf("de row applied: %q", got)
	}

	f.repo.err = errors.New("db down")
	if err := f.svc.Reload(ctx); err == nil {
		t.Fatal("want the read error")
	}
	if got := f.catalog.Lookup("pl", "Add to cart"); got != "Kup" {
		t.Errorf("after a failed reload: %q, want Kup kept", got)
	}
}
