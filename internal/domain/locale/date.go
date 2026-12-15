package locale

import (
	"time"

	"golang.org/x/text/language"
)

// isoDate is the layout for a locale with no entry below, and for "en"
// without a region (CLDR's "en" is US, but a store with no country should
// not guess month-first).
const isoDate = "2006-01-02"

// dateByLanguage holds the numeric date layout per language; "en" has its
// own rule in dateLayout. Add a language with its test row.
var dateByLanguage = map[string]string{
	"pl": "02.01.2006",
	"de": "02.01.2006",
}

// monthFirstRegions write English dates month first (CLDR en-US); every
// other English region is day first (en-GB, en-IE, en-150 …).
var monthFirstRegions = map[string]bool{"US": true}

// Date formats t as a calendar date for shoppers: "12/15/2026" (en-US),
// "15/12/2026" (en-GB), "15.12.2026" (pl, de), else ISO "2026-12-15". The
// day is taken in the Formatter's time zone (In), UTC by default. Machine
// dates (APIs, sitemaps) never go through it.
func (f Formatter) Date(t time.Time) string {
	loc := f.loc
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc).Format(dateLayout(f.tag))
}

func dateLayout(tag string) string {
	parsed, err := language.Parse(tag)
	if err != nil || tag == "" {
		return isoDate
	}
	base, _ := parsed.Base()
	if base.String() != "en" {
		if layout, ok := dateByLanguage[base.String()]; ok {
			return layout
		}
		return isoDate
	}
	region, conf := parsed.Region()
	if conf != language.Exact {
		return isoDate
	}
	if monthFirstRegions[region.String()] {
		return "01/02/2006"
	}
	return "02/01/2006"
}
