package catalog

import (
	"encoding/json"
	"errors"
	"strings"
)

// MaxAttributeOptionLabelLen bounds an option's default and language labels.
const MaxAttributeOptionLabelLen = 200

// AttributeOption is one allowed value of a select attribute (PR-1948).
// Value is what products store and filters use; Label is the default text
// shoppers see; Labels maps a store language (pl, de, …) to its text.
type AttributeOption struct {
	Value  string            `json:"value"`
	Label  string            `json:"label,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
}

// UnmarshalJSON reads an option object or, for definitions saved before
// PR-1948, a plain string (value and label are the string).
func (o *AttributeOption) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*o = AttributeOption{Value: s}
		return nil
	}
	type plain AttributeOption
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return errors.New("attribute option must be a string or an object with a value")
	}
	*o = AttributeOption(p)
	return nil
}

// AttributeOptionsFromValues makes options whose label is the value.
func AttributeOptionsFromValues(values ...string) []AttributeOption {
	out := make([]AttributeOption, len(values))
	for i, v := range values {
		out[i] = AttributeOption{Value: v}
	}
	return out
}

// DisplayLabel is the option text in lang: the label for that language (or
// its base language, pl for pl-PL), else the default label, else the value.
func (o AttributeOption) DisplayLabel(lang string) string {
	if text, ok := o.languageLabel(lang); ok {
		return text
	}
	if o.Label != "" {
		return o.Label
	}
	return o.Value
}

func (o AttributeOption) languageLabel(lang string) (string, bool) {
	lang = strings.TrimSpace(lang)
	if len(o.Labels) == 0 {
		return "", false
	}
	base, _, _ := strings.Cut(lang, "-")
	var baseText string
	for k, v := range o.Labels {
		if v == "" {
			continue
		}
		if strings.EqualFold(k, lang) {
			return v, true
		}
		if strings.EqualFold(k, base) {
			baseText = v
		}
	}
	return baseText, baseText != ""
}

// OptionValues are the option values in order.
func (a Attribute) OptionValues() []string {
	out := make([]string, len(a.Options))
	for i, o := range a.Options {
		out[i] = o.Value
	}
	return out
}

// Option is the option with value, if any.
func (a Attribute) Option(value string) (AttributeOption, bool) {
	for _, o := range a.Options {
		if o.Value == value {
			return o, true
		}
	}
	return AttributeOption{}, false
}

// OptionLabel is the shopper text for value in lang; a value that is not an
// option is returned as it is.
func (a Attribute) OptionLabel(value, lang string) string {
	if o, ok := a.Option(value); ok {
		return o.DisplayLabel(lang)
	}
	return value
}

// NormalizeAttributeOptions trims values and labels, drops options with an
// empty value and empty language labels. Commas are kept.
func NormalizeAttributeOptions(opts []AttributeOption) []AttributeOption {
	if opts == nil {
		return nil
	}
	out := make([]AttributeOption, 0, len(opts))
	for _, o := range opts {
		o.Value = strings.TrimSpace(o.Value)
		if o.Value == "" {
			continue
		}
		o.Label = strings.TrimSpace(o.Label)
		if o.Label == o.Value {
			o.Label = ""
		}
		var labels map[string]string
		for k, v := range o.Labels {
			k, v = strings.TrimSpace(k), strings.TrimSpace(v)
			if k == "" || v == "" {
				continue
			}
			if labels == nil {
				labels = make(map[string]string, len(o.Labels))
			}
			labels[k] = v
		}
		o.Labels = labels
		out = append(out, o)
	}
	return out
}

// ValidateAttributeOptions checks normalized options: unique values and
// labels within MaxAttributeOptionLabelLen characters.
func ValidateAttributeOptions(opts []AttributeOption) error {
	seen := make(map[string]struct{}, len(opts))
	for _, o := range opts {
		if _, dup := seen[o.Value]; dup {
			return errors.New("option value " + quote(o.Value) + " is used twice")
		}
		seen[o.Value] = struct{}{}
		if tooLong(o.Value) {
			return errors.New("an option value is longer than 200 characters")
		}
		if tooLong(o.Label) {
			return errors.New("option " + quote(o.Value) + " label is longer than 200 characters")
		}
		for lang, text := range o.Labels {
			if tooLong(text) {
				return errors.New("option " + quote(o.Value) + " label for " + lang + " is longer than 200 characters")
			}
		}
	}
	return nil
}

// AttributeOptionsHaveLanguageLabels reports whether any option has a
// label for a language.
func AttributeOptionsHaveLanguageLabels(opts []AttributeOption) bool {
	for _, o := range opts {
		if len(o.Labels) > 0 {
			return true
		}
	}
	return false
}

// ResolveOptionLanguages spells each label language key of opts as in langs
// (the store languages, matched case-insensitively). A key no store offers
// is kept in its stored spelling when the option with the same value in
// prev already had a label for it (PR-1948b), so removing a store language
// does not make the attribute unsavable; otherwise it is an error.
func ResolveOptionLanguages(opts []AttributeOption, langs []string, prev []AttributeOption) error {
	for i := range opts {
		if len(opts[i].Labels) == 0 {
			continue
		}
		labels := make(map[string]string, len(opts[i].Labels))
		for key, text := range opts[i].Labels {
			lang, ok := matchLanguage(langs, key)
			if !ok {
				lang, ok = storedLabelLanguage(prev, opts[i].Value, key)
			}
			if !ok {
				return errors.New("option " + quote(opts[i].Value) + " has a label for " + quote(key) + ", which no store offers")
			}
			labels[lang] = text
		}
		opts[i].Labels = labels
	}
	return nil
}

func matchLanguage(langs []string, key string) (string, bool) {
	for _, l := range langs {
		if strings.EqualFold(l, key) {
			return l, true
		}
	}
	return "", false
}

// storedLabelLanguage is the stored spelling of key when the option with
// value already had a label for it.
func storedLabelLanguage(prev []AttributeOption, value, key string) (string, bool) {
	for _, o := range prev {
		if o.Value != value {
			continue
		}
		for k := range o.Labels {
			if strings.EqualFold(k, key) {
				return k, true
			}
		}
	}
	return "", false
}

func tooLong(s string) bool {
	return len([]rune(s)) > MaxAttributeOptionLabelLen
}

func quote(s string) string {
	return "\"" + s + "\""
}

func cloneAttributeOptions(opts []AttributeOption) []AttributeOption {
	if opts == nil {
		return nil
	}
	out := make([]AttributeOption, len(opts))
	for i, o := range opts {
		out[i] = o
		if o.Labels != nil {
			labels := make(map[string]string, len(o.Labels))
			for k, v := range o.Labels {
				labels[k] = v
			}
			out[i].Labels = labels
		}
	}
	return out
}
