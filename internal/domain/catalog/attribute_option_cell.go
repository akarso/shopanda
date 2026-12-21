package catalog

import (
	"errors"
	"sort"
	"strings"
)

// The attribute CSV options cell (PR-1948c). Options are separated by "|".
// Each option is its value, then optionally "::" and the default label,
// then "::lang=label" per store language:
//
//	vinyl|books, magazines::Books and magazines::pl=Książki i czasopisma
//
// A backslash makes the next character plain, so a value or label may hold
// "|", "::" or "\" (written "\|", "\::" / "\:" and "\\"). A cell with no
// "|", "::" or "\" is the format before PR-1948c: values separated by
// commas. A single value with a comma is therefore written with a "|" after
// it ("books, magazines|"); a cell with two or more options has a "|" anyway.

// AttributeOptionCell is one option read from a cell. Labeled says whether
// the cell gave its labels ("::" after the value); an option given as a bare
// value leaves its stored labels to the caller.
type AttributeOptionCell struct {
	Option  AttributeOption
	Labeled bool
}

// ParseAttributeOptionsCell reads an options cell. Blank options are
// dropped; values and labels are trimmed.
func ParseAttributeOptionsCell(raw string) ([]AttributeOptionCell, error) {
	if !strings.ContainsAny(raw, `|\`) && !strings.Contains(raw, "::") {
		var out []AttributeOptionCell
		for _, part := range strings.Split(raw, ",") {
			if v := strings.TrimSpace(part); v != "" {
				out = append(out, AttributeOptionCell{Option: AttributeOption{Value: v}})
			}
		}
		return out, nil
	}
	var out []AttributeOptionCell
	for _, segs := range splitOptionsCell(raw) {
		cell, keep, err := optionFromSegments(segs)
		if err != nil {
			return nil, err
		}
		if keep {
			out = append(out, cell)
		}
	}
	return out, nil
}

// splitOptionsCell cuts raw into options and each option into its "::"
// segments, honouring backslash escapes.
func splitOptionsCell(raw string) [][]string {
	var options [][]string
	var segs []string
	var cur strings.Builder
	rs := []rune(raw)
	for i := 0; i < len(rs); i++ {
		switch {
		case rs[i] == '\\' && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
		case rs[i] == '|':
			options = append(options, append(segs, cur.String()))
			segs = nil
			cur.Reset()
		case rs[i] == ':' && i+1 < len(rs) && rs[i+1] == ':':
			segs = append(segs, cur.String())
			cur.Reset()
			i++
		default:
			cur.WriteRune(rs[i])
		}
	}
	return append(options, append(segs, cur.String()))
}

func optionFromSegments(segs []string) (AttributeOptionCell, bool, error) {
	value := strings.TrimSpace(segs[0])
	if len(segs) == 1 {
		return AttributeOptionCell{Option: AttributeOption{Value: value}}, value != "", nil
	}
	if value == "" {
		return AttributeOptionCell{}, false, errors.New("an option has labels but no value")
	}
	o := AttributeOption{Value: value, Label: strings.TrimSpace(segs[1])}
	for _, seg := range segs[2:] {
		lang, text, ok := strings.Cut(seg, "=")
		lang = strings.TrimSpace(lang)
		if !ok || lang == "" {
			return AttributeOptionCell{}, false, errors.New("option " + quote(value) + ": " + quote(strings.TrimSpace(seg)) + " is not language=label")
		}
		if o.Labels == nil {
			o.Labels = map[string]string{}
		}
		for k := range o.Labels {
			if strings.EqualFold(k, lang) {
				return AttributeOptionCell{}, false, errors.New("option " + quote(value) + " has two labels for " + quote(lang))
			}
		}
		o.Labels[lang] = strings.TrimSpace(text)
	}
	return AttributeOptionCell{Option: o, Labeled: true}, true, nil
}

// FormatAttributeOptionsCell writes options in the cell format; reading it
// back gives the same options (language labels in sorted key order).
func FormatAttributeOptionsCell(opts []AttributeOption) string {
	parts := make([]string, len(opts))
	for i, o := range opts {
		var b strings.Builder
		b.WriteString(escapeCellText(o.Value))
		if o.Label != "" || len(o.Labels) > 0 {
			b.WriteString("::")
			b.WriteString(escapeCellText(o.Label))
			langs := make([]string, 0, len(o.Labels))
			for k := range o.Labels {
				langs = append(langs, k)
			}
			sort.Strings(langs)
			for _, k := range langs {
				b.WriteString("::")
				b.WriteString(escapeCellText(k))
				b.WriteString("=")
				b.WriteString(escapeCellText(o.Labels[k]))
			}
		}
		parts[i] = b.String()
	}
	cell := strings.Join(parts, "|")
	if strings.Contains(cell, ",") && !strings.ContainsAny(cell, `|\`) && !strings.Contains(cell, "::") {
		cell += "|"
	}
	return cell
}

// escapeCellText escapes "\" and "|", and a ":" that would start or end a
// "::" (followed by ":" or last in the text).
func escapeCellText(s string) string {
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		switch {
		case r == '\\' || r == '|':
			b.WriteRune('\\')
		case r == ':' && (i+1 == len(rs) || rs[i+1] == ':'):
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
