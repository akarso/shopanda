package checkoutmethod

import (
	"fmt"
	"strings"
	"time"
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
}

func (s *Settings) Normalize() error {
	if !s.Kind.IsValid() {
		return fmt.Errorf("invalid checkout method kind %q", s.Kind)
	}
	if !ValidCode(s.Code) {
		return fmt.Errorf("invalid checkout method code %q", s.Code)
	}
	if s.MinOrderTotal != nil && *s.MinOrderTotal < 0 {
		return fmt.Errorf("minimum order total must be non-negative")
	}
	if s.MaxOrderTotal != nil && *s.MaxOrderTotal < 0 {
		return fmt.Errorf("maximum order total must be non-negative")
	}
	if s.MinOrderTotal != nil && s.MaxOrderTotal != nil && *s.MinOrderTotal > *s.MaxOrderTotal {
		return fmt.Errorf("minimum order total exceeds maximum")
	}
	for key := range s.Fields {
		if reservedField(key) {
			return fmt.Errorf("reserved checkout method field %q", key)
		}
	}
	normalized := *s
	if s.Title != nil {
		title := strings.TrimSpace(*s.Title)
		if title == "" {
			return fmt.Errorf("checkout method title cannot be blank")
		}
		normalized.Title = &title
	}
	if s.AllowedCountries != nil {
		countries := make([]string, len(*s.AllowedCountries))
		for i, country := range *s.AllowedCountries {
			code := strings.ToUpper(strings.TrimSpace(country))
			if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
				return fmt.Errorf("invalid country code %q", country)
			}
			if code == "UK" {
				code = "GB"
			}
			countries[i] = code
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
