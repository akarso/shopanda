// Package wording is the merchant's own storefront wording (PR-2239):
// overrides of language pack texts per language, stored in the
// translations table and served from the catalog's top layer.
package wording

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/akarso/shopanda/internal/domain/i18n"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ReloadInterval is how often RunReload re-reads the overrides, so a change
// saved by another process (a serve replica, or serve for the worker's
// emails) applies here within this time.
const ReloadInterval = 60 * time.Second

// Config wires a Service.
type Config struct {
	Repo   translation.TranslationRepository
	Stores store.StoreRepository
	// Source is the pack of every msgid (en.yaml); only its msgids can be
	// overridden, and it says which are plural.
	Source i18n.Pack
	// Packs is the shop catalog without overrides, for the pack text shown
	// next to each override.
	Packs *i18n.Catalog
	// Layer is the override layer the serving catalogs read.
	Layer *i18n.OverrideLayer
	// AfterChange runs after a save or delete in lang, once the layer has
	// the change (serve: purge cached pages in that language).
	AfterChange func(ctx context.Context, lang string)
	Log         logger.Logger
}

// Service lists, saves and reloads overrides.
type Service struct {
	cfg Config
	// reloadMu serializes read+apply, so a slow reload cannot put back
	// rows older than a save's own reload.
	reloadMu sync.Mutex
}

// NewService builds a Service. Repo, Stores and Layer are required.
func NewService(cfg Config) *Service {
	if cfg.Repo == nil || cfg.Stores == nil || cfg.Layer == nil {
		panic("wording.NewService: Repo, Stores and Layer are required")
	}
	return &Service{cfg: cfg}
}

// Entry is one msgid in a language.
type Entry struct {
	Msgid  string
	Plural bool
	// Pack is the text without the override: a theme-independent pack's,
	// else the English source.
	Pack i18n.Message
	// Translated is whether a pack has the msgid in this language.
	Translated bool
	// Override is the merchant's text, nil when there is none.
	Override *i18n.Message
}

// Listing is every msgid of the source in one language.
type Listing struct {
	Language    string
	PluralForms []string
	Entries     []Entry
}

// Has reports whether msgid has an override in lang's chain, as now loaded.
func (s *Service) Has(lang, msgid string) bool {
	return s.cfg.Layer.Has(lang, msgid)
}

// Languages are the languages the stores offer (primary and extra), each
// once, sorted.
func (s *Service) Languages(ctx context.Context) ([]string, error) {
	return StoreLanguages{Stores: s.cfg.Stores}.Languages(ctx)
}

// StoreLanguages lists the languages the stores offer without a whole
// Service: the attribute CSV import checks option labels with it (PR-1948c).
type StoreLanguages struct {
	Stores store.StoreRepository
}

