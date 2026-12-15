package notification

import (
	"context"
	"time"

	"github.com/akarso/shopanda/internal/domain/locale"
)

// emailStore is the default store an email is branded with. Orders do not
// record a store, so order emails use it too.
type emailStore struct {
	ID       string
	Name     string
	Language string
	Country  string
	// Format is the store's locale.format setting; "" = from the email
	// language and the store country (PR-2211).
	Format string
	// TimeZone takes calendar days; nil = UTC (no config wired).
	TimeZone *time.Location
}

// formatter formats email money and dates for lang (the order or display
// language) and the store country: "pl" + "PL" → "28,29 zł" (PR-2201),
// "15.12.2026" (PR-2203). A format locale setting wins over lang, and days
// are taken in the store time zone (PR-2211).
func (st emailStore) formatter(lang string) locale.Formatter {
	tag := st.Format
	if tag == "" {
		tag = locale.Tag(lang, st.Country)
	}
	return locale.New(tag).In(st.TimeZone)
}

// withRegional fills Format and TimeZone from the regional settings. A
// config error is logged; the email then uses the language and country and
// the default time zone.
func (s *Service) withRegional(ctx context.Context, st emailStore) emailStore {
	if s.config == nil {
		return st
	}
	format, err := locale.ResolveFormat(ctx, s.config, st.ID)
	if err == nil {
		st.Format = format
		st.TimeZone, err = locale.ResolveTimeZone(ctx, s.config, st.ID)
	}
	if err != nil {
		s.log.Warn("notification: regional settings lookup failed", map[string]interface{}{
			"store_id": st.ID,
			"error":    err.Error(),
		})
		st.Format = ""
		st.TimeZone = locale.DefaultSettings(locale.StoreRef{}).TimeZone
	}
	return st
}
