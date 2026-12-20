package httpx

import (
	"net/http"
	"strconv"

	"github.com/akarso/shopanda/internal/platform/apperror"
)

const (
	defaultPaginationLimit = 20
	maxPaginationLimit     = 100
	// MaxAdminPaginationLimit is the largest page an admin grid asks for
	// (Per page 20, 50, 100 or 200, PR-2152). Public and plugin lists keep
	// maxPaginationLimit.
	MaxAdminPaginationLimit = 200
)

// ParseLimit extracts the limit query parameter for list endpoints
// (default 20; larger values are cut to 100).
func ParseLimit(r *http.Request) (limit int, err error) {
	return parseLimit(r, maxPaginationLimit)
}

// ParsePagination extracts offset and limit query parameters for list endpoints.
func ParsePagination(r *http.Request) (offset, limit int, err error) {
	return parsePagination(r, maxPaginationLimit)
}

// ParseAdminPagination is ParsePagination for admin grid endpoints: the
// limit may be up to MaxAdminPaginationLimit.
func ParseAdminPagination(r *http.Request) (offset, limit int, err error) {
	return parsePagination(r, MaxAdminPaginationLimit)
}

func parseLimit(r *http.Request, max int) (limit int, err error) {
	limit = defaultPaginationLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 1 {
			return 0, apperror.Validation("limit must be a positive integer")
		}
		if n > max {
			n = max
		}
		limit = n
	}
	return limit, nil
}

func parsePagination(r *http.Request, max int) (offset, limit int, err error) {
	offset = 0
	if v := r.URL.Query().Get("offset"); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 0 {
			return 0, 0, apperror.Validation("offset must be a non-negative integer")
		}
		offset = n
	}
	limit, err = parseLimit(r, max)
	if err != nil {
		return 0, 0, err
	}
	return offset, limit, nil
}
