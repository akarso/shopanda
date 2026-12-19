package admin

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/application/exporter"
	domainadmin "github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// AuditLogAdminHandler serves read-only admin audit log endpoints.
type AuditLogAdminHandler struct {
	repo    domainadmin.AuditLogRepository
	auditor *adminapp.Auditor
	grid    domainadmin.AuditLogGridReader // PR-1918i; nil = no total, names or facets
	config  domainadmin.ConfigGetter       // with grid: retention and the shop time zone
}

// NewAuditLogAdminHandler creates an AuditLogAdminHandler.
func NewAuditLogAdminHandler(repo domainadmin.AuditLogRepository, auditor *adminapp.Auditor) *AuditLogAdminHandler {
	if repo == nil {
		panic("http: audit log repository must not be nil")
	}
	if auditor == nil {
		panic("http: auditor must not be nil")
	}
	return &AuditLogAdminHandler{repo: repo, auditor: auditor}
}

type auditLogItemResp struct {
	ID           string    `json:"id"`
	CreatedAt    time.Time `json:"created_at"`
	AdminID      string    `json:"admin_id"`
	AdminName    string    `json:"admin_name,omitempty"`
	AdminEmail   string    `json:"admin_email,omitempty"`
	Action       string    `json:"action"`
	ActionLabel  string    `json:"action_label,omitempty"`
	ResourceType string    `json:"resource_type"`
	ResourceID   string    `json:"resource_id"`
	// ResourceExists and ResourceName are set when the grid can link the
	// object (PR-1918i2).
	ResourceExists bool                   `json:"resource_exists,omitempty"`
	ResourceName   string                 `json:"resource_name,omitempty"`
	Result         string                 `json:"result"`
	Error          string                 `json:"error,omitempty"`
	StoreID        string                 `json:"store_id,omitempty"`
	Language       string                 `json:"language,omitempty"`
	Currency       string                 `json:"currency,omitempty"`
	Metadata       map[string]interface{} `json:"metadata,omitempty"`
}

// List handles GET /api/v1/admin/audit.
func (h *AuditLogAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		loc, err := h.timeZone(r)
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "audit log time zone", err))
			return
		}
		filter, err := buildAuditLogQuery(r, loc)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		filter.Offset = offset
		filter.Limit = limit

		entries, err := h.repo.List(r.Context(), filter)
		var page auditGridPage
		if err == nil {
			page, err = h.gridPage(r, filter, entries)
		}
		if err != nil {
			h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
				AdminID:      adminIDFromRequest(r),
				Action:       adminapp.AuditLogList,
				ResourceType: "audit_log",
				Result:       "error",
				Error:        err.Error(),
			})
			httpshared.JSONError(w, err)
			return
		}

		items := make([]auditLogItemResp, 0, len(entries))
		for _, entry := range entries {
			items = append(items, auditLogItemResp{
				ID:           entry.ID,
				CreatedAt:    entry.CreatedAt,
				AdminID:      entry.AdminID,
				AdminName:    page.names[entry.AdminID].Name,
				AdminEmail:   page.names[entry.AdminID].Email,
				Action:       entry.Action,
				ActionLabel:  adminapp.AuditActionLabel(entry.Action),
				ResourceType: entry.ResourceType,
				ResourceID:   entry.ResourceID,
				Result:       entry.Result,
				Error:        entry.ErrorMessage,
				StoreID:      entry.StoreID,
				Language:     entry.Language,
				Currency:     entry.Currency,
				Metadata:     entry.Metadata,
			})
			if name, ok := page.resources[domainadmin.ResourceRef{Type: entry.ResourceType, ID: entry.ResourceID}]; ok {
				items[len(items)-1].ResourceExists, items[len(items)-1].ResourceName = true, name
			}
		}

		h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
			AdminID:      adminIDFromRequest(r),
			Action:       adminapp.AuditLogList,
			ResourceType: "audit_log",
			Result:       "success",
			Details:      auditListDetails(r, offset, limit, len(items)),
		})

		resp := map[string]interface{}{
			"entries": items,
			"offset":  offset,
			"limit":   limit,
		}
		if h.grid != nil {
			resp["total"] = page.total
			resp["time_zone"] = loc.String()
			if page.retentionDays > 0 {
				resp["retention_days"] = page.retentionDays
			}
		}
		httpshared.JSON(w, http.StatusOK, resp)
	}
}

