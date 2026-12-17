package admin

import (
	"net/http"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	domainadmin "github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// maxAuditFacets bounds each select's values.
const maxAuditFacets = 500

// WithGrid serves the audit log grid (PR-1918i): the list answers a total,
// the admins' names, the shop time zone (date filters are days there) and
// the retention, and Facets lists the select values. config holds
// audit.retention_days and the shop time zone.
func (h *AuditLogAdminHandler) WithGrid(reader domainadmin.AuditLogGridReader, config domainadmin.ConfigGetter) *AuditLogAdminHandler {
	if reader == nil || config == nil {
		panic("http: audit log grid reader and config must not be nil")
	}
	h.grid, h.config = reader, config
	return h
}

// timeZone is the shop time zone of date filters; UTC without the grid.
func (h *AuditLogAdminHandler) timeZone(r *http.Request) (*time.Location, error) {
	if h.config == nil {
		return time.UTC, nil
	}
	return locale.ResolveTimeZone(r.Context(), h.config, "")
}

// auditGridPage is what the grid adds to a page of entries.
type auditGridPage struct {
	total         int
	names         map[string]domainadmin.AdminName
	resources     map[domainadmin.ResourceRef]string
	retentionDays int
}

// gridPage reads the total, the names of the page's admins and the
// retention. A retention value that does not parse is shown as none
// (RetentionDays gives 0 with its error; the retention job reports it).
func (h *AuditLogAdminHandler) gridPage(r *http.Request, filter domainadmin.AuditLogFilter, entries []domainadmin.AuditLogRecord) (auditGridPage, error) {
	var page auditGridPage
	if h.grid == nil {
		return page, nil
	}
	total, err := h.grid.CountAuditLog(r.Context(), filter)
	if err != nil {
		return page, err
	}
	seen := map[string]bool{}
	seenRef := map[domainadmin.ResourceRef]bool{}
	var ids []string
	var refs []domainadmin.ResourceRef
	for _, e := range entries {
		if !seen[e.AdminID] {
			seen[e.AdminID] = true
			ids = append(ids, e.AdminID)
		}
		ref := domainadmin.ResourceRef{Type: e.ResourceType, ID: e.ResourceID}
		if ref.ID != "" && !seenRef[ref] {
			seenRef[ref] = true
			refs = append(refs, ref)
		}
	}
	names, err := h.grid.AdminNames(r.Context(), ids)
	if err != nil {
		return page, err
	}
	resources, err := h.grid.ResourceNames(r.Context(), refs)
	if err != nil {
		return page, err
	}
	days, _ := domainadmin.RetentionDays(r.Context(), h.config)
	return auditGridPage{total: total, names: names, resources: resources, retentionDays: days}, nil
}

// auditListDetails is the audit of a list read: paging and the filters
// used. The admin filter can hold an email or a name, so only whether it
// was used is kept (the PR-1918c2 rule).
func auditListDetails(r *http.Request, offset, limit, count int) map[string]interface{} {
	q := r.URL.Query()
	d := map[string]interface{}{"offset": offset, "limit": limit, "count": count, "admin_filter": strings.TrimSpace(q.Get("admin")) != ""}
	for _, k := range []string{"action", "action_search", "resource_type", "resource_id", "resource", "result", "exclude_reads", "sort", "from", "to"} {
		if v := q.Get(k); v != "" {
			d[k] = v
		}
	}
	return d
}

// Facets handles GET /api/v1/admin/audit/facets: the actions and resource
// types in the log, for the grid selects.
func (h *AuditLogAdminHandler) Facets() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if h.grid == nil {
			httpshared.JSONError(w, apperror.NotFound("audit log facets are not available"))
			return
		}
		f, err := h.grid.ListAuditFacets(r.Context(), maxAuditFacets)
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "list audit facets failed", err))
			return
		}
		labels := map[string]string{}
		for _, code := range f.Actions {
			if label := adminapp.AuditActionLabel(code); label != "" {
				labels[code] = label
			}
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"actions":        f.Actions,
			"action_labels":  labels,
			"resource_types": f.ResourceTypes,
		})
	}
}
