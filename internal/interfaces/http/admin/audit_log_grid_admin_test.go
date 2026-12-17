package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	domainadmin "github.com/akarso/shopanda/internal/domain/admin"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// auditGridRepo is the list repo and the grid reader; it records what it is
// asked and what the auditor writes.
type auditGridRepo struct {
	entries   []domainadmin.AuditLogRecord
	total     int
	facets    domainadmin.AuditFacets
	names     map[string]domainadmin.AdminName
	listErr   error
	countErr  error
	namesErr  error
	facetErr  error
	last      domainadmin.AuditLogFilter
	counted   domainadmin.AuditLogFilter
	askedIDs  []string
	facetLim  int
	inserted  []domainadmin.AuditLogRecord
	listCalls int
}

func (m *auditGridRepo) Insert(_ context.Context, r domainadmin.AuditLogRecord) error {
	m.inserted = append(m.inserted, r)
	return nil
}

func (m *auditGridRepo) List(_ context.Context, f domainadmin.AuditLogFilter) ([]domainadmin.AuditLogRecord, error) {
	m.listCalls++
	m.last = f
	if m.listErr != nil {
		return nil, m.listErr
	}
	if f.Limit == 500 && f.Offset > 0 {
		return nil, nil // the export's second batch
	}
	return m.entries, nil
}

func (m *auditGridRepo) DeleteBefore(context.Context, time.Time) (int64, error) { return 0, nil }

func (m *auditGridRepo) CountAuditLog(_ context.Context, f domainadmin.AuditLogFilter) (int, error) {
	m.counted = f
	return m.total, m.countErr
}

func (m *auditGridRepo) ListAuditFacets(_ context.Context, limit int) (domainadmin.AuditFacets, error) {
	m.facetLim = limit
	return m.facets, m.facetErr
}

func (m *auditGridRepo) AdminNames(_ context.Context, ids []string) (map[string]domainadmin.AdminName, error) {
	m.askedIDs = ids
	return m.names, m.namesErr
}

type auditConfig map[string]interface{}

func (c auditConfig) Get(_ context.Context, key string) (interface{}, error) {
	if v, ok := c[key]; ok {
		return v, nil
	}
	return nil, nil
}

type failingAuditConfig struct{}

func (failingAuditConfig) Get(context.Context, string) (interface{}, error) {
	return nil, errors.New("config down")
}

func auditGridGET(t *testing.T, repo *auditGridRepo, cfg domainadmin.ConfigGetter, path string) *httptest.ResponseRecorder {
	t.Helper()
	auditor := adminapp.NewAuditor(logger.New("error"))
	auditor.SetAuditLogRepository(repo)
	h := admin.NewAuditLogAdminHandler(repo, auditor).WithGrid(repo, cfg)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/audit", admin.RequirePermission(rbac.AuditRead)(h.List()))
	mux.Handle("GET /api/v1/admin/audit/export", admin.RequirePermission(rbac.AuditRead)(h.Export()))
	mux.Handle("GET /api/v1/admin/audit/facets", admin.RequirePermission(rbac.AuditRead)(h.Facets()))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, testhelper.AdminRequest(httptest.NewRequest(http.MethodGet, path, nil), "admin-1"))
	return rec
}

type auditGridAnswer struct {
	Data struct {
		Entries       []map[string]interface{} `json:"entries"`
		Total         *int                     `json:"total"`
		Offset        int                      `json:"offset"`
		Limit         int                      `json:"limit"`
		TimeZone      string                   `json:"time_zone"`
		RetentionDays *int                     `json:"retention_days"`
	} `json:"data"`
}

func decodeAuditGrid(t *testing.T, rec *httptest.ResponseRecorder) auditGridAnswer {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var a auditGridAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return a
}

