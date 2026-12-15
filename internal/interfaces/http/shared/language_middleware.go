package shared

import (
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/translation"
	"golang.org/x/text/language"
)

// localeRe matches BCP 47 primary language (2-3 alpha) optionally followed
// by a region subtag. This pre-filters candidates before parsing.
var localeRe = regexp.MustCompile(`(?i)^[a-z]{2,3}(-[a-z]{2})?$`)

// LanguageMiddleware resolves the request language. With a store in the
// context (StoreMiddleware) only the store's languages count (PR-2230, Q1):
//  1. ?lang= when the store offers it
//  2. Accept-Language: the first tag by q-value the store offers
//  3. the store's primary language
//
// A tag matches a store language exactly, else by base language ("es-MX"
// gets "es", "pt" gets "pt-BR"); the store's spelling is used. Without a
// store any valid ?lang= or Accept-Language tag is used, else "en".
//
// The resolved language is stored in the context via translation.WithLanguage.
func LanguageMiddleware() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			lang := resolveRequestLanguage(r)
			ctx := translation.WithLanguage(r.Context(), lang)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func resolveRequestLanguage(r *http.Request) string {
	candidates := make([]string, 0, 4)
	if candidate, ok := normalizeLocale(r.URL.Query().Get("lang")); ok {
		candidates = append(candidates, candidate)
	}
	candidates = append(candidates, acceptLanguageTags(r.Header.Get("Accept-Language"))...)

	s := store.FromContext(r.Context())
	if s == nil {
		if len(candidates) > 0 {
			return candidates[0]
		}
		return "en"
	}
	offered := make([]string, 0, 1+len(s.ExtraLanguages))
	for _, l := range s.Languages() {
		if canonical, ok := normalizeLocale(l); ok {
			offered = append(offered, canonical)
		}
	}
	for _, candidate := range candidates {
		if match, ok := matchOffered(candidate, offered); ok {
			return match
		}
	}
	if len(offered) > 0 {
		return offered[0]
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return "en"
}

// matchOffered returns the offered language equal to candidate, else the
// first one with the same base language.
func matchOffered(candidate string, offered []string) (string, bool) {
	for _, o := range offered {
		if strings.EqualFold(o, candidate) {
			return o, true
		}
	}
	base := baseLanguage(candidate)
	for _, o := range offered {
		if baseLanguage(o) == base {
			return o, true
		}
	}
	return "", false
}

func baseLanguage(tag string) string {
	b, _, _ := strings.Cut(strings.ToLower(tag), "-")
	return b
}

// normalizeLocale validates and canonicalizes a locale string using BCP 47
// parsing. Returns the canonical tag and true if valid, or ("", false).
func normalizeLocale(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || !localeRe.MatchString(s) {
		return "", false
	}
	tag, err := language.Parse(s)
	if err != nil {
		return "", false
	}
	return tag.String(), true
}

// acceptLanguageTags returns the valid tags of an Accept-Language header,
// highest q-value first (ties keep header order). Entries with q=0 or a
// malformed q-value are skipped.
func acceptLanguageTags(header string) []string {
	if header == "" {
		return nil
	}
	type entry struct {
		tag string
		q   float64
	}
	var entries []entry
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag := part
		q := 1.0
		if idx := strings.IndexByte(part, ';'); idx >= 0 {
			tag = part[:idx]
			qPart := strings.TrimSpace(part[idx+1:])
			if strings.HasPrefix(qPart, "q=") {
				parsed, err := strconv.ParseFloat(qPart[2:], 64)
				if err != nil || parsed <= 0 || parsed > 1 {
					continue // malformed or out-of-range q-value, skip entry
				}
				q = parsed
			}
		}
		canonical, ok := normalizeLocale(tag)
		if !ok {
			continue
		}
		entries = append(entries, entry{tag: canonical, q: q})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].q > entries[j].q })
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.tag
	}
	return out
}
