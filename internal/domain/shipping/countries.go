package shipping

import (
	"sort"
	"strings"
)

// ActiveCountryCodes returns the distinct ISO 3166-1 alpha-2 codes on active
// zones, sorted. "UK" is stored as "GB", matching order destination codes.
// Inactive zones do not contribute. These codes are the countries the shop
// sells to.
func ActiveCountryCodes(zones []Zone) []string {
	seen := make(map[string]struct{})
	codes := make([]string, 0)
	for i := range zones {
		z := &zones[i]
		if !z.Active {
			continue
		}
		for _, raw := range z.Countries {
			code := canonicalCountry(raw)
			if code == "" {
				continue
			}
			if _, ok := seen[code]; ok {
				continue
			}
			seen[code] = struct{}{}
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

// SellsTo reports whether an active zone includes the country. The code is
// normalized the same way as ActiveCountryCodes.
func SellsTo(zones []Zone, country string) bool {
	country = canonicalCountry(country)
	if country == "" {
		return false
	}
	for _, code := range ActiveCountryCodes(zones) {
		if code == country {
			return true
		}
	}
	return false
}

func canonicalCountry(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "UK" {
		code = "GB"
	}
	if len(code) != 2 {
		return ""
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return ""
		}
	}
	return code
}
