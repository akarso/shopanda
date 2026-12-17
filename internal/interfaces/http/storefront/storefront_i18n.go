package storefront

import (
	"context"
	"errors"
	"strings"

	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/domain/translation"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// wordingOverrides is the merchant's wording layer (PR-2239), checked so an
// override also beats theme.yaml storefront.messages.
type wordingOverrides interface {
	Has(lang, msgid string) bool
}

// WithWordingOverrides makes merchant overrides (the catalog's top layer)
// win over theme.yaml storefront.messages. The theme engines' catalog must
// carry the same layer (i18n.Catalog.WithOverrides).
func (h *StorefrontHandler) WithWordingOverrides(o wordingOverrides) *StorefrontHandler {
	h.wordingOverrides = o
	return h
}

// T is the storefront's own Go text in the request language (PR-2235),
// like {{ t }} in templates. Wording, highest first: the merchant's override
// (PR-2239), theme.yaml
// storefront.messages (PR-2121; only in the store's primary language, as it
// has no language of its own), the theme's i18n/<lang>.yaml, installed and
// core packs, then msgid. shopanda i18n extract lists every h.T("…") call.
func (h *StorefrontHandler) T(ctx context.Context, msgid string, args ...interface{}) string {
	return h.translate(ctx, msgid, args...)
}

// Tn is T with a count: the plural form for n, {count} filled.
func (h *StorefrontHandler) Tn(ctx context.Context, msgid string, n int, args ...interface{}) string {
	return h.translatePlural(ctx, msgid, n, args...)
}

func (h *StorefrontHandler) translate(ctx context.Context, msgid string, args ...interface{}) string {
	if text, ok := h.themeWording(ctx, msgid, msgid); ok {
		return theme.FillPlaceholders(text, args...)
	}
	return h.theme(ctx).Translate(translation.LanguageFromContext(ctx), msgid, args...)
}

func (h *StorefrontHandler) translatePlural(ctx context.Context, msgid string, n int, args ...interface{}) string {
	if text, ok := h.themeWording(ctx, msgid, msgid); ok {
		return theme.FillPlaceholders(text, append([]interface{}{"count", n}, args...)...)
	}
	return h.theme(ctx).TranslatePlural(translation.LanguageFromContext(ctx), msgid, n, args...)
}

// themeWording is the theme.yaml storefront.messages entry for text when the
// request is in the store's primary language (or there is no store), and
// the merchant has no override of msgid (the pack key of text).
func (h *StorefrontHandler) themeWording(ctx context.Context, text, msgid string) (string, bool) {
	if h != nil && h.wordingOverrides != nil && h.wordingOverrides.Has(translation.LanguageFromContext(ctx), msgid) {
		return "", false
	}
	if st := store.FromContext(ctx); st != nil && st.Language != "" {
		lang, ok := translation.LanguageOK(ctx)
		if ok && !sameLanguage(lang, st.Language) {
			return "", false
		}
	}
	return h.themeMeta(ctx).Storefront.Message(text)
}

// sameLanguage compares tags ignoring case: the language middleware
// already uses the store's spelling (PR-2230).
func sameLanguage(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// shopMessage is a server message (an apperror text from a service) for a
// shopper: the theme's or pack's wording of it as a sentence, else the
// sentence (PR-2121, PR-2235). Packs key it by the sentence form, which
// serverMessages lists for i18n extract.
func (h *StorefrontHandler) shopMessage(ctx context.Context, msg string) string {
	sentence := tidyMessage(msg)
	if text, ok := h.themeWording(ctx, msg, sentence); ok {
		return text
	}
	return h.theme(ctx).Translate(translation.LanguageFromContext(ctx), sentence)
}

// customerErrorText is the string shown to a shopper for err: the
// apperror.Message (Error() keeps wrapped detail for logs), translated when
// a pack or the theme has its sentence form; otherwise as the service wrote
// it, so untranslated text reads as before.
func (h *StorefrontHandler) customerErrorText(ctx context.Context, err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	var appErr *apperror.Error
	if errors.As(err, &appErr) && appErr.Message != "" {
		msg = appErr.Message
	}
	sentence := tidyMessage(msg)
	if text, ok := h.themeWording(ctx, msg, sentence); ok {
		return text
	}
	if text := h.theme(ctx).Translate(translation.LanguageFromContext(ctx), sentence); text != sentence {
		return text
	}
	return msg
}

// storefrontText is T / Tn bound to one request, for helpers that are not
// handler methods. tx.T("…") is extracted like h.T.
type storefrontText struct {
	h   *StorefrontHandler
	ctx context.Context
}

func (h *StorefrontHandler) text(ctx context.Context) storefrontText {
	return storefrontText{h: h, ctx: ctx}
}

// T is StorefrontHandler.T for the bound request.
func (t storefrontText) T(msgid string, args ...interface{}) string {
	if t.ctx == nil {
		t.ctx = context.Background()
	}
	return t.h.translate(t.ctx, msgid, args...)
}

// language is the request language (empty without one).
func (t storefrontText) language() string {
	if t.ctx == nil {
		return ""
	}
	return translation.LanguageFromContext(t.ctx)
}

// Tn is StorefrontHandler.Tn for the bound request.
func (t storefrontText) Tn(msgid string, n int, args ...interface{}) string {
	if t.ctx == nil {
		t.ctx = context.Background()
	}
	return t.h.translatePlural(t.ctx, msgid, n, args...)
}
