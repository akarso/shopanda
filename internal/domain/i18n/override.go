package i18n

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

// OverrideLayer is the merchant's own wording (PR-2239): the top layer of
// the catalog, above theme packs. Its messages are replaced whole on each
// reload, so readers never see half a change.
type OverrideLayer struct {
	byLang atomic.Pointer[map[string]map[string]Message]
}

// NewOverrideLayer returns an empty layer.
func NewOverrideLayer() *OverrideLayer {
	return &OverrideLayer{}
}

// Replace sets the layer's messages by language. Language keys are matched
// ignoring case. The layer keeps its own copy.
func (l *OverrideLayer) Replace(byLang map[string]map[string]Message) {
	next := make(map[string]map[string]Message, len(byLang))
	for lang, msgs := range byLang {
		key := strings.ToLower(strings.TrimSpace(lang))
		dst := next[key]
		if dst == nil {
			dst = make(map[string]Message, len(msgs))
			next[key] = dst
		}
		for id, m := range msgs {
			dst[id] = m
		}
	}
	l.byLang.Store(&next)
}

// Message implements Layer.
func (l *OverrideLayer) Message(lang, msgid string) (Message, bool) {
	if l == nil {
		return Message{}, false
	}
	p := l.byLang.Load()
	if p == nil {
		return Message{}, false
	}
	m, ok := (*p)[strings.ToLower(lang)][msgid]
	return m, ok
}

// Has reports whether msgid has an override in lang's chain (pl-PL, pl).
func (l *OverrideLayer) Has(lang, msgid string) bool {
	if l == nil {
		return false
	}
	for _, link := range Chain(lang) {
		if _, ok := l.Message(link, msgid); ok {
			return true
		}
	}
	return false
}

// EncodeOverride is the stored form of an override: the text, or the
// plural forms as a JSON object.
func EncodeOverride(m Message) (string, error) {
	if len(m.Plural) == 0 {
		return m.Text, nil
	}
	b, err := json.Marshal(m.Plural)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// DecodeOverride reads a stored override of a msgid whose source message
// is src: a plural source stores its forms as JSON, a plain one the text.
func DecodeOverride(src Message, value string) (Message, error) {
	if len(src.Plural) == 0 {
		return Message{Text: value}, nil
	}
	var forms map[string]string
	if err := json.Unmarshal([]byte(value), &forms); err != nil {
		return Message{}, fmt.Errorf("plural override is not a JSON object of forms: %v", err)
	}
	if len(forms) == 0 {
		return Message{}, errors.New("plural override has no forms")
	}
	return Message{Plural: forms}, nil
}

// CheckOverride is Check for one override of msgid in lang: every finding
// is an error, since a merchant sees it at once. src is the msgid's source
// message (en.yaml). A blank text or form is an error.
func CheckOverride(lang, msgid string, src, m Message) []Problem {
	if err := validateMessage(TrimMessage(m)); err != nil {
		return []Problem{{Severity: Error, Msgid: msgid, Detail: err.Error()}}
	}
	source := Pack{Language: "en", Messages: map[string]Message{msgid: src}}
	pack := Pack{Language: lang, Messages: map[string]Message{msgid: m}}
	problems := Check(source, pack)
	for i := range problems {
		problems[i].Severity = Error
	}
	return problems
}

// TrimMessage trims the text and every plural form.
func TrimMessage(m Message) Message {
	out := Message{Text: strings.TrimSpace(m.Text)}
	if len(m.Plural) > 0 {
		out.Plural = make(map[string]string, len(m.Plural))
		for f, s := range m.Plural {
			out.Plural[f] = strings.TrimSpace(s)
		}
	}
	return out
}
