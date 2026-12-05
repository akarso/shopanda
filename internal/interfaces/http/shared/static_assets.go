package shared

import (
	"net/http"
	"path"
	"strings"
)

// IsStaticAssetRequest reports whether r is a GET or HEAD for a file the
// binary or the active theme serves as-is: an embedded admin asset
// (/admin/<name>.<ext>, except the index.html shell) or a theme file under
// /static/. One admin page load fetches about twenty such files, so the
// rate limiter skips them instead of spending the per-IP bucket on them.
func IsStaticAssetRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/static/"):
		return path.Ext(p) != ""
	case strings.HasPrefix(p, "/admin/"):
		name := path.Base(p)
		return path.Ext(name) != "" && name != "index.html"
	default:
		return false
	}
}
