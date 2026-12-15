package theme

import (
	"fmt"
	"html/template"
	"strings"
)

// Messages is the wording catalog behind the t / tn template functions
// (PR-2232). *i18n.Catalog implements it.
type Messages interface {
	Lookup(lang, msgid string) string
	Plural(lang, msgid string, n int) string
}

// WithMessages backs t / tn with catalog. Without it both show the msgid
// with its placeholders filled.
func WithMessages(m Messages) Option {
	return func(o *loadOptions) {
		o.messages = m
	}
}

// maxLanguageClones bounds the cached per-language template sets. The
// request language is limited to the store's languages (PR-2230), so a
// real shop stays far below; past the bound a render clones without caching.
const maxLanguageClones = 32

// translateFuncs returns t and tn bound to lang. A nil m returns the msgid.
func translateFuncs(m Messages, lang string) template.FuncMap {
	return template.FuncMap{
		"t": func(msgid string, args ...interface{}) (string, error) {
			text := msgid
			if m != nil {
				text = m.Lookup(lang, msgid)
			}
			return fillPlaceholders(msgid, text, args)
		},
		"tn": func(msgid string, count interface{}, args ...interface{}) (string, error) {
			n, ok := toInt(count)
			if !ok {
				return "", fmt.Errorf("tn %q: count must be an integer, got %T", msgid, count)
			}
			text := msgid
			if m != nil {
				text = m.Plural(lang, msgid, n)
			}
			return fillPlaceholders(msgid, text, append([]interface{}{"count", n}, args...))
		},
	}
}

// fillPlaceholders replaces {name} with its value in one pass, so a value
// that contains braces is not substituted again. An unknown {name} stays as
// written. The result is plain text: html/template escapes it.
func fillPlaceholders(msgid, text string, args []interface{}) (string, error) {
	if len(args) == 0 {
		return text, nil
	}
	if len(args)%2 != 0 {
		return "", fmt.Errorf("t %q: arguments must be name, value pairs", msgid)
	}
	for i := 0; i < len(args); i += 2 {
		if name, ok := args[i].(string); !ok || name == "" {
			return "", fmt.Errorf("t %q: placeholder name must be a string, got %T", msgid, args[i])
		}
	}
	var b strings.Builder
	b.Grow(len(text))
	for {
		open := strings.IndexByte(text, '{')
		if open < 0 {
			break
		}
		end := strings.IndexByte(text[open:], '}')
		if end < 0 {
			break
		}
		name := text[open+1 : open+end]
		value, ok := placeholderValue(args, name)
		b.WriteString(text[:open])
		if ok {
			b.WriteString(value)
		} else {
			b.WriteString(text[open : open+end+1])
		}
		text = text[open+end+1:]
	}
	b.WriteString(text)
	return b.String(), nil
}

func placeholderValue(args []interface{}, name string) (string, bool) {
	for i := 0; i < len(args); i += 2 {
		if args[i].(string) == name {
			return fmt.Sprint(args[i+1]), true
		}
	}
	return "", false
}

func toInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case uint:
		return int(n), true
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		return int(n), true
	}
	return 0, false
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
	clone.Funcs(translateFuncs(e.messages, lang))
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
	return translateFuncs(nil, "")
}
