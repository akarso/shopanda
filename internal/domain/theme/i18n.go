package theme

import (
	"encoding/json"
	"fmt"
	"html/template"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

// Messages is the wording catalog behind t / tn (PR-2232).
type Messages = i18n.Messages

// WithMessages backs t / tn with catalog. Without it both show the msgid
// with its placeholders filled.
func WithMessages(m Messages) Option {
	return func(o *loadOptions) {
		o.messages = m
	}
}

// WithThemePacks puts the theme's own packs (<theme>/i18n/*.yaml, PR-2235)
// above the catalog given by WithMessages, which must be an *i18n.Catalog
// or nil.
func WithThemePacks(layer i18n.Layer) Option {
	return func(o *loadOptions) {
		o.themePacks = layer
	}
}

// WithScriptMessages lists the msgids the theme's scripts pass to t('…')
// (PR-2236). script_messages prints the translated ones for the page.
func WithScriptMessages(msgids []string) Option {
	return func(o *loadOptions) {
		o.scripts = append([]string(nil), msgids...)
	}
}

// composeMessages applies WithThemePacks.
func composeMessages(o loadOptions) (Messages, error) {
	if o.themePacks == nil {
		return o.messages, nil
	}
	if o.messages == nil {
		return (*i18n.Catalog)(nil).WithLayer(o.themePacks), nil
	}
	base, ok := o.messages.(*i18n.Catalog)
	if !ok {
		return nil, fmt.Errorf("theme: theme packs need an *i18n.Catalog, got %T", o.messages)
	}
	return base.WithLayer(o.themePacks), nil
}

// Translate is t for Go code (PR-2235): msgid in lang, placeholders filled
// from name, value pairs. Bad arguments leave the text unfilled. A nil
// engine or one without messages gives the msgid.
func (e *Engine) Translate(lang, msgid string, args ...interface{}) string {
	text := msgid
	if e != nil && e.messages != nil {
		text = e.messages.Lookup(lang, msgid)
	}
	if out, err := i18n.Fill(msgid, text, args); err == nil {
		return out
	}
	return text
}

// TranslatePlural is tn for Go code: the plural form of msgid for n, with
// {count} filled.
func (e *Engine) TranslatePlural(lang, msgid string, n int, args ...interface{}) string {
	text := msgid
	if e != nil && e.messages != nil {
		text = e.messages.Plural(lang, msgid, n)
	}
	if out, err := i18n.Fill(msgid, text, append([]interface{}{"count", n}, args...)); err == nil {
		return out
	}
	return text
}

// maxLanguageClones bounds the cached per-language template sets. The
// request language is limited to the store's languages (PR-2230), so a
// real shop stays far below; past the bound a render clones without caching.
const maxLanguageClones = 32

// translateFuncs returns t, tn and script_messages bound to lang. A nil m
// returns the msgid.
func translateFuncs(m Messages, lang string, scripts []string) template.FuncMap {
	funcs := template.FuncMap(i18n.TemplateFuncs(m, lang))
	funcs["script_messages"] = func() template.JS {
		return scriptMessages(m, lang, scripts)
	}
	return funcs
}

// scriptMessages is the JSON object msgid → text of the scripts' msgids that
// have a translation in lang; the rest the script shows as written, so an
// English page carries {}. json.Marshal escapes <, > and &, so the text
// cannot close the <script type="application/json"> element around it.
func scriptMessages(m Messages, lang string, msgids []string) template.JS {
	out := map[string]string{}
	if m != nil {
		for _, id := range msgids {
			if text := m.Lookup(lang, id); text != id {
				out[id] = text
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return template.JS("{}")
	}
	return template.JS(b)
}

// languagePage returns the page template for lang. html/template binds
// functions at parse time and cannot clone an executed set, so the parsed
// pages stay unexecuted masters and each language gets a lazily built clone
// with t / tn bound to it.
func (e *Engine) languagePage(lang, name string) (*template.Template, error) {
	master, ok := e.pages[name]
	if !ok {
		return nil, fmt.Errorf("theme: template %q not found", name)
	}
	if e.messages == nil {
		return master, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	set := e.clones[lang]
	if t := set[name]; t != nil {
		return t, nil
	}
	clone, err := master.Clone()
	if err != nil {
		return nil, fmt.Errorf("theme: clone %q for %q: %w", name, lang, err)
	}
	clone.Funcs(translateFuncs(e.messages, lang, e.scripts))
	if set == nil {
		if len(e.clones) >= maxLanguageClones {
			return clone, nil
		}
		set = make(map[string]*template.Template, len(e.pages))
		e.clones[lang] = set
	}
	set[name] = clone
	return clone, nil
}

// SourceTextFuncs is t / tn showing the msgid with its placeholders filled,
// for code that parses theme templates outside an Engine (tests, tools).
func SourceTextFuncs() template.FuncMap {
	return translateFuncs(nil, "", nil)
}

// FillPlaceholders fills {name} in text from name, value pairs, as t does;
// bad arguments leave text unchanged. For wording that does not come from
// the catalog (theme.yaml storefront.messages).
func FillPlaceholders(text string, args ...interface{}) string {
	if out, err := i18n.Fill(text, text, args); err == nil {
		return out
	}
	return text
}
