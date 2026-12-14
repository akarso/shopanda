package pricing

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	// ConfigKeyPromotionTimeZone is the shop time zone (IANA name) of the
	// date, weekday and time of day promotion conditions.
	ConfigKeyPromotionTimeZone = "marketing.promotions.time_zone"
	// DefaultPromotionTimeZone applies while the setting is unset.
	DefaultPromotionTimeZone = "Europe/Warsaw"
)

// TimeZoneFunc returns the shop time zone of promotion conditions.
type TimeZoneFunc func(ctx context.Context) (*time.Location, error)

// ConfigGetter reads one shop setting.
type ConfigGetter interface {
	Get(ctx context.Context, key string) (interface{}, error)
}

// ParsePromotionTimeZone returns the location of an IANA time zone name.
// Blank, "Local" and unknown names are rejected.
func ParsePromotionTimeZone(value interface{}) (*time.Location, error) {
	name, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("%s must be a time zone name such as %s", ConfigKeyPromotionTimeZone, DefaultPromotionTimeZone)
	}
	name = strings.TrimSpace(name)
	if name == "" || name == "Local" {
		return nil, fmt.Errorf("%s must be a time zone name such as %s", ConfigKeyPromotionTimeZone, DefaultPromotionTimeZone)
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%s: unknown time zone %q", ConfigKeyPromotionTimeZone, name)
	}
	return loc, nil
}

// PromotionTimeZone reads the shop time zone from config. An unset or
// invalid stored value falls back to DefaultPromotionTimeZone; the admin
// refuses to save an invalid one.
func PromotionTimeZone(config ConfigGetter) TimeZoneFunc {
	return func(ctx context.Context) (*time.Location, error) {
		value, err := config.Get(ctx, ConfigKeyPromotionTimeZone)
		if err != nil {
			return nil, fmt.Errorf("promotion time zone: %w", err)
		}
		if loc, err := ParsePromotionTimeZone(value); err == nil {
			return loc, nil
		}
		return time.LoadLocation(DefaultPromotionTimeZone)
	}
}

func (f TimeZoneFunc) location(ctx context.Context) (*time.Location, error) {
	if f == nil {
		return time.UTC, nil
	}
	return f(ctx)
}
