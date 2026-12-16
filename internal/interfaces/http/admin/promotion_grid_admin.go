package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/promotion"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxPromotionNameFilterRunes caps the name filter.
const maxPromotionNameFilterRunes = 200

// WithGrid adds the promotions grid (name search, active and window
// filters, sort and a total) to List, and batch activate / deactivate
// (PR-1918e).
func (h *PromotionAdminHandler) WithGrid(grid promotion.GridReader, batch *admin.PromotionBatch) *PromotionAdminHandler {
	if grid == nil || batch == nil {
		panic("PromotionAdminHandler: grid and batch must not be nil")
	}
	h.grid, h.batch = grid, batch
	return h
}

// parsePromotionGridFilter reads name, active, window and sort.
func parsePromotionGridFilter(r *http.Request, now time.Time, offset, limit int) (promotion.GridFilter, error) {
	q := r.URL.Query()
	f := promotion.GridFilter{Now: now, Offset: offset, Limit: limit}
	f.Name = strings.TrimSpace(q.Get("name"))
	if utf8.RuneCountInString(f.Name) > maxPromotionNameFilterRunes {
		return f, apperror.Validation(fmt.Sprintf("name must be at most %d characters", maxPromotionNameFilterRunes))
	}
	switch v := strings.TrimSpace(q.Get("active")); v {
	case "":
	case "true", "false":
		active := v == "true"
		f.Active = &active
	default:
		return f, apperror.Validation("active must be true or false")
	}
	if v := strings.TrimSpace(q.Get("window")); v != "" {
		if !promotion.Window(v).IsValid() {
			return f, apperror.Validation("window must be current, scheduled or expired")
		}
		f.Window = promotion.Window(v)
	}
	sortBy, desc, err := promotion.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader.
func (h *PromotionAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, loc *time.Location, offset, limit int) {
	f, err := parsePromotionGridFilter(r, h.now().UTC(), offset, limit)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	list, err := h.grid.ListPromotionGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountPromotionGrid(r.Context(), f)
	}
	if err != nil {
		httpshared.JSONError(w, apperror.Internal("promotion list failed"))
		return
	}
	out := make([]adminPromotionResponse, 0, len(list))
	for i := range list {
		resp, err := h.toResponse(&list[i], loc)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		out = append(out, resp)
	}
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"promotions": out,
		"total":      total,
		"offset":     offset,
		"limit":      limit,
	})
}

type promotionBatchRequest struct {
	PromotionIDs []string `json:"promotion_ids"`
	Action       string   `json:"action"`
}

// Batch handles POST /api/v1/admin/promotions/batch: {promotion_ids,
// action} with action activate or deactivate, all or nothing. Refused rows
// come back in error.details.rows.
func (h *PromotionAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			h.audit(r, admin.AuditPromotionBatch, "", details, err)
		}
		if h.batch == nil {
			err := apperror.Internal("promotion admin: batch is not configured")
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		var req promotionBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.PromotionIDs)

		ids, err := h.batch.Apply(r.Context(), req.PromotionIDs, admin.PromotionBatchAction(req.Action))
		if err != nil {
			var refused *promotion.BatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"promotion_id": row.PromotionID, "message": row.Message})
					bad = append(bad, row.PromotionID)
				}
				details["refused_promotion_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		details["promotion_ids"] = ids
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"changed":       len(ids),
			"promotion_ids": ids,
		})
	}
}
