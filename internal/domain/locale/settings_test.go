package locale_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/locale"
)

type settingsConfig struct {
	values map[string]interface{}
	err    error
}

func (c settingsConfig) Get(_ context.Context, key string) (interface{}, error) {
	if c.err != nil {
		return nil, c.err
	}
	return c.values[key], nil
}

func TestResolveSettings_Precedence(t *testing.T) {
	cfg := settingsConfig{values: map[string]interface{}{
		"locale.format":                       "de-DE",
		"locale.time_zone":                    "Europe/Berlin",
		"locale.weight_unit":                  "kg",
		"locale.first_day_of_week":            "monday",
		"store::s1::locale.format":            "en-GB",
		"store::s1::locale.time_zone":         "Europe/London",
		"store::s1::locale.weight_unit":       "lb",
		"store::s1::locale.first_day_of_week": "sunday",
	}}

	store, err := locale.ResolveSettings(context.Background(), cfg, locale.StoreRef{ID: "s1", Language: "pl", Country: "PL"})
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	assertSettings(t, "store value", store, "en-GB", "Europe/London", locale.WeightLb, time.Sunday)

	shop, err := locale.ResolveSettings(context.Background(), cfg, locale.StoreRef{ID: "s2", Language: "pl", Country: "PL"})
	if err != nil {
		t.Fatalf("shop: %v", err)
	}
	assertSettings(t, "shop value", shop, "de-DE", "Europe/Berlin", locale.WeightKg, time.Monday)

	def, err := locale.ResolveSettings(context.Background(), settingsConfig{}, locale.StoreRef{ID: "s2", Language: "pl", Country: "PL"})
	if err != nil {
		t.Fatalf("default: %v", err)
	}
	assertSettings(t, "default", def, "pl-PL", "Europe/Warsaw", locale.WeightKg, time.Monday)
}

func TestResolveSettings_CountryDefaults(t *testing.T) {
	cases := []struct {
		country, lang string
		format        string
		unit          string
		week          time.Weekday
	}{
		{"US", "en", "en-US", locale.WeightLb, time.Sunday},
		{"PL", "pl", "pl-PL", locale.WeightKg, time.Monday},
		{"LR", "en", "en-LR", locale.WeightLb, time.Monday},
		{"MM", "en", "en-MM", locale.WeightLb, time.Sunday},
		{"JP", "ja", "ja-JP", locale.WeightKg, time.Sunday},
		{"AE", "ar", "ar-AE", locale.WeightKg, time.Saturday},
		{"DE", "de", "de-DE", locale.WeightKg, time.Monday},
		{"", "en", "en", locale.WeightKg, time.Monday},
	}
	for _, tc := range cases {
		got, err := locale.ResolveSettings(context.Background(), settingsConfig{}, locale.StoreRef{ID: "s1", Language: tc.lang, Country: tc.country})
		if err != nil {
			t.Fatalf("%s: %v", tc.country, err)
		}
		assertSettings(t, "country "+tc.country, got, tc.format, "Europe/Warsaw", tc.unit, tc.week)
	}
}

