package locale

import (
	"strings"
	"time"
)

// firstDayOfWeek returns the first day of the week of a country, from CLDR
// 45 supplemental weekData (firstDay). x/text does not expose weekData.
// The few Friday-first regions (MV) get Monday: the setting offers only
// Monday, Sunday and Saturday.
func firstDayOfWeek(country string) time.Weekday {
	c := strings.ToUpper(strings.TrimSpace(country))
	if _, ok := sundayFirst[c]; ok {
		return time.Sunday
	}
	if _, ok := saturdayFirst[c]; ok {
		return time.Saturday
	}
	return time.Monday
}

var sundayFirst = regionSet("AG AS BD BR BS BT BW BZ CA CN CO DM DO ET GT GU HK HN ID IL IN JM JP KE KH KR LA MH MM MO MT MX MZ NI NP PA PE PH PK PR PT PY SA SG SV TH TT TW UM US VE VI WS YE ZA ZW")

var saturdayFirst = regionSet("AE AF BH DJ DZ EG IQ IR JO KW LY OM QA SD SY")

func regionSet(list string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, c := range strings.Fields(list) {
		out[c] = struct{}{}
	}
	return out
}