// Export handles GET /api/v1/admin/audit/export.
func (h *AuditLogAdminHandler) Export() http.HandlerFunc {
	exp := exporter.NewAuditLogExporter(h.repo)
	return func(w http.ResponseWriter, r *http.Request) {
		format, err := exporter.ParseAuditExportFormat(r.URL.Query().Get("format"))
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		loc, err := h.timeZone(r)
		if err != nil {
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "audit log time zone", err))
			return
		}
		filter, err := buildAuditLogQuery(r, loc)
		if err != nil {
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}

		opts := exporter.AuditLogExportOptions{
			Format:       format,
			Action:       filter.Action,
			ResourceType: filter.ResourceType,
			ResourceID:   filter.ResourceID,
			From:         filter.From,
			To:           filter.To,
			ActionSearch: filter.ActionSearch,
			ActionCodes:  filter.ActionCodes,
			Resource:     filter.Resource,
			Admin:        filter.Admin,
			Result:       filter.Result,
			ExcludeReads: filter.ExcludeReads,
		}

		filename := "admin-audit-log.csv"
		contentType := "text/csv; charset=utf-8"
		if format == exporter.AuditLogFormatJSON {
			filename = "admin-audit-log.json"
			contentType = "application/json; charset=utf-8"
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)

		body := &exportResponseWriter{ResponseWriter: w}
		result, err := exp.Export(r.Context(), body, opts)
		if err != nil {
			h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
				AdminID:      adminIDFromRequest(r),
				Action:       adminapp.AuditLogExport,
				ResourceType: "audit_log",
				Result:       "error",
				Error:        err.Error(),
			})
			if body.wrote {
				return
			}
			w.Header().Del("Content-Disposition")
			httpshared.JSONError(w, apperror.Wrap(apperror.CodeInternal, "audit export failed", err))
			return
		}

		h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
			AdminID:      adminIDFromRequest(r),
			Action:       adminapp.AuditLogExport,
			ResourceType: "audit_log",
			Result:       "success",
			Details: map[string]interface{}{
				"format":  string(format),
				"entries": result.Entries,
			},
		})
	}
}

type exportResponseWriter struct {
	http.ResponseWriter
	wrote bool
}

func (e *exportResponseWriter) Write(p []byte) (int, error) {
	if len(p) > 0 {
		e.wrote = true
	}
	return e.ResponseWriter.Write(p)
}

// maxAuditAdminFilter bounds the admin filter (an email is at most 254).
const maxAuditAdminFilter = 254

// maxAuditTextFilter bounds the action search and the resource filter.
const maxAuditTextFilter = 255

// buildAuditLogQuery reads the list and export filters. A date-only from
// or to is a day in loc.
func buildAuditLogQuery(r *http.Request, loc *time.Location) (domainadmin.AuditLogFilter, error) {
	q := r.URL.Query()
	filter := domainadmin.AuditLogFilter{
		Action:       strings.TrimSpace(q.Get("action")),
		ResourceType: strings.TrimSpace(q.Get("resource_type")),
		ResourceID:   strings.TrimSpace(q.Get("resource_id")),
		ActionSearch: strings.TrimSpace(q.Get("action_search")),
		Resource:     strings.TrimSpace(q.Get("resource")),
		Admin:        strings.TrimSpace(q.Get("admin")),
		Result:       strings.TrimSpace(q.Get("result")),
	}
	if utf8.RuneCountInString(filter.ActionSearch) > maxAuditTextFilter || utf8.RuneCountInString(filter.Resource) > maxAuditTextFilter {
		return domainadmin.AuditLogFilter{}, fmt.Errorf("action_search and resource must be at most %d characters", maxAuditTextFilter)
	}
	filter.ActionCodes = adminapp.AuditActionsLabelled(filter.ActionSearch)
	if utf8.RuneCountInString(filter.Admin) > maxAuditAdminFilter {
		return domainadmin.AuditLogFilter{}, fmt.Errorf("admin must be at most %d characters", maxAuditAdminFilter)
	}
	if filter.Result != "" && filter.Result != domainadmin.AuditResultSuccess && filter.Result != domainadmin.AuditResultError {
		return domainadmin.AuditLogFilter{}, fmt.Errorf("result must be success or error")
	}
	excludeReads, err := parseOptionalBoolQuery(r, "exclude_reads")
	if err != nil {
		return domainadmin.AuditLogFilter{}, fmt.Errorf("exclude_reads must be true or false")
	}
	filter.ExcludeReads = excludeReads != nil && *excludeReads
	if filter.Sort, filter.Desc, err = domainadmin.ParseAuditSort(strings.TrimSpace(q.Get("sort"))); err != nil {
		return domainadmin.AuditLogFilter{}, err
	}
	from, err := parseAuditTimeFilter(q.Get("from"), false, loc)
	if err != nil {
		return domainadmin.AuditLogFilter{}, err
	}
	filter.From = from
	to, err := parseAuditTimeFilter(q.Get("to"), true, loc)
	if err != nil {
		return domainadmin.AuditLogFilter{}, err
	}
	filter.To = to
	return filter, nil
}

// parseAuditTimeFilter reads RFC3339 (that instant) or a YYYY-MM-DD day
// in loc: its start, or with endOfDay its last instant.
func parseAuditTimeFilter(raw string, endOfDay bool, loc *time.Location) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		utc := t.UTC()
		return &utc, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", raw, loc); err == nil {
		if endOfDay {
			t = t.AddDate(0, 0, 1).Add(-time.Nanosecond)
		}
		utc := t.UTC()
		return &utc, nil
	}
	return nil, fmt.Errorf("invalid time filter %q (use RFC3339 or YYYY-MM-DD)", raw)
}
