package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/promotion"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxCouponCodeFilterRunes caps the code filter (codes are at most 50).
const maxCouponCodeFilterRunes = 50

// WithGrid adds the coupons grid (code search, active filter, sort and a
// total) to List, and batch activate / deactivate / delete (PR-1918e2).
func (h *CouponAdminHandler) WithGrid(grid promotion.CouponGridReader, batch *admin.CouponBatch) *CouponAdminHandler {
	if grid == nil || batch == nil {
		panic("CouponAdminHandler: grid and batch must not be nil")
	}
	h.grid, h.batch = grid, batch
	return h
}

// parseCouponGridFilter reads code, active and sort.
func parseCouponGridFilter(r *http.Request, offset, limit int) (promotion.CouponGridFilter, error) {
	q := r.URL.Query()
	f := promotion.CouponGridFilter{Offset: offset, Limit: limit}
	f.Code = strings.TrimSpace(q.Get("code"))
	if utf8.RuneCountInString(f.Code) > maxCouponCodeFilterRunes {
		return f, apperror.Validation(fmt.Sprintf("code must be at most %d characters", maxCouponCodeFilterRunes))
	}
	switch v := strings.TrimSpace(q.Get("active")); v {
	case "":
	case "true", "false":
		active := v == "true"
		f.Active = &active
	default:
		return f, apperror.Validation("active must be true or false")
	}
	sortBy, desc, err := promotion.ParseCouponGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader.
func (h *CouponAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	f, err := parseCouponGridFilter(r, offset, limit)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	list, err := h.grid.ListCouponGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountCouponGrid(r.Context(), f)
	}
	if err != nil {
		httpshared.JSONError(w, apperror.Internal("coupon list failed"))
		return
	}
	out := make([]adminCouponResponse, 0, len(list))
	for i := range list {
		out = append(out, h.toResponse(&list[i].Coupon, map[string]string{list[i].PromotionID: list[i].PromotionName}))
	}
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"coupons": out,
		"total":   total,
		"offset":  offset,
		"limit":   limit,
	})
}

type couponBatchRequest struct {
	CouponIDs []string `json:"coupon_ids"`
	Action    string   `json:"action"`
}

// Batch handles POST /api/v1/admin/coupons/batch: {coupon_ids, action}
// with action activate, deactivate or delete, all or nothing. Refused rows
// come back in error.details.rows.
func (h *CouponAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			h.audit(r, admin.AuditCouponBatch, "", details, err)
		}
		if h.batch == nil {
			err := apperror.Internal("coupon admin: batch is not configured")
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		var req couponBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.CouponIDs)

		ids, codes, err := h.batch.Apply(r.Context(), req.CouponIDs, admin.CouponBatchAction(req.Action))
		if err != nil {
			var refused *promotion.CouponBatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"coupon_id": row.CouponID, "message": row.Message})
					bad = append(bad, row.CouponID)
				}
				details["refused_coupon_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		details["coupon_ids"] = ids
		details["codes"] = codes
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"changed":    len(ids),
			"coupon_ids": ids,
		})
	}
}
