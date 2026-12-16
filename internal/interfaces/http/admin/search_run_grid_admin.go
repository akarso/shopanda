package admin

import (
	"net/http"
	"strings"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	domainsearch "github.com/akarso/shopanda/internal/domain/search"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// WithGrid makes List serve the run history grid (PR-1918g2): id (part of
// the run id), scope, status, sort and a total.
func (h *SearchAdminHandler) WithGrid(reader domainsearch.RunGridReader) *SearchAdminHandler {
	if reader == nil {
		panic("SearchAdminHandler: run grid reader must not be nil")
	}
	h.runGrid = reader
	return h
}

// listGrid serves GET /api/v1/admin/search/reindex with the grid wired:
// id (lower-case hex and dashes, case ignored), scope (all or products),
// status (processing, completed or failed), sort (started_at, finished_at,
// status; - for descending; default newest first). Answers {runs, total,
// offset, limit}.
func (h *SearchAdminHandler) listGrid(w http.ResponseWriter, r *http.Request, offset, limit int) {
	q := r.URL.Query()
	f := domainsearch.RunGridFilter{
		ID:     strings.ToLower(strings.TrimSpace(q.Get("id"))),
		Scope:  strings.TrimSpace(q.Get("scope")),
		Status: domainsearch.RunStatus(strings.TrimSpace(q.Get("status"))),
		Limit:  limit,
		Offset: offset,
	}
	if !validJobIDFilter(f.ID) {
		httpshared.JSONError(w, apperror.Validation("id may hold only 0-9, a-f and - (at most 36 characters)"))
		return
	}
	if f.Scope != "" && !domainsearch.ValidRunScope(f.Scope) {
		httpshared.JSONError(w, apperror.Validation("scope must be all or products"))
		return
	}
	if f.Status != "" && !domainsearch.ValidRunStatus(f.Status) {
		httpshared.JSONError(w, apperror.Validation("status must be processing, completed or failed"))
		return
	}
	sortRaw := strings.TrimSpace(q.Get("sort"))
	if sortRaw != "" {
		sortBy, desc, err := domainsearch.ParseRunGridSort(sortRaw)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		f.Sort, f.Desc = sortBy, desc
	}
	details := map[string]interface{}{"id": f.ID, "scope": f.Scope, "status": string(f.Status), "sort": sortRaw}
	runs, err := h.runGrid.ListRunGrid(r.Context(), f)
	var total int
	if err == nil {
		total, err = h.runGrid.CountRunGrid(r.Context(), f)
	}
	if err != nil {
		h.audit(r.Context(), r, adminapp.AuditSearchReindexList, "", details, err)
		httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "list reindex runs failed", err))
		return
	}
	details["count"], details["total"] = len(runs), total
	h.audit(r.Context(), r, adminapp.AuditSearchReindexList, "", details, nil)
	httpshared.JSON(w, http.StatusOK, map[string]interface{}{
		"runs":   toReindexRunListResponse(runs),
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}
