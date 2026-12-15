package locale

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/text/language"
)

// Regional setting keys (PR-2210). Each is a shop setting that a store can
// override under "store::<id>::<key>".
const (
	ConfigKeyFormat         = "locale.format"
	ConfigKeyTimeZone       = "locale.time_zone"
	ConfigKeyWeightUnit     = "locale.weight_unit"
	ConfigKeyFirstDayOfWeek = "locale.first_day_of_week"

	// LegacyConfigKeyTimeZone is the Phase 21 promotion time zone. Migration
	// 154 copies it to locale.time_zone; it is still read when the new key
	// is unset, until the end of Phase 22.
	LegacyConfigKeyTimeZone = "marketing.promotions.time_zone"

	// DefaultTimeZone applies while no time zone is set.
	DefaultTimeZone = "Europe/Warsaw"
)

// Weight units.
const (
	WeightKg = "kg"
	WeightLb = "lb"
)

// ConfigGetter reads one config value; (nil, nil) on a miss.
type ConfigGetter interface {
	Get(ctx context.Context, key string) (interface{}, error)
}

// StoreRef is the store whose settings are resolved. Language and Country
// give the defaults of the format, weight unit and first day of the week.
type StoreRef struct {
	ID       string
	Language string
	Country  string
}

// Settings are the regional settings of one store.
type Settings struct {
	Format         string // BCP 47 tag, "" only when the store has no valid language
	TimeZone       *time.Location
	WeightUnit     string // WeightKg or WeightLb
	FirstDayOfWeek time.Weekday
}

// ResolveSettings returns the regional settings of a store: the store
// value, then the shop value, then the default from the store country and
// language. A stored value that does not parse is skipped like an unset one
// (the admin refuses to save it).
func ResolveSettings(ctx context.Context, cfg ConfigGetter, st StoreRef) (Settings, error) {
	out := DefaultSettings(st)
	if v, err := ResolveFormat(ctx, cfg, st.ID); err != nil {
		return Settings{}, err
	} else if v != "" {
		out.Format = v
	}
	loc, err := ResolveTimeZone(ctx, cfg, st.ID)
	if err != nil {
		return Settings{}, err
	}
	out.TimeZone = loc
	if v, err := lookup(ctx, cfg, st.ID, ConfigKeyWeightUnit, ParseWeightUnit); err != nil {
		return Settings{}, err
	} else if v != "" {
		out.WeightUnit = v
	}
	if v, err := lookup(ctx, cfg, st.ID, ConfigKeyFirstDayOfWeek, ParseFirstDayOfWeek); err != nil {
		return Settings{}, err
	} else if v != "" {
		out.FirstDayOfWeek = weekdays[v]
	}
	return out, nil
}

// DefaultSettings are the settings of a store with none set: format from
// its language and country, time zone Europe/Warsaw, weight unit and first
// day of the week from its country.
func DefaultSettings(st StoreRef) Settings {
	loc, err := time.LoadLocation(DefaultTimeZone)
	if err != nil {
		loc = time.UTC
	}
	return Settings{
		Format:         Tag(st.Language, st.Country),
		TimeZone:       loc,
		WeightUnit:     defaultWeightUnit(st.Country),
		FirstDayOfWeek: firstDayOfWeek(st.Country),
	}
}

// ResolveFormat returns the format locale set for a store (storeID "" = the
// shop): the store value, then the shop value. "" when neither is set: the
// caller then uses Tag(language, country), where the language may be an
// email's rather than the store's.
func ResolveFormat(ctx context.Context, cfg ConfigGetter, storeID string) (string, error) {
	return lookup(ctx, cfg, storeID, ConfigKeyFormat, ParseFormat)
}

