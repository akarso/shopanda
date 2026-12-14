package shipping

import (
	"errors"
	"strings"
)

// ErrNoRate means a shipping method does not apply to this cart: no zone for the
// country, no tier for the weight or currency, or an unknown weight (PR-2011).
// Checkout treats it as "method unavailable", not as a system failure.
var ErrNoRate = errors.New("shipping: no rate for this cart")

// WeightRate picks the zone for country and, among tiers priced in currency, the
// tier whose band holds grams. The zone is the highest-priority active zone that
// lists the country. A tier matches when MinGrams <= grams and (MaxGrams == 0 or
// grams <= MaxGrams); when several match, the highest MinGrams wins. tiersFor
// loads the tiers of the chosen zone. Returns ErrNoRate when nothing applies.
func WeightRate(zones []Zone, tiersFor func(zoneID string) ([]RateTier, error), country, currency string, grams int64) (Zone, RateTier, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if country == "" || currency == "" || grams < 0 {
		return Zone{}, RateTier{}, ErrNoRate
	}
	zone := resolveZone(zones, country)
	if zone == nil {
		return Zone{}, RateTier{}, ErrNoRate
	}
	tiers, err := tiersFor(zone.ID)
	if err != nil {
		return Zone{}, RateTier{}, err
	}
	tier := matchTier(tiers, currency, grams)
	if tier == nil {
		return Zone{}, RateTier{}, ErrNoRate
	}
	return *zone, *tier, nil
}

// resolveZone finds the highest-priority active zone whose countries include
// the given country code. Returns nil when no zone matches.
func resolveZone(zones []Zone, country string) *Zone {
	var best *Zone
	for i := range zones {
		z := &zones[i]
		if !z.Active || !zoneContainsCountry(z, country) {
			continue
		}
		if best == nil || z.Priority > best.Priority {
			best = z
		}
	}
	return best
}

func zoneContainsCountry(z *Zone, country string) bool {
	for _, c := range z.Countries {
		if c == country {
			return true
		}
	}
	return false
}

func matchTier(tiers []RateTier, currency string, grams int64) *RateTier {
	var best *RateTier
	for i := range tiers {
		t := &tiers[i]
		if !strings.EqualFold(t.Price.Currency(), currency) || grams < t.MinGrams {
			continue
		}
		if t.MaxGrams > 0 && grams > t.MaxGrams {
			continue
		}
		if best == nil || t.MinGrams > best.MinGrams {
			best = t
		}
	}
	return best
}
