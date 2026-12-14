package theme

import "strings"

type StorefrontNavLink struct {
	Label string `yaml:"label"`
	URL   string `yaml:"url"`
}

type StorefrontConfig struct {
	SearchAction string              `yaml:"search_action"`
	CartURL      string              `yaml:"cart_url"`
	CartLabel    string              `yaml:"cart_label"`
	Nav          []StorefrontNavLink `yaml:"nav"`
	// Messages maps an English storefront message to the shop's wording
	// (PR-2121). Keys match ignoring case, surrounding spaces and a final
	// full stop.
	Messages map[string]string `yaml:"messages"`
}

// Message returns the theme's wording for text; ok is false when the theme
// has none (or an empty one).
func (c StorefrontConfig) Message(text string) (string, bool) {
	key := messageKey(text)
	if key == "" {
		return "", false
	}
	for k, v := range c.Messages {
		if messageKey(k) == key {
			v = strings.TrimSpace(v)
			return v, v != ""
		}
	}
	return "", false
}

func messageKey(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	return strings.ToLower(strings.TrimSpace(s))
}

// Theme holds metadata loaded from theme.yaml.
type Theme struct {
	Name       string           `yaml:"name"`
	Version    string           `yaml:"version"`
	Parent     string           `yaml:"parent,omitempty"`
	Storefront StorefrontConfig `yaml:"storefront"`
}