// ResolveTimeZone returns the time zone of a store (storeID "" = the shop):
// store value, shop value, the legacy promotion key, then DefaultTimeZone.
func ResolveTimeZone(ctx context.Context, cfg ConfigGetter, storeID string) (*time.Location, error) {
	name, err := lookup(ctx, cfg, storeID, ConfigKeyTimeZone, parseTimeZoneName)
	if err != nil {
		return nil, err
	}
	if name == "" {
		value, err := cfg.Get(ctx, LegacyConfigKeyTimeZone)
		if err != nil {
			return nil, fmt.Errorf("locale: %s: %w", LegacyConfigKeyTimeZone, err)
		}
		if loc, err := ParseTimeZone(value); err == nil {
			return loc, nil
		}
		name = DefaultTimeZone
	}
	return time.LoadLocation(name)
}

// lookup returns the first value of key that parses to a non-empty string:
// the store's, then the shop's. "" when neither is set.
func lookup(ctx context.Context, cfg ConfigGetter, storeID, key string, parse func(interface{}) (string, error)) (string, error) {
	keys := []string{key}
	if id := strings.TrimSpace(storeID); id != "" {
		keys = []string{"store::" + id + "::" + key, key}
	}
	for _, k := range keys {
		value, err := cfg.Get(ctx, k)
		if err != nil {
			return "", fmt.Errorf("locale: %s: %w", k, err)
		}
		if value == nil {
			continue
		}
		if v, err := parse(value); err == nil && v != "" {
			return v, nil
		}
	}
	return "", nil
}

// ParseTimeZone returns the location of an IANA time zone name. Blank,
// "Local" and unknown names are rejected.
func ParseTimeZone(value interface{}) (*time.Location, error) {
	name, ok := value.(string)
	name = strings.TrimSpace(name)
	if !ok || name == "" || name == "Local" {
		return nil, fmt.Errorf("%s must be a time zone name such as %s", ConfigKeyTimeZone, DefaultTimeZone)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%s: unknown time zone %q", ConfigKeyTimeZone, name)
	}
	return loc, nil
}

func parseTimeZoneName(value interface{}) (string, error) {
	loc, err := ParseTimeZone(value)
	if err != nil {
		return "", err
	}
	return loc.String(), nil
}

// ParseFormat returns the canonical form of a BCP 47 format locale
// (" pl-pl " → "pl-PL"). "" means "from the store language and country".
func ParseFormat(value interface{}) (string, error) {
	s, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a locale such as en-US", ConfigKeyFormat)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	tag, err := language.Parse(s)
	if err != nil {
		return "", fmt.Errorf("%s: %q is not a locale such as en-US", ConfigKeyFormat, s)
	}
	if _, conf := tag.Base(); conf < language.High {
		return "", fmt.Errorf("%s: %q is not a locale such as en-US", ConfigKeyFormat, s)
	}
	return tag.String(), nil
}

// ParseWeightUnit returns "kg" or "lb". "" means "from the store country".
func ParseWeightUnit(value interface{}) (string, error) {
	s, ok := value.(string)
	s = strings.ToLower(strings.TrimSpace(s))
	if !ok || (s != "" && s != WeightKg && s != WeightLb) {
		return "", fmt.Errorf("%s must be kg or lb", ConfigKeyWeightUnit)
	}
	return s, nil
}

// ParseFirstDayOfWeek returns "monday", "sunday" or "saturday". "" means
// "from the store country".
func ParseFirstDayOfWeek(value interface{}) (string, error) {
	s, ok := value.(string)
	s = strings.ToLower(strings.TrimSpace(s))
	if _, known := weekdays[s]; !ok || (s != "" && !known) {
		return "", fmt.Errorf("%s must be monday, sunday or saturday", ConfigKeyFirstDayOfWeek)
	}
	return s, nil
}

var weekdays = map[string]time.Weekday{
	"monday":   time.Monday,
	"sunday":   time.Sunday,
	"saturday": time.Saturday,
}

// defaultWeightUnit is lb in the countries that do not use the metric
// system for everyday weight (US, Liberia, Myanmar), else kg.
func defaultWeightUnit(country string) string {
	switch strings.ToUpper(strings.TrimSpace(country)) {
	case "US", "LR", "MM":
		return WeightLb
	default:
		return WeightKg
	}
}