func TestResolveSettings_InvalidStoredValuesFallBack(t *testing.T) {
	// The admin refuses these; a value stored another way must not break
	// the storefront, so it is skipped like an unset one.
	cfg := settingsConfig{values: map[string]interface{}{
		"store::s1::locale.format":            "not a tag!",
		"store::s1::locale.time_zone":         "Mars/Base",
		"store::s1::locale.weight_unit":       "stone",
		"store::s1::locale.first_day_of_week": "friday",
		"locale.time_zone":                    "Asia/Tokyo",
		"locale.weight_unit":                  "",
	}}
	got, err := locale.ResolveSettings(context.Background(), cfg, locale.StoreRef{ID: "s1", Language: "en", Country: "US"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	assertSettings(t, "invalid", got, "en-US", "Asia/Tokyo", locale.WeightLb, time.Sunday)
}

func TestResolveSettings_ConfigError(t *testing.T) {
	boom := errors.New("db down")
	if _, err := locale.ResolveSettings(context.Background(), settingsConfig{err: boom}, locale.StoreRef{ID: "s1"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

func TestResolveTimeZone(t *testing.T) {
	cases := []struct {
		name    string
		values  map[string]interface{}
		storeID string
		want    string
	}{
		{"unset", nil, "s1", "Europe/Warsaw"},
		{"legacy promotion key", map[string]interface{}{"marketing.promotions.time_zone": "America/New_York"}, "s1", "America/New_York"},
		{"shop wins over legacy", map[string]interface{}{"locale.time_zone": "Asia/Tokyo", "marketing.promotions.time_zone": "America/New_York"}, "s1", "Asia/Tokyo"},
		{"store wins", map[string]interface{}{"store::s1::locale.time_zone": " Europe/London ", "locale.time_zone": "Asia/Tokyo"}, "s1", "Europe/London"},
		{"no store", map[string]interface{}{"store::s1::locale.time_zone": "Europe/London", "locale.time_zone": "Asia/Tokyo"}, "", "Asia/Tokyo"},
		{"other store", map[string]interface{}{"store::s1::locale.time_zone": "Europe/London"}, "s2", "Europe/Warsaw"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := locale.ResolveTimeZone(context.Background(), settingsConfig{values: tc.values}, tc.storeID)
			if err != nil {
				t.Fatalf("zone: %v", err)
			}
			if loc.String() != tc.want {
				t.Fatalf("zone = %s, want %s", loc, tc.want)
			}
		})
	}
}

func TestParseSettingValues(t *testing.T) {
	for _, ok := range []string{"Europe/Warsaw", "UTC", " America/New_York "} {
		if _, err := locale.ParseTimeZone(ok); err != nil {
			t.Errorf("zone %q: unexpected error %v", ok, err)
		}
	}
	for _, bad := range []interface{}{"", "Local", "Mars/Base", "+02:00", float64(2)} {
		if _, err := locale.ParseTimeZone(bad); err == nil {
			t.Errorf("zone %v: want error", bad)
		}
	}
	formats := map[string]string{"en-US": "en-US", " pl-pl ": "pl-PL", "de": "de", "": ""}
	for in, want := range formats {
		got, err := locale.ParseFormat(in)
		if err != nil || got != want {
			t.Errorf("format %q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []interface{}{"not a tag!", "e", "en_US_x", true} {
		if _, err := locale.ParseFormat(bad); err == nil {
			t.Errorf("format %v: want error", bad)
		}
	}
	units := map[string]string{"kg": "kg", " LB ": "lb", "": ""}
	for in, want := range units {
		got, err := locale.ParseWeightUnit(in)
		if err != nil || got != want {
			t.Errorf("unit %q = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := locale.ParseWeightUnit("oz"); err == nil {
		t.Error("unit oz: want error")
	}
	days := map[string]string{"monday": "monday", " Sunday ": "sunday", "saturday": "saturday", "": ""}
	for in, want := range days {
		got, err := locale.ParseFirstDayOfWeek(in)
		if err != nil || got != want {
			t.Errorf("day %q = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := locale.ParseFirstDayOfWeek("friday"); err == nil {
		t.Error("day friday: want error")
	}
}

func assertSettings(t *testing.T, name string, got locale.Settings, format, zone, unit string, week time.Weekday) {
	t.Helper()
	if got.Format != format {
		t.Errorf("%s: format = %q, want %q", name, got.Format, format)
	}
	if got.TimeZone == nil || got.TimeZone.String() != zone {
		t.Errorf("%s: time zone = %v, want %s", name, got.TimeZone, zone)
	}
	if got.WeightUnit != unit {
		t.Errorf("%s: weight unit = %q, want %q", name, got.WeightUnit, unit)
	}
	if got.FirstDayOfWeek != week {
		t.Errorf("%s: first day = %s, want %s", name, got.FirstDayOfWeek, week)
	}
}

func TestResolveFormat(t *testing.T) {
	cfg := settingsConfig{values: map[string]interface{}{
		"locale.format":            "de-DE",
		"store::s1::locale.format": "en-GB",
		"store::s3::locale.format": "",
	}}
	cases := map[string]string{"s1": "en-GB", "s2": "de-DE", "s3": "de-DE", "": "de-DE"}
	for id, want := range cases {
		got, err := locale.ResolveFormat(context.Background(), cfg, id)
		if err != nil || got != want {
			t.Errorf("store %q = %q, %v; want %q", id, got, err, want)
		}
	}
	got, err := locale.ResolveFormat(context.Background(), settingsConfig{}, "s1")
	if err != nil || got != "" {
		t.Errorf("unset = %q, %v; want \"\" (caller uses language + country)", got, err)
	}
}
