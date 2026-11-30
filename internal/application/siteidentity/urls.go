package siteidentity

import (
	"net/url"
	"strings"
)

// isSafePublicURL allows http(s) absolute URLs and root-relative paths only.
// Rejects javascript:, data:, protocol-relative //…, and bare strings.
func isSafePublicURL(raw string) bool {
	u := strings.TrimSpace(raw)
	if u == "" {
		return false
	}
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") {
		return true
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		return true
	default:
		return false
	}
}

// Absolutize joins a root-relative path with publicBase. Absolute http(s)
// URLs are returned unchanged. Root-relative paths with an empty publicBase
// return "" (mail clients cannot resolve /media/... against the shop).
func Absolutize(publicBase, raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" || !isSafePublicURL(u) {
		return ""
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	base := strings.TrimRight(strings.TrimSpace(publicBase), "/")
	if base == "" {
		return ""
	}
	if !strings.HasPrefix(u, "/") {
		return ""
	}
	return base + u
}
