package pricing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appPricing "github.com/akarso/shopanda/internal/application/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
)

type zoneConfig struct {
	values map[string]interface{}
	err    error
}

func (c zoneConfig) Get(_ context.Context, key string) (interface{}, error) {
	return c.values[key], c.err
}

func TestPromotionTimeZone(t *testing.T) {
	cases := []struct {
		name  string
		value interface{}
		want  string
	}{
		{"unset", nil, "Europe/Warsaw"},
		{"blank", "  ", "Europe/Warsaw"},
		{"set", "America/New_York", "America/New_York"},
		{"set with spaces", " Asia/Tokyo ", "Asia/Tokyo"},
		{"unknown stored zone", "Mars/Base", "Europe/Warsaw"},
		{"not a string", float64(2), "Europe/Warsaw"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := zoneConfig{values: map[string]interface{}{appPricing.ConfigKeyPromotionTimeZone: tc.value}}
			loc, err := appPricing.PromotionTimeZone(cfg)(context.Background())
			if err != nil {
				t.Fatalf("zone: %v", err)
			}
			if loc.String() != tc.want {
				t.Fatalf("zone = %s, want %s", loc, tc.want)
			}
		})
	}

	boom := errors.New("db down")
	if _, err := appPricing.PromotionTimeZone(zoneConfig{err: boom})(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("config error = %v, want %v", err, boom)
	}
}

func TestParsePromotionTimeZone(t *testing.T) {
	for _, ok := range []string{"Europe/Warsaw", "UTC", " America/New_York "} {
		if _, err := appPricing.ParsePromotionTimeZone(ok); err != nil {
			t.Errorf("%q: unexpected error %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Local", "Mars/Base", "+02:00"} {
		if _, err := appPricing.ParsePromotionTimeZone(bad); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}

// nowWindow is a time_of_day condition true for the next half hour around
// now in loc. In a zone 14 hours from UTC it is never true in UTC.
func nowWindow(loc *time.Location) map[string]interface{} {
	now := time.Now().In(loc)
	return tree(leaf("time_of_day", "between", []string{
		now.Add(-30 * time.Minute).Format("15:04"),
		now.Add(30 * time.Minute).Format("15:04"),
	}))
}

func fixedZone(loc *time.Location) appPricing.TimeZoneFunc {
	return func(context.Context) (*time.Location, error) { return loc, nil }
}

func TestCartPromotionStep_TimeConditionUsesShopTimeZone(t *testing.T) {
	kiritimati := time.FixedZone("UTC+14", 14*3600)
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("tz1", "Happy hour", true, false, nowWindow(kiritimati),
			map[string]interface{}{"type": "percentage", "percentage": 10}),
	}}

	step := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil).WithTimeZone(fixedZone(kiritimati))
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 1000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Adjustments) != 1 {
		t.Fatalf("shop zone: want one discount, got %+v", pctx.Adjustments)
	}

	utc := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil)
	pctx = makePricingCtx(t, "USD", makeItem(t, "v1", 1, 1000, "USD"))
	if err := utc.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Adjustments) != 0 {
		t.Fatalf("UTC: want no discount, got %+v", pctx.Adjustments)
	}
}

func TestCatalogPromotionStep_TimeConditionUsesShopTimeZone(t *testing.T) {
	kiritimati := time.FixedZone("UTC+14", 14*3600)
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makePromo("tz2", "Happy hour", true, false, nowWindow(kiritimati),
			map[string]interface{}{"type": "percentage", "percentage": 10}),
	}}

	step := appPricing.NewCatalogPromotionStep(promos, &stubCouponRepo{}, nil).WithTimeZone(fixedZone(kiritimati))
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 1000, "USD"))
	if err := step.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Items[0].Adjustments) != 1 {
		t.Fatalf("shop zone: want one discount, got %+v", pctx.Items[0].Adjustments)
	}

	utc := appPricing.NewCatalogPromotionStep(promos, &stubCouponRepo{}, nil)
	pctx = makePricingCtx(t, "USD", makeItem(t, "v1", 1, 1000, "USD"))
	if err := utc.Apply(context.Background(), pctx); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(pctx.Items[0].Adjustments) != 0 {
		t.Fatalf("UTC: want no discount, got %+v", pctx.Items[0].Adjustments)
	}
}

func TestCartPromotionStep_TimeZoneErrorFailsPricing(t *testing.T) {
	promos := &stubPromotionRepo{promos: []promotion.Promotion{
		makeCartPromo("tz3", "Any", true, false, tree(),
			map[string]interface{}{"type": "percentage", "percentage": 10}),
	}}
	boom := errors.New("db down")
	step := appPricing.NewCartPromotionStep(promos, &stubCouponRepo{}, nil).
		WithTimeZone(func(context.Context) (*time.Location, error) { return nil, boom })
	pctx := makePricingCtx(t, "USD", makeItem(t, "v1", 1, 1000, "USD"))
	if err := step.Apply(context.Background(), pctx); !errors.Is(err, boom) {
		t.Fatalf("apply error = %v, want %v", err, boom)
	}
}