// PR-1918i: the filters reach the repo and the count, dates are days in the
// shop time zone, and the answer carries the total, the admins' names, the
// time zone, the retention, the error and the details.
func TestAuditLogAdmin_GridList(t *testing.T) {
	zoe := "11111111-1111-4111-8111-111111111111"
	created := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	repo := &auditGridRepo{
		total: 41,
		entries: []domainadmin.AuditLogRecord{
			{ID: "e1", CreatedAt: created, AdminID: zoe, Action: "price.update", Result: "error", ErrorMessage: "price must be positive", Metadata: map[string]interface{}{"amount": -1.0}},
			{ID: "e2", CreatedAt: created, AdminID: "system", Action: "cache.clear", Result: "success"},
			{ID: "e3", CreatedAt: created, AdminID: zoe, Action: "product.update", Result: "success"},
		},
		names: map[string]domainadmin.AdminName{zoe: {Name: "Zoe Adams", Email: "zoe@ex.test"}},
	}
	cfg := auditConfig{"locale.time_zone": "America/New_York", "audit.retention_days": 90}
	a := decodeAuditGrid(t, auditGridGET(t, repo, cfg,
		"/api/v1/admin/audit?offset=20&limit=10&admin=%20Zoe%20&result=error&exclude_reads=true&sort=-action&from=2026-12-01&to=2026-12-02&action=price.update&resource_type=price&resource_id=p1"))
	f := repo.last
	if f.Admin != "Zoe" || f.Result != "error" || !f.ExcludeReads || f.Sort != domainadmin.AuditSortAction || !f.Desc ||
		f.Action != "price.update" || f.ResourceType != "price" || f.ResourceID != "p1" || f.Offset != 20 || f.Limit != 10 {
		t.Fatalf("filter = %+v", f)
	}
	if !f.From.Equal(time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)) || !f.To.Equal(time.Date(2026, 12, 3, 4, 59, 59, 999999999, time.UTC)) {
		t.Fatalf("days in the shop time zone: from %v to %v", f.From, f.To)
	}
	if repo.counted.Admin != "Zoe" || repo.counted.Result != "error" || !repo.counted.ExcludeReads {
		t.Fatalf("count filter = %+v", repo.counted)
	}
	if strings.Join(repo.askedIDs, ",") != zoe+",system" {
		t.Fatalf("names asked once per admin: %v", repo.askedIDs)
	}
	if a.Data.Total == nil || *a.Data.Total != 41 || a.Data.TimeZone != "America/New_York" || a.Data.RetentionDays == nil || *a.Data.RetentionDays != 90 ||
		a.Data.Offset != 20 || a.Data.Limit != 10 {
		t.Fatalf("answer = %+v", a.Data)
	}
	e := a.Data.Entries
	if e[0]["admin_name"] != "Zoe Adams" || e[0]["admin_email"] != "zoe@ex.test" || e[0]["error"] != "price must be positive" || e[0]["metadata"].(map[string]interface{})["amount"] != -1.0 {
		t.Fatalf("entry = %+v", e[0])
	}
	if _, ok := e[1]["admin_name"]; ok || e[1]["admin_id"] != "system" {
		t.Fatalf("an admin without an account keeps only the id: %+v", e[1])
	}
	if e[2]["admin_name"] != "Zoe Adams" {
		t.Fatalf("entry 3 = %+v", e[2])
	}
	audit := repo.inserted[len(repo.inserted)-1]
	if audit.Action != string(adminapp.AuditLogList) || audit.Metadata["admin_filter"] != true || audit.Metadata["admin"] != nil || audit.Metadata["result"] != "error" ||
		audit.Metadata["exclude_reads"] != "true" || audit.Metadata["sort"] != "-action" || audit.Metadata["count"] != 3 {
		t.Fatalf("audit = %+v", audit.Metadata)
	}
	if _, ok := audit.Metadata["resource_id"]; !ok {
		t.Fatalf("every filter is audited: %+v", audit.Metadata)
	}

	repo.inserted = nil
	decodeAuditGrid(t, auditGridGET(t, repo, cfg, "/api/v1/admin/audit?admin=%20&result=%20success%20&sort=%20-admin"))
	meta := repo.inserted[len(repo.inserted)-1].Metadata
	if meta["admin_filter"] != false {
		t.Fatalf("a blank admin filter is not one: %+v", meta)
	}
	for _, k := range []string{"action", "resource_type", "resource_id", "exclude_reads", "from", "to"} {
		if _, ok := meta[k]; ok {
			t.Fatalf("an unused filter %q is not audited: %+v", k, meta)
		}
	}
	if repo.last.Result != "success" || repo.last.Sort != domainadmin.AuditSortAdmin || !repo.last.Desc {
		t.Fatalf("result and sort are trimmed; success is allowed: %+v", repo.last)
	}

	// Defaults: newest first, no retention when 0 or unset, the default zone.
	repo = &auditGridRepo{}
	a = decodeAuditGrid(t, auditGridGET(t, repo, auditConfig{"audit.retention_days": 0}, "/api/v1/admin/audit?from=2026-07-01&exclude_reads=false"))
	if repo.last.Sort != domainadmin.AuditSortCreatedAt || !repo.last.Desc || repo.last.ExcludeReads || repo.last.Admin != "" || repo.last.Result != "" ||
		repo.last.Limit != 20 || repo.last.Offset != 0 {
		t.Fatalf("default filter = %+v", repo.last)
	}
	if a.Data.RetentionDays != nil || a.Data.TimeZone != "Europe/Warsaw" || a.Data.Total == nil || *a.Data.Total != 0 || a.Data.Entries == nil {
		t.Fatalf("default answer = %+v", a.Data)
	}
	if !repo.last.From.Equal(time.Date(2026, 6, 30, 22, 0, 0, 0, time.UTC)) {
		t.Fatalf("from in Warsaw summer time: %v", repo.last.From)
	}
	if a = decodeAuditGrid(t, auditGridGET(t, &auditGridRepo{}, auditConfig{"audit.retention_days": "x"}, "/api/v1/admin/audit")); a.Data.RetentionDays != nil {
		t.Fatalf("a bad retention shows none: %+v", a.Data)
	}
	repo = &auditGridRepo{}
	decodeAuditGrid(t, auditGridGET(t, repo, auditConfig{}, "/api/v1/admin/audit?from=2026-07-01T10:00:00Z&admin="+strings.Repeat("é", 254)))
	if !repo.last.From.Equal(time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)) || repo.last.Admin != strings.Repeat("é", 254) {
		t.Fatalf("RFC3339 is an instant; 254 characters are allowed: %+v", repo.last)
	}

	for _, tc := range []struct{ query, msg string }{
		{"admin=" + strings.Repeat("a", 255), "admin must be at most 254 characters"},
		{"result=unknown", "result must be success or error"},
		{"exclude_reads=yes", "exclude_reads must be true or false"},
		{"sort=time", "sort must be created_at, action, admin or result"},
		{"from=2026-13-01", "invalid time filter"},
		{"to=tomorrow", "invalid time filter"},
	} {
		repo = &auditGridRepo{}
		rec := auditGridGET(t, repo, auditConfig{}, "/api/v1/admin/audit?"+tc.query)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), tc.msg) || repo.listCalls != 0 {
			t.Fatalf("%s: status %d calls %d body %s", tc.query, rec.Code, repo.listCalls, rec.Body.String())
		}
	}

	for name, repo := range map[string]*auditGridRepo{
		"list":  {listErr: errors.New("db down")},
		"count": {countErr: errors.New("db down")},
		"names": {namesErr: errors.New("db down")},
	} {
		rec := auditGridGET(t, repo, auditConfig{}, "/api/v1/admin/audit")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s error: status %d body %s", name, rec.Code, rec.Body.String())
		}
		if last := repo.inserted[len(repo.inserted)-1]; last.Result != "error" || last.ErrorMessage == "" {
			t.Fatalf("%s error is audited: %+v", name, last)
		}
	}
	if rec := auditGridGET(t, &auditGridRepo{}, failingAuditConfig{}, "/api/v1/admin/audit"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("time zone error: status %d", rec.Code)
	}
}

