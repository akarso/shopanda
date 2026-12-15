package i18n

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Msgid is one use of a message in code or a template (PR-2233).
type Msgid struct {
	ID     string
	Plural bool   // used with a count (tn / Tn)
	Pos    string // file:line, for reports
}

// Severity of a check problem.
type Severity int

const (
	// Error: the pack shows wrong text (placeholders, plural forms).
	Error Severity = iota
	// Warning: the pack is incomplete or has leftovers.
	Warning
)

// Problem is one finding of Check.
type Problem struct {
	Severity Severity
	Msgid    string
	Detail   string
}

func (p Problem) String() string {
	level := "error"
	if p.Severity == Warning {
		level = "warning"
	}
	return fmt.Sprintf("%s: %q: %s", level, p.Msgid, p.Detail)
}

// HasErrors reports whether any problem is an Error.
func HasErrors(problems []Problem) bool {
	for _, p := range problems {
		if p.Severity == Error {
			return true
		}
	}
	return false
}

// pluralProbe is how far PluralForms counts; every CLDR integer rule
// repeats well within it.
const pluralProbe = 1000

// PluralForms is the plural forms lang uses for whole counts, plus other
// (always required), in CLDR order. An invalid tag gives [other].
func PluralForms(lang string) []string {
	tag, err := language.Parse(strings.TrimSpace(lang))
	if err != nil {
		return []string{"other"}
	}
	used := map[plural.Form]bool{plural.Other: true}
	for n := 0; n <= pluralProbe; n++ {
		used[plural.Cardinal.MatchPlural(tag, n, 0, 0, 0, 0)] = true
	}
	var out []string
	for _, name := range pluralOrder {
		if used[pluralForms[name]] {
			out = append(out, name)
		}
	}
	return out
}

var pluralOrder = []string{"zero", "one", "two", "few", "many", "other"}

var placeholderRE = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func placeholders(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range placeholderRE.FindAllStringSubmatch(s, -1) {
		out[m[1]] = true
	}
	return out
}

// Check compares pack with source, the pack of every msgid (en.yaml from
// i18n extract). Errors: placeholders that differ from the msgid's, a plain
// text where the source has plural forms or the reverse, plural forms the
// language needs but the pack lacks. Warnings: a msgid without translation,
// a translation of a msgid no longer in the source, a plural form the
// language does not use. A plural form may leave out {count}.
func Check(source, pack Pack) []Problem {
	var out []Problem
	add := func(sev Severity, msgid, format string, args ...interface{}) {
		out = append(out, Problem{Severity: sev, Msgid: msgid, Detail: fmt.Sprintf(format, args...)})
	}
	forms := PluralForms(pack.Language)
	for msgid, src := range source.Messages {
		m, ok := pack.Messages[msgid]
		if !ok {
			add(Warning, msgid, "missing translation")
			continue
		}
		isPlural := len(src.Plural) > 0
		switch {
		case isPlural && len(m.Plural) == 0:
			add(Error, msgid, "needs plural forms (%s)", strings.Join(forms, ", "))
			continue
		case !isPlural && len(m.Plural) > 0:
			add(Error, msgid, "must be a single text, not plural forms")
			continue
		}
		want := placeholders(msgid)
		texts := map[string]string{"": m.Text}
		if isPlural {
			texts = m.Plural
			var missing []string
			for _, f := range forms {
				if _, ok := m.Plural[f]; !ok {
					missing = append(missing, f)
				}
			}
			if len(missing) > 0 {
				add(Error, msgid, "missing plural forms %s", strings.Join(missing, ", "))
			}
			for f := range m.Plural {
				if !contains(forms, f) {
					add(Warning, msgid, "plural form %q is not used by %s", f, pack.Language)
				}
			}
		}
		for _, text := range texts {
			got := placeholders(text)
			for name := range got {
				if !want[name] {
					add(Error, msgid, "placeholder {%s} is not in the msgid", name)
				}
			}
			for name := range want {
				if !got[name] && !(isPlural && name == "count") {
					add(Error, msgid, "placeholder {%s} is missing", name)
				}
			}
		}
	}
	for msgid := range pack.Messages {
		if _, ok := source.Messages[msgid]; !ok {
			add(Warning, msgid, "unused (not in the source)")
		}
	}
	return sortProblems(out)
}

// sortProblems orders by severity, msgid, detail and drops repeats (the
// same placeholder issue in several plural forms is one problem).
func sortProblems(in []Problem) []Problem {
	sort.Slice(in, func(i, j int) bool {
		a, b := in[i], in[j]
		if a.Severity != b.Severity {
			return a.Severity < b.Severity
		}
		if a.Msgid != b.Msgid {
			return a.Msgid < b.Msgid
		}
		return a.Detail < b.Detail
	})
	out := in[:0]
	for i, p := range in {
		if i > 0 && p == in[i-1] {
			continue
		}
		out = append(out, p)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
