package checkoutmethod

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Settings holds a single scope layer. Nil values and missing fields inherit.
type Settings struct {
	Kind             Kind
	Code             string
	StoreID          string // Empty means global.
	Enabled          *bool
	Title            *string
	SortOrder        *int
	AllowedCountries *[]string // A non-nil empty list allows all sell-to countries.
	MinOrderTotal    *int64
	MaxOrderTotal    *int64
	Fields           map[string]any
	UpdatedAt        time.Time
	Revision         int64
}

func (s *Settings) Normalize() error {
	if err := validateKey(s.Kind, s.Code); err != nil {
		return err
	}
	if s.StoreID == "" && (s.MinOrderTotal != nil || s.MaxOrderTotal != nil) {
		return fmt.Errorf("order total limits require a store")
	}
	if !validOrderLimits(s.MinOrderTotal, s.MaxOrderTotal) {
		return fmt.Errorf("order total limits must be non-negative and the minimum cannot exceed the maximum")
	}
	for key := range s.Fields {
		if !validFieldKey(key) {
			return fmt.Errorf("invalid checkout method field key %q", key)
		}
	}
	normalized := *s
	if s.Title != nil {
		title := strings.TrimSpace(*s.Title)
		if title == "" {
			return fmt.Errorf("checkout method title cannot be blank")
		}
		if utf8.RuneCountInString(title) > 200 {
			return fmt.Errorf("checkout method title exceeds 200 characters")
		}
		normalized.Title = &title
	}
	if s.AllowedCountries != nil {
		countries := make([]string, 0, len(*s.AllowedCountries))
		seen := make(map[string]struct{}, len(*s.AllowedCountries))
		for _, country := range *s.AllowedCountries {
			code := strings.ToUpper(strings.TrimSpace(country))
			if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
				return fmt.Errorf("invalid country code %q", country)
			}
			if code == "UK" {
				code = "GB"
			}
			if _, exists := seen[code]; !exists {
				seen[code] = struct{}{}
				countries = append(countries, code)
			}
		}
		normalized.AllowedCountries = &countries
	}
	*s = normalized
	return nil
}

func reservedField(key string) bool {
	switch key {
	case "enabled", "title", "sort_order", "allowed_countries", "min_order_total", "max_order_total":
		return true
	default:
		return false
	}
}

// validOrderLimits also protects resolution of rows supplied outside the repository.
func validOrderLimits(minimum, maximum *int64) bool {
	return (minimum == nil || *minimum >= 0) &&
		(maximum == nil || *maximum >= 0) &&
		(minimum == nil || maximum == nil || *minimum <= *maximum)
}

func validFieldKey(key string) bool { return ValidCode(key) && !reservedField(key) }

func validateKey(kind Kind, code string) error {
	if !kind.IsValid() {
		return fmt.Errorf("invalid checkout method kind %q", kind)
	}
	if !ValidCode(code) {
		return fmt.Errorf("invalid checkout method code %q", code)
	}
	return nil
}