// Without the grid the list is as before: no total, names or time zone,
// and days in UTC.
func TestAuditLogAdmin_ListWithoutGrid(t *testing.T) {
	repo := &auditGridRepo{entries: []domainadmin.AuditLogRecord{{ID: "e1", AdminID: "11111111-1111-4111-8111-111111111111", Result: "success"}}}
	h := admin.NewAuditLogAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/audit", admin.RequirePermission(rbac.AuditRead)(h.List()))
	mux.Handle("GET /api/v1/admin/audit/facets", admin.RequirePermission(rbac.AuditRead)(h.Facets()))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, testhelper.AdminRequest(httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit?from=2026-07-01&result=error", nil), "admin-1"))
	a := decodeAuditGrid(t, rec)
	if a.Data.Total != nil || a.Data.TimeZone != "" || repo.askedIDs != nil || !repo.last.From.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) || repo.last.Result != "error" {
		t.Fatalf("answer %+v filter %+v", a.Data, repo.last)
	}
	if _, ok := a.Data.Entries[0]["admin_name"]; ok {
		t.Fatalf("no names: %+v", a.Data.Entries[0])
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, testhelper.AdminRequest(httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit/facets", nil), "admin-1"))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("facets without the grid: %d", rec.Code)
	}
}

func TestAuditLogAdmin_Facets(t *testing.T) {
	repo := &auditGridRepo{facets: domainadmin.AuditFacets{Actions: []string{"cache.clear", "price.update"}, ResourceTypes: []string{"price"}}}
	rec := auditGridGET(t, repo, auditConfig{}, "/api/v1/admin/audit/facets")
	if rec.Code != http.StatusOK || repo.facetLim != 500 {
		t.Fatalf("status %d limit %d", rec.Code, repo.facetLim)
	}
	var body struct {
		Data struct {
			Actions       []string `json:"actions"`
			ResourceTypes []string `json:"resource_types"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || strings.Join(body.Data.Actions, " ") != "cache.clear price.update" || strings.Join(body.Data.ResourceTypes, " ") != "price" {
		t.Fatalf("body %s err %v", rec.Body.String(), err)
	}
	if rec := auditGridGET(t, &auditGridRepo{facetErr: errors.New("db down")}, auditConfig{}, "/api/v1/admin/audit/facets"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("facets error: %d", rec.Code)
	}
}

// The export takes the new filters and the shop time zone.
func TestAuditLogAdmin_ExportGridFilters(t *testing.T) {
	repo := &auditGridRepo{entries: []domainadmin.AuditLogRecord{{ID: "e1", Result: "error"}}}
	rec := auditGridGET(t, repo, auditConfig{"locale.time_zone": "UTC"}, "/api/v1/admin/audit/export?format=json&admin=zoe&result=error&exclude_reads=1&from=2026-07-01")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if repo.last.Admin != "zoe" || repo.last.Result != "error" || !repo.last.ExcludeReads || !repo.last.From.Equal(time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("export filter = %+v", repo.last)
	}
	if rec := auditGridGET(t, &auditGridRepo{}, auditConfig{}, "/api/v1/admin/audit/export?result=nope"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad export filter: %d", rec.Code)
	}
	if rec := auditGridGET(t, &auditGridRepo{}, failingAuditConfig{}, "/api/v1/admin/audit/export"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("export time zone error: %d", rec.Code)
	}
}

func TestAuditLogAdmin_WithGridNil(t *testing.T) {
	h := admin.NewAuditLogAdminHandler(&auditGridRepo{}, adminapp.NewAuditor(logger.New("error")))
	for name, call := range map[string]func(){
		"reader": func() { h.WithGrid(nil, auditConfig{}) },
		"config": func() { h.WithGrid(&auditGridRepo{}, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatalf("nil %s must panic", name)
				}
			}()
			call()
		}()
	}
}
