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
	"github.com/akarso/shopanda/internal/platform/event"
)

// maxPageFilterRunes caps the title and slug filters.
const maxPageFilterRunes = 200

// WithGrid adds the pages grid (title and slug search, status, sort and a
// total) to List, and batch publish / unpublish (PR-1918f).
func (h *PageAdminHandler) WithGrid(grid cms.GridReader, batch *admin.PageBatch) *PageAdminHandler {
	if grid == nil || batch == nil {
		panic("PageAdminHandler: grid and batch must not be nil")
	}
	h.grid, h.batch = grid, batch
	return h
}

// parsePageGridFilter reads title, slug, active and sort.
func parsePageGridFilter(r *http.Request, offset, limit int) (cms.GridFilter, error) {
	q := r.URL.Query()
	f := cms.GridFilter{Offset: offset, Limit: limit}
	f.Title = strings.TrimSpace(q.Get("title"))
	f.Slug = strings.TrimSpace(q.Get("slug"))
	for name, v := range map[string]string{"title": f.Title, "slug": f.Slug} {
		if utf8.RuneCountInString(v) > maxPageFilterRunes {
			return f, apperror.Validation(fmt.Sprintf("%s must be at most %d characters", name, maxPageFilterRunes))
		}
	}
	switch v := strings.TrimSpace(q.Get("active")); v {
	case "":
	case "true", "false":
		active := v == "true"
		f.Active = &active
	default:
		return f, apperror.Validation("active must be true or false")
	}
	sortBy, desc, err := cms.ParseGridSort(strings.TrimSpace(q.Get("sort")))
	if err != nil {
		return f, apperror.Validation(err.Error())
	}
	f.Sort, f.Desc = sortBy, desc
	return f, nil
}

// listGrid serves List with the grid reader. Not audited, as before.
func (h *PageAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	f, err := parsePageGridFilter(r, offset, limit)
	if err != nil {
		httpshared.JSONError(w, err)
		return
	}
	list, err := h.grid.ListPageGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.grid.CountPageGrid(r.Context(), f)
	}
	if err != nil {
		httpshared.JSONError(w, apperror.Internal("page list failed"))
		return
	}
	out := make([]adminPageResponse, 0, len(list))
	for _, p := range list {
		out = append(out, toAdminPageResponse(p))
	}
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"pages":  out,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}

type pageBatchRequest struct {
	PageIDs []string `json:"page_ids"`
	Action  string   `json:"action"`
}

// Batch handles POST /api/v1/admin/pages/batch: {page_ids, action} with
// action publish or unpublish, all or nothing. Refused rows come back in
// error.details.rows. Each page that changed gets cms.page.updated, as a
// single edit does.
func (h *PageAdminHandler) Batch() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		details := map[string]interface{}{}
		audit := func(err error) {
			h.audit(r, admin.AuditPageBatch, "", details, err)
		}
		if h.batch == nil {
			err := apperror.Internal("page admin: batch is not configured")
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		var req pageBatchRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReviewBatchBodyBytes))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			audit(verr)
			httpshared.JSONError(w, verr)
			return
		}
		details["action"] = req.Action
		details["count"] = len(req.PageIDs)

		ids, changed, err := h.batch.Apply(r.Context(), req.PageIDs, admin.PageBatchAction(req.Action))
		if err != nil {
			var refused *cms.BatchRefusedError
			if errors.As(err, &refused) {
				list := make([]interface{}, 0, len(refused.Rows))
				bad := make([]string, 0, len(refused.Rows))
				for _, row := range refused.Rows {
					list = append(list, map[string]interface{}{"page_id": row.PageID, "message": row.Message})
					bad = append(bad, row.PageID)
				}
				details["refused_page_ids"] = bad
				audit(refused)
				httpshared.JSONError(w, apperror.Validation(refused.Error()).WithDetails(map[string]interface{}{"rows": list}))
				return
			}
			audit(err)
			httpshared.JSONError(w, err)
			return
		}
		changedIDs := make([]string, 0, len(changed))
		for _, p := range changed {
			changedIDs = append(changedIDs, p.ID())
		}
		details["page_ids"] = ids
		details["changed_page_ids"] = changedIDs
		audit(nil)
		for _, p := range changed {
			h.publishPageEvent(r, admin.AuditPageUpdate, p.ID(), event.New(cms.EventPageUpdated, "page.admin", cms.PageUpdatedData{
				PageID:        p.ID(),
				Slug:          p.Slug(),
				Title:         p.Title(),
				Active:        p.IsActive(),
				ActiveChanged: true,
			}))
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"changed":  len(ids),
			"page_ids": ids,
		})
	}
}