// Languages are the stores' languages (primary and extra), each once,
// sorted, in the BCP 47 spelling translations use.
func (l StoreLanguages) Languages(ctx context.Context) ([]string, error) {
	stores, err := l.Stores.FindAll(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for i := range stores {
		for _, lang := range stores[i].Languages() {
			canon, ok := canonical(lang)
			if !ok || seen[strings.ToLower(canon)] {
				continue
			}
			seen[strings.ToLower(canon)] = true
			out = append(out, canon)
		}
	}
	sort.Strings(out)
	return out, nil
}

// List is every source msgid in lang with its pack text and override.
func (s *Service) List(ctx context.Context, lang string) (Listing, error) {
	lang, err := s.storeLanguage(ctx, lang)
	if err != nil {
		return Listing{}, err
	}
	stored, err := s.load(ctx, lang)
	if err != nil {
		return Listing{}, err
	}
	ids := make([]string, 0, len(s.cfg.Source.Messages))
	for id := range s.cfg.Source.Messages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := Listing{Language: lang, PluralForms: i18n.PluralForms(lang), Entries: make([]Entry, 0, len(ids))}
	for _, id := range ids {
		src := s.cfg.Source.Messages[id]
		e := Entry{Msgid: id, Plural: len(src.Plural) > 0, Pack: src}
		if m, ok := s.packMessage(lang, id); ok {
			e.Pack, e.Translated = m, true
		}
		if m, ok := stored[id]; ok {
			m := m
			e.Override = &m
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

// packMessage is the msgid in lang's own chain (pl-PL, pl) from the packs,
// not the English fallback.
func (s *Service) packMessage(lang, msgid string) (i18n.Message, bool) {
	if s.cfg.Packs == nil {
		return i18n.Message{}, false
	}
	for _, l := range i18n.Chain(lang) {
		if strings.EqualFold(l, s.cfg.Source.Language) {
			continue
		}
		if m, ok := s.cfg.Packs.Message(l, msgid); ok {
			return m, true
		}
	}
	return i18n.Message{}, false
}

// Set saves the override of msgid in lang and applies it here at once.
// Texts are trimmed; they must keep the msgid's placeholders, and a plural
// msgid needs every form the language uses.
func (s *Service) Set(ctx context.Context, lang, msgid string, m i18n.Message) error {
	lang, err := s.storeLanguage(ctx, lang)
	if err != nil {
		return err
	}
	src, ok := s.cfg.Source.Messages[msgid]
	if !ok {
		return apperror.Validation(fmt.Sprintf("unknown msgid %q", msgid))
	}
	m = i18n.TrimMessage(m)
	if problems := i18n.CheckOverride(lang, msgid, src, m); len(problems) > 0 {
		details := make([]string, len(problems))
		for i, p := range problems {
			details[i] = p.Detail
		}
		return apperror.Validation(strings.Join(details, "; "))
	}
	value, err := i18n.EncodeOverride(m)
	if err != nil {
		return err
	}
	t, err := translation.NewTranslation(msgid, lang, value)
	if err != nil {
		return apperror.Validation(err.Error())
	}
	if err := s.cfg.Repo.Upsert(ctx, &t); err != nil {
		return err
	}
	return s.changed(ctx, lang)
}

// Delete removes the override of msgid in lang; the pack text applies again.
func (s *Service) Delete(ctx context.Context, lang, msgid string) error {
	lang, err := s.storeLanguage(ctx, lang)
	if err != nil {
		return err
	}
	if err := s.cfg.Repo.Delete(ctx, msgid, lang); err != nil {
		if errors.Is(err, translation.ErrNotFound) {
			return apperror.NotFound("no override for this text")
		}
		return err
	}
	return s.changed(ctx, lang)
}

func (s *Service) changed(ctx context.Context, lang string) error {
	if err := s.Reload(ctx); err != nil {
		return err
	}
	if s.cfg.AfterChange != nil {
		s.cfg.AfterChange(ctx, lang)
	}
	return nil
}

// Reload reads every store language's overrides and replaces the layer. A
// row whose msgid left the source, or that no longer passes the check, is
// skipped and logged. A failed read keeps the layer as it is.
func (s *Service) Reload(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	langs, err := s.Languages(ctx)
	if err != nil {
		return err
	}
	next := make(map[string]map[string]i18n.Message, len(langs))
	for _, lang := range langs {
		msgs, err := s.load(ctx, lang)
		if err != nil {
			return err
		}
		if len(msgs) > 0 {
			next[lang] = msgs
		}
	}
	s.cfg.Layer.Replace(next)
	return nil
}

// RunReload calls Reload every interval until ctx is done. Each read has a
// deadline of one interval; a failure logs a warning. Callers run it in
// its own goroutine.
func (s *Service) RunReload(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			readCtx, cancel := context.WithTimeout(ctx, interval)
			err := s.Reload(readCtx)
			cancel()
			if err != nil && ctx.Err() == nil && s.cfg.Log != nil {
				s.cfg.Log.Warn("wording.reload.failed", map[string]interface{}{"error": err.Error()})
			}
		}
	}
}

// load reads lang's stored overrides that fit the source.
func (s *Service) load(ctx context.Context, lang string) (map[string]i18n.Message, error) {
	rows, err := s.cfg.Repo.ListByLanguage(ctx, lang)
	if err != nil {
		return nil, err
	}
	out := make(map[string]i18n.Message, len(rows))
	for _, row := range rows {
		src, ok := s.cfg.Source.Messages[row.Key]
		if !ok {
			s.skip(lang, row.Key, "msgid is not in the source")
			continue
		}
		m, err := i18n.DecodeOverride(src, row.Value)
		if err != nil {
			s.skip(lang, row.Key, err.Error())
			continue
		}
		if problems := i18n.CheckOverride(lang, row.Key, src, m); len(problems) > 0 {
			s.skip(lang, row.Key, problems[0].Detail)
			continue
		}
		out[row.Key] = m
	}
	return out, nil
}

func (s *Service) skip(lang, msgid, why string) {
	if s.cfg.Log != nil {
		s.cfg.Log.Warn("wording.override.skipped", map[string]interface{}{
			"language": lang, "msgid": msgid, "reason": why,
		})
	}
}

// storeLanguage is lang as the stores spell it, or not found when no store
// offers it.
func (s *Service) storeLanguage(ctx context.Context, lang string) (string, error) {
	langs, err := s.Languages(ctx)
	if err != nil {
		return "", err
	}
	for _, l := range langs {
		if strings.EqualFold(l, strings.TrimSpace(lang)) {
			return l, nil
		}
	}
	return "", apperror.NotFound(fmt.Sprintf("language %q is not offered by any store", lang))
}

// canonical is the BCP 47 spelling translations rows use (pt-BR).
func canonical(lang string) (string, bool) {
	t, err := translation.NewTranslation("x", lang, "x")
	if err != nil {
		return "", false
	}
	return t.Language, true
}
