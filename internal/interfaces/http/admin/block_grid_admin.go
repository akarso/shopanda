package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxBlockTitleFilterRunes caps the title filter.
const maxBlockTitleFilterRunes = 200

// WithGrid adds the content blocks grid (title search, type, status, sort
// and a total) to List, and batch activate / deactivate (PR-1918f2). List then
// answers {blocks, total, offset, limit} instead of a bare array.
func (h *ContentBlockAdminHandler) WithGrid(grid cms.BlockGridReader, batch *admin.BlockBatch) *ContentBlockAdminHandler {
	if grid == nil || batch == nil {
		panic("ContentBlockAdminHandler: grid and batch must not be nil")
	}
	h.grid, h.batch = grid, batch
	return h
}

// parseBlockGridFilter reads title, type, active and sort.
func parseBlockGridFilter(r *http.Request, offset, limit int) (cms.BlockGridFilter, error) {
	q := r.URL.Query()
	f := cms.BlockGridFilter{Offset: offset, Limit: limit}
	f.Title = strings.TrimSpace(q.Get("title"))
	if utf8.RuneCountInString(f.Title) > maxBlockTitleFilterRunes {
		return f, apperror.Validation(fmt.Sprintf("title must be at most %d characters", maxBlockTitleFilterRunes))
	}
	if v := strings.TrimSpace(q.Get("type")); v != "" {
		if !cms.ValidBlockType(cms.BlockType(v)) {
			return f, apperror.Validation("type must be hero, rich_text or product_carousel")
		}
		f.Type = cms.BlockType(v)
	}
	switch v := strings.TrimSpace(q.Get("active")); v {
	case "":
	case "true", "false":
		active := v == "true"
		f.Active = &active
	default:
		return f, apperror.Validation("active must be true or false")
	}
	sortBy, desc, err := cms.ParseBlockGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader. Audited as before (count).
func (h *ContentBlockAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	f, err := parseBlockGridFilter(r, offset, limit)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	list, err := h.grid.ListBlockGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountBlockGrid(r.Context(), f)
	}
	if err != nil {
		h.audit(r, admin.AuditContentBlockRead, "", nil, err)
		httpshared.JSONError(w, apperror.Internal("content block list failed"))
		return
	}
	out := make([]adminContentBlockResponse, 0, len(list))
	for _, b := range list {
		out = append(out, toAdminContentBlockResponse(b))
	}
	h.audit(r, admin.AuditContentBlockRead, "", map[string]interface{}{"count": len(out), "total": total}, nil)
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"blocks": out,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

type blockBatchRequest struct {
	BlockIDs []string `json:"block_ids"`
	Action   string   `json:"action"`
}

// Batch handles POST /api/v1/admin/content-blocks/batch: {block_ids, action}
// with action activate or deactivate, all or nothing. Refused rows come back in
// error.details.rows.
func (h *ContentBlockAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			h.audit(r, admin.AuditContentBlockBatch, "", details, err)
		}
		if h.batch == nil {
			err := apperror.Internal("content block admin: batch is not configured")
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		var req blockBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.BlockIDs)

		ids, changed, err := h.batch.Apply(r.Context(), req.BlockIDs, admin.BlockBatchAction(req.Action))
		if err != nil {
			var refused *cms.BlockBatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"block_id": row.BlockID, "message": row.Message})
					bad = append(bad, row.BlockID)
				}
				details["refused_block_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		details["block_ids"] = ids
		details["changed_block_ids"] = changed
		audit(nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"changed":   len(ids),
			"block_ids": ids,
		})
	}
}
