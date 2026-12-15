// Package i18n is the message catalog for the shop's own wording (PR-2231):
// language packs keyed by the English source text (msgid), layered by
// precedence, with CLDR plural forms. Callers substitute placeholders such
// as {name} and {count}; the catalog only picks the text.
package i18n

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// ErrInvalidPack wraps every pack validation error.
var ErrInvalidPack = errors.New("invalid language pack")

// Message is one translation: Text, or Plural forms keyed by CLDR category
// (zero, one, two, few, many, other; other is required).
type Message struct {
	Text   string
	Plural map[string]string
}

// Pack is the messages of one language from one source (a file).
type Pack struct {
	Source   string // file name, for errors and logs
	Language string // canonical BCP 47 tag
	Messages map[string]Message
}

var pluralForms = map[string]plural.Form{
	"zero": plural.Zero, "one": plural.One, "two": plural.Two,
	"few": plural.Few, "many": plural.Many, "other": plural.Other,
}

// NewPack validates and builds a pack. Errors wrap ErrInvalidPack and name
// source and the message.
func NewPack(source, lang string, messages map[string]Message) (Pack, error) {
	tag, err := language.Parse(strings.TrimSpace(lang))
	if err != nil {
		return Pack{}, fmt.Errorf("%w %s: language %q is not a BCP 47 tag", ErrInvalidPack, source, lang)
	}
	out := make(map[string]Message, len(messages))
	for msgid, m := range messages {
		if strings.TrimSpace(msgid) == "" {
			return Pack{}, fmt.Errorf("%w %s: empty msgid", ErrInvalidPack, source)
		}
		if err := validateMessage(m); err != nil {
			return Pack{}, fmt.Errorf("%w %s: message %q: %v", ErrInvalidPack, source, msgid, err)
		}
		out[msgid] = m
	}
	return Pack{Source: source, Language: tag.String(), Messages: out}, nil
}

func validateMessage(m Message) error {
	switch {
	case m.Text != "" && len(m.Plural) > 0:
		return errors.New("both text and plural forms")
	case len(m.Plural) == 0:
		if m.Text == "" {
			return errors.New("empty text")
		}
		return nil
	}
	forms := make([]string, 0, len(m.Plural))
	for form := range m.Plural {
		forms = append(forms, form)
	}
	sort.Strings(forms)
	for _, form := range forms {
		if _, ok := pluralForms[form]; !ok {
			return fmt.Errorf("unknown plural form %q (use zero, one, two, few, many, other)", form)
		}
		if m.Plural[form] == "" {
			return fmt.Errorf("plural form %q is empty", form)
		}
	}
	if _, ok := m.Plural["other"]; !ok {
		return errors.New(`plural form "other" is required`)
	}
	return nil
}

// Layer is one source of messages in the precedence order (merchant
// overrides, theme, installed packs, core packs).
type Layer interface {
	Message(lang, msgid string) (Message, bool)
}

// PackLayer holds packs by language. Of two packs for one language, the
// later one wins per msgid.
type PackLayer struct {
	byLang map[string]map[string]Message
}

// NewPackLayer merges packs into one layer.
func NewPackLayer(packs ...Pack) *PackLayer {
	l := &PackLayer{byLang: map[string]map[string]Message{}}
	for _, p := range packs {
		key := strings.ToLower(p.Language)
		msgs := l.byLang[key]
		if msgs == nil {
			msgs = map[string]Message{}
			l.byLang[key] = msgs
		}
		for id, m := range p.Messages {
			msgs[id] = m
		}
	}
	return l
}

// Message implements Layer.
func (l *PackLayer) Message(lang, msgid string) (Message, bool) {
	if l == nil {
		return Message{}, false
	}
	m, ok := l.byLang[strings.ToLower(lang)][msgid]
	return m, ok
}

