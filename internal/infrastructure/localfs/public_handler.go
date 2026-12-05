package localfs

import (
	"net/http"
	"path"
	"strings"

	"github.com/akarso/shopanda/internal/domain/media"
)

// PublicPathPrefix is the root-relative mount for permanent Storage.URL values.
// An absolute base URL (a CDN or another host) returns "" — this process does
// not serve that origin. A prefix of "/" is refused so the handler cannot
// become the site catch-all. ".." in the configured base is refused.
func (s *Storage) PublicPathPrefix() string {
	raw := strings.TrimSpace(s.baseURL)
	if raw == "" || strings.Contains(raw, "://") || strings.Contains(raw, "..") || !strings.HasPrefix(raw, "/") {
		return ""
	}
	p := path.Clean(raw)
	if p == "/" || p == "." || !strings.HasPrefix(p, "/") {
		return ""
	}
	return p
}

// PublicHandler serves GET {PublicPathPrefix}/{key} for non-private objects.
// private/downloads and private/blobs stay on the signed route. Callers must
// mount this handler only at PublicPathPrefix; do not FileServer basePath.
func (s *Storage) PublicHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("path")
		if key == "" {
			prefix := s.PublicPathPrefix()
			if prefix != "" && strings.HasPrefix(r.URL.Path, prefix+"/") {
				key = strings.TrimPrefix(r.URL.Path, prefix+"/")
			}
		}
		key = media.NormalizeStorageKey(key)
		if key == "" || strings.Contains(key, "..") || strings.Contains(key, "\\") || media.IsPrivatePath(key) {
			http.NotFound(w, r)
			return
		}
		f, err := s.Open(key)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// nosniff would otherwise keep a host mime of image/vnd.microsoft.icon
		// or octet-stream. The storefront link type is image/x-icon.
		if strings.EqualFold(path.Ext(st.Name()), ".ico") {
			w.Header().Set("Content-Type", "image/x-icon")
		}
		http.ServeContent(w, r, st.Name(), st.ModTime(), f)
	})
}
