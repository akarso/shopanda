package notification

import "github.com/akarso/shopanda/internal/domain/locale"

// emailStore is the default store an email is branded with. Orders do not
// record a store, so order emails use it too.
type emailStore struct {
	ID       string
	Name     string
	Language string
	Country  string
}

// formatter formats email money and dates for lang (the order or display
// language) and the store country: "pl" + "PL" → "28,29 zł" (PR-2201),
// "15.12.2026" (PR-2203).
func (st emailStore) formatter(lang string) locale.Formatter {
	return locale.New(locale.Tag(lang, st.Country))
}