// Languages lists the layer's languages (lower case), sorted.
func (l *PackLayer) Languages() []string {
	if l == nil {
		return nil
	}
	out := make([]string, 0, len(l.byLang))
	for lang := range l.byLang {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

// Catalog looks messages up through its layers, highest precedence first.
// For each layer the language chain is tried (pl-PL, then pl); the first
// hit wins, so a higher layer's base language beats a lower layer's region.
// Nothing found gives the msgid.
type Catalog struct {
	// overrides is the merchant's wording (PR-2239), above every layer;
	// WithLayer keeps it on top.
	overrides Layer
	layers    []Layer

	// chains memoizes Chain per request language: parsing a tag costs more
	// than the lookup itself, and a page calls t many times.
	chains     sync.Map // lang -> []chainLink
	chainCount atomic.Int32
}

type chainLink struct {
	lang string
	tag  language.Tag
}

// maxCachedChains bounds the memo; request languages are the stores'
// languages (PR-2230), so a shop stays far below it.
const maxCachedChains = 64

// NewCatalog builds a catalog from layers, highest precedence first. Nil
// layers are skipped.
func NewCatalog(layers ...Layer) *Catalog {
	c := &Catalog{}
	for _, l := range layers {
		if l != nil {
			c.layers = append(c.layers, l)
		}
	}
	return c
}

// WithLayer returns a catalog with top above c's layers (PR-2235: a
// theme's own packs above the shop's). c is not changed; a nil c gives a
// catalog of top alone.
func (c *Catalog) WithLayer(top Layer) *Catalog {
	layers := []Layer{top}
	var overrides Layer
	if c != nil {
		layers = append(layers, c.layers...)
		overrides = c.overrides
	}
	out := NewCatalog(layers...)
	out.overrides = overrides
	return out
}

// WithOverrides returns a catalog with the merchant's wording above all of
// c's layers and above any layer added later with WithLayer (PR-2239). c is
// not changed.
func (c *Catalog) WithOverrides(overrides Layer) *Catalog {
	var layers []Layer
	if c != nil {
		layers = c.layers
	}
	out := NewCatalog(layers...)
	out.overrides = overrides
	return out
}

// Message is the message for msgid in lang's chain without placeholders
// filled, and whether any layer has it.
func (c *Catalog) Message(lang, msgid string) (Message, bool) {
	m, _, ok := c.find(lang, msgid)
	return m, ok
}

// Lookup returns the text of msgid in lang (a plural message gives its
// other form), else msgid.
func (c *Catalog) Lookup(lang, msgid string) string {
	m, _, ok := c.find(lang, msgid)
	if !ok {
		return msgid
	}
	if m.Text != "" {
		return m.Text
	}
	return m.Plural["other"]
}

// Plural returns the form of msgid for n in lang by CLDR cardinal rules:
// the form for n, else other. A plain message is its text for every n.
// Nothing found gives msgid.
func (c *Catalog) Plural(lang, msgid string, n int) string {
	m, tag, ok := c.find(lang, msgid)
	if !ok {
		return msgid
	}
	if len(m.Plural) == 0 {
		return m.Text
	}
	if n < 0 {
		n = -n
	}
	form := plural.Cardinal.MatchPlural(tag, n, 0, 0, 0, 0)
	for name, f := range pluralForms {
		if f == form {
			if text, ok := m.Plural[name]; ok {
				return text
			}
		}
	}
	return m.Plural["other"]
}

func (c *Catalog) find(lang, msgid string) (Message, language.Tag, bool) {
	if c == nil {
		return Message{}, language.Und, false
	}
	chain := c.chain(lang)
	if c.overrides != nil {
		if m, tag, ok := findIn(c.overrides, chain, msgid); ok {
			return m, tag, true
		}
	}
	for _, l := range c.layers {
		if m, tag, ok := findIn(l, chain, msgid); ok {
			return m, tag, true
		}
	}
	return Message{}, language.Und, false
}

func findIn(l Layer, chain []chainLink, msgid string) (Message, language.Tag, bool) {
	for _, link := range chain {
		if m, ok := l.Message(link.lang, msgid); ok {
			return m, link.tag, true
		}
	}
	return Message{}, language.Und, false
}

func (c *Catalog) chain(lang string) []chainLink {
	if v, ok := c.chains.Load(lang); ok {
		return v.([]chainLink)
	}
	langs := Chain(lang)
	links := make([]chainLink, len(langs))
	for i, l := range langs {
		links[i] = chainLink{lang: l, tag: language.Make(l)}
	}
	if c.chainCount.Load() < maxCachedChains {
		if _, loaded := c.chains.LoadOrStore(lang, links); !loaded {
			c.chainCount.Add(1)
		}
	}
	return links
}

// Chain is the languages tried for lang, most specific first: "pl-PL" →
// ["pl-PL", "pl"]. An invalid or empty tag gives none (the msgid is used).
func Chain(lang string) []string {
	tag, err := language.Parse(strings.TrimSpace(lang))
	if err != nil || tag == language.Und {
		return nil
	}
	out := []string{tag.String()}
	base, conf := tag.Base()
	if conf != language.No && base.String() != tag.String() {
		out = append(out, base.String())
	}
	return out
}
