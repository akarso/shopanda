package shipping

import (
	"errors"
	"testing"

	"github.com/akarso/shopanda/internal/domain/shared"
)

func tierFor(t *testing.T, id, zoneID string, minG, maxG, price int64, currency string) RateTier {
	t.Helper()
	rt, err := NewRateTier(id, zoneID, minG, maxG, shared.MustNewMoney(price, currency))
	if err != nil {
		t.Fatalf("NewRateTier: %v", err)
	}
	return rt
}

func zoneFor(t *testing.T, id string, countries []string, priority int) Zone {
	t.Helper()
	z, err := NewZone(id, "Zone "+id, countries, priority)
	if err != nil {
		t.Fatalf("NewZone: %v", err)
	}
	return z
}

func tiersMap(m map[string][]RateTier) func(string) ([]RateTier, error) {
	return func(zoneID string) ([]RateTier, error) { return m[zoneID], nil }
}

func TestWeightRate_TierBoundaries(t *testing.T) {
	zones := []Zone{zoneFor(t, "z1", []string{"PL"}, 1)}
	tiers := tiersMap(map[string][]RateTier{"z1": {
		tierFor(t, "light", "z1", 0, 1000, 1200, "PLN"),
		tierFor(t, "heavy", "z1", 1001, 0, 2500, "PLN"),
	}})
	cases := []struct {
		grams int64
		want  string
	}{{0, "light"}, {1000, "light"}, {1001, "heavy"}, {50_000, "heavy"}}
	for _, c := range cases {
		_, tier, err := WeightRate(zones, tiers, "pl", "pln", c.grams)
		if err != nil {
			t.Fatalf("%d g: %v", c.grams, err)
		}
		if tier.ID != c.want {
			t.Errorf("%d g: tier = %s, want %s", c.grams, tier.ID, c.want)
		}
	}
}

func TestWeightRate_GapBetweenTiersIsNoRate(t *testing.T) {
	zones := []Zone{zoneFor(t, "z1", []string{"PL"}, 1)}
	tiers := tiersMap(map[string][]RateTier{"z1": {
		tierFor(t, "a", "z1", 0, 1000, 1200, "PLN"),
		tierFor(t, "b", "z1", 2000, 3000, 2500, "PLN"),
	}})
	if _, _, err := WeightRate(zones, tiers, "PL", "PLN", 1500); !errors.Is(err, ErrNoRate) {
		t.Fatalf("err = %v, want ErrNoRate", err)
	}
	if _, _, err := WeightRate(zones, tiers, "PL", "PLN", 3001); !errors.Is(err, ErrNoRate) {
		t.Fatalf("above last bounded tier: err = %v, want ErrNoRate", err)
	}
}

func TestWeightRate_OverlapPicksHighestMin(t *testing.T) {
	zones := []Zone{zoneFor(t, "z1", []string{"PL"}, 1)}
	tiers := tiersMap(map[string][]RateTier{"z1": {
		tierFor(t, "any", "z1", 0, 0, 3000, "PLN"),
		tierFor(t, "from5", "z1", 5000, 0, 4000, "PLN"),
	}})
	_, tier, err := WeightRate(zones, tiers, "PL", "PLN", 6000)
	if err != nil || tier.ID != "from5" {
		t.Fatalf("tier = %q, err = %v; want from5", tier.ID, err)
	}
}

func TestWeightRate_ZonePriorityAndInactive(t *testing.T) {
	low := zoneFor(t, "low", []string{"PL", "DE"}, 1)
	high := zoneFor(t, "high", []string{"PL"}, 5)
	off := zoneFor(t, "off", []string{"PL"}, 9)
	off.Active = false
	tiers := tiersMap(map[string][]RateTier{
		"low":  {tierFor(t, "l", "low", 0, 0, 1000, "PLN")},
		"high": {tierFor(t, "h", "high", 0, 0, 2000, "PLN")},
		"off":  {tierFor(t, "o", "off", 0, 0, 9000, "PLN")},
	})
	zone, tier, err := WeightRate([]Zone{low, high, off}, tiers, "PL", "PLN", 100)
	if err != nil || zone.ID != "high" || tier.ID != "h" {
		t.Fatalf("zone=%q tier=%q err=%v; want high/h", zone.ID, tier.ID, err)
	}
}

func TestWeightRate_OnlyTiersInOrderCurrency(t *testing.T) {
	zones := []Zone{zoneFor(t, "z1", []string{"PL"}, 1)}
	tiers := tiersMap(map[string][]RateTier{"z1": {
		tierFor(t, "eur", "z1", 0, 0, 500, "EUR"),
		tierFor(t, "pln", "z1", 0, 0, 2000, "PLN"),
	}})
	_, tier, err := WeightRate(zones, tiers, "PL", "PLN", 100)
	if err != nil || tier.ID != "pln" {
		t.Fatalf("tier = %q, err = %v; want pln", tier.ID, err)
	}
	if _, _, err := WeightRate(zones, tiers, "PL", "USD", 100); !errors.Is(err, ErrNoRate) {
		t.Fatalf("USD: err = %v, want ErrNoRate", err)
	}
}

func TestWeightRate_NoRateCases(t *testing.T) {
	zones := []Zone{zoneFor(t, "z1", []string{"PL"}, 1)}
	tiers := tiersMap(map[string][]RateTier{"z1": {tierFor(t, "a", "z1", 0, 0, 1000, "PLN")}})
	cases := map[string]struct {
		country, currency string
		grams             int64
	}{
		"no country":       {"", "PLN", 100},
		"no currency":      {"PL", "", 100},
		"country not sold": {"DE", "PLN", 100},
		"negative weight":  {"PL", "PLN", -1},
	}
	for name, c := range cases {
		if _, _, err := WeightRate(zones, tiers, c.country, c.currency, c.grams); !errors.Is(err, ErrNoRate) {
			t.Errorf("%s: err = %v, want ErrNoRate", name, err)
		}
	}
	empty := tiersMap(map[string][]RateTier{})
	if _, _, err := WeightRate(zones, empty, "PL", "PLN", 100); !errors.Is(err, ErrNoRate) {
		t.Errorf("zone without tiers: err = %v, want ErrNoRate", err)
	}
}

func TestWeightRate_TierLoadErrorIsReturned(t *testing.T) {
	zones := []Zone{zoneFor(t, "z1", []string{"PL"}, 1)}
	boom := errors.New("db down")
	_, _, err := WeightRate(zones, func(string) ([]RateTier, error) { return nil, boom }, "PL", "PLN", 100)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want db error", err)
	}
}

func TestNewRateTier_GramLimits(t *testing.T) {
	price := shared.MustNewMoney(100, "PLN")
	if _, err := NewRateTier("t", "z", 0, maxTierGrams+1, price); err == nil {
		t.Error("max above 1000 t must be refused")
	}
	if _, err := NewRateTier("t", "z", maxTierGrams+1, 0, price); err == nil {
		t.Error("min above 1000 t must be refused")
	}
	rt, err := NewRateTier("t", "z", 1000, 0, price)
	if err != nil || rt.MinGrams != 1000 || rt.MaxGrams != 0 {
		t.Fatalf("got %+v, %v", rt, err)
	}
}
