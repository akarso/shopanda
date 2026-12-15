package i18n

import (
	"fmt"
	"strings"
)

// Messages is the wording catalog behind the t / tn template functions
// (PR-2232); *Catalog implements it.
type Messages interface {
	Lookup(lang, msgid string) string
	Plural(lang, msgid string, n int) string
}

// TemplateFuncs returns t and tn bound to lang, for html/template and
// text/template alike (themes PR-2232, emails PR-2237). A nil m gives the
// msgid with its placeholders filled.
//
//	{{ t "Hello, {name}" "name" .Name }}  {{ tn "{count} item" .Count }}
func TemplateFuncs(m Messages, lang string) map[string]interface{} {
	return map[string]interface{}{
		"t": func(msgid string, args ...interface{}) (string, error) {
			text := msgid
			if m != nil {
				text = m.Lookup(lang, msgid)
			}
			return Fill(msgid, text, args)
		},
		"tn": func(msgid string, count interface{}, args ...interface{}) (string, error) {
			n, ok := ToCount(count)
			if !ok {
				return "", fmt.Errorf("tn %q: count must be an integer, got %T", msgid, count)
			}
			text := msgid
			if m != nil {
				text = m.Plural(lang, msgid, n)
			}
			return Fill(msgid, text, append([]interface{}{"count", n}, args...))
		},
	}
}

// Fill replaces {name} with its value in one pass, so a value
// that contains braces is not substituted again. An unknown {name} stays as
// written. msgid names the message in errors. The result is plain text:
// html/template escapes it.
func Fill(msgid, text string, args []interface{}) (string, error) {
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

func ToCount(v interface{}) (int, bool) {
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
