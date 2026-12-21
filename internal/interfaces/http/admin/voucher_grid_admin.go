package admin

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	domain "github.com/akarso/shopanda/internal/domain/voucher"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// WithGrid adds the vouchers grid (code and email search, status, sort and
// a total) to List (PR-1918e3). order_id and customer_id still use the
// register list.
func (h *VoucherAdminHandler) WithGrid(grid domain.GridReader) *VoucherAdminHandler {
	if grid == nil {
		panic("VoucherAdminHandler: grid must not be nil")
	}
	h.grid = grid
	return h
}

// voucherGridDTO is a voucher with its buyer's email.
type voucherGridDTO struct {
	voucherDTO
	Email string `json:"email"`
}

// parseVoucherGridFilter reads code, email, status and sort.
func parseVoucherGridFilter(r *http.Request, offset, limit int) (domain.GridFilter, error) {
	q := r.URL.Query()
	f := domain.GridFilter{Offset: offset, Limit: limit}
	f.Code = strings.TrimSpace(q.Get("code"))
	f.Email = strings.TrimSpace(q.Get("email"))
	for name, v := range map[string]string{"code": f.Code, "email": f.Email} {
		if utf8.RuneCountInString(v) > maxOrderFilterRunes {
			return f, apperror.Validation(fmt.Sprintf("%s must be at most %d characters", name, maxOrderFilterRunes))
		}
	}
	if v := strings.TrimSpace(q.Get("status")); v != "" {
		if !domain.IsGridStatus(v) {
			return f, apperror.Validation("status must be issued, partially_redeemed, redeemed or void")
		}
		f.Status = v
	}
	sortBy, desc, err := domain.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader. Not audited, as before.
func (h *VoucherAdminHandler) listGrid(w http.ResponseWriter, r *http.Request) {
	offset, limit, err := httpshared.ParseAdminPagination(r)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	f, err := parseVoucherGridFilter(r, offset, limit)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	list, err := h.grid.ListVoucherGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountVoucherGrid(r.Context(), f)
	}
	if err != nil {
		httpshared.JSONError(w, apperror.Internal("voucher list failed"))
		return
	}
	out := make([]voucherGridDTO, 0, len(list))
	for i := range list {
		out = append(out, voucherGridDTO{voucherDTO: toVoucherDTO(&list[i].Voucher), Email: list[i].Email})
	}
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"vouchers": out,
		"total":    total,
		"offset":   offset,
		"limit":    limit,
	})
}
