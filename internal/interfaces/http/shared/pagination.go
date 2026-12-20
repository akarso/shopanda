package shared

import (
	"net/http"

	"github.com/akarso/shopanda/internal/platform/httpx"
)

// ParsePagination extracts offset and limit query parameters for list endpoints (limit up to 100).
func ParsePagination(r *http.Request) (offset, limit int, err error) {
	return httpx.ParsePagination(r)
}

// ParseLimit extracts the limit query parameter (default 20, max 100).
func ParseLimit(r *http.Request) (limit int, err error) {
	return httpx.ParseLimit(r)
}

// ParseAdminPagination is ParsePagination for admin grid endpoints (limit
// up to 200, PR-2152).
func ParseAdminPagination(r *http.Request) (offset, limit int, err error) {
	return httpx.ParseAdminPagination(r)
}
