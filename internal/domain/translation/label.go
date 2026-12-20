package translation

import "strings"

// LabelFor picks the text for lang from labels keyed by language (pl,
// pt-BR, …): the exact language, case-insensitive, else its base language
// (pl for pl-PL). Empty texts do not count. Select attribute options
// (PR-1948) and enum extension field options (PR-1957) use it.
func LabelFor(labels map[string]string, lang string) (string, bool) {
	lang = strings.TrimSpace(lang)
	base, _, _ := strings.Cut(lang, "-")
	var baseText string
	for k, v := range labels {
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
