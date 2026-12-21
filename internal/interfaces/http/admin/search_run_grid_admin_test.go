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

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	domainsearch "github.com/akarso/shopanda/internal/domain/search"
)

type fakeRunGrid struct {
	filters  []domainsearch.RunGridFilter
	runs     []domainsearch.Run
	total    int
	listErr  error
	countErr error
}

func (f *fakeRunGrid) ListRunGrid(_ context.Context, filter domainsearch.RunGridFilter) ([]domainsearch.Run, error) {
	f.filters = append(f.filters, filter)
	return f.runs, f.listErr
}

func (f *fakeRunGrid) CountRunGrid(context.Context, domainsearch.RunGridFilter) (int, error) {
	return f.total, f.countErr
}

func newRunGridDeps() searchAdminDeps {
	return searchAdminDeps{
		runs:       &fakeSearchRunStore{},
		products:   &fakeSearchProductSource{},
		categories: &fakeSearchCategorySource{},
		engine:     &fakeSearchEngine{},
		queue:      &fakeSearchQueue{},
	}
}

// PR-1918g2: with the grid wired, List takes id, scope, status and sort,
// answers a total and is audited with them; the plain list is not used.
func TestSearchAdminHandler_GridList(t *testing.T) {
	deps := newRunGridDeps()
	h, audits := newSearchAdminHandlerWithAuditRepo(t, deps)
	started := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	grid := &fakeRunGrid{total: 41, runs: []domainsearch.Run{{ID: "run-1", Scope: "products", Status: domainsearch.RunStatusFailed, TotalCount: 5, ProcessedCount: 3, StartedAt: started, LastError: "boom"}}}
	h.WithGrid(grid)
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/search/reindex"+q, nil))
		return rec
	}

	rec := get("?id=+AB-1+&scope=+products+&status=+failed+&sort=+-finished_at+&offset=20&limit=50")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := domainsearch.RunGridFilter{ID: "ab-1", Scope: "products", Status: domainsearch.RunStatusFailed, Sort: domainsearch.RunSortFinishedAt, Desc: true, Offset: 20, Limit: 50}
	if len(grid.filters) != 1 || grid.filters[0] != want {
		t.Fatalf("filters = %+v", grid.filters)
	}
	if deps.runs.lastListLimit != 0 {
		t.Fatal("with the grid wired, the plain list is not used")
	}
	var body struct {
		Data struct {
			Runs   []map[string]interface{} `json:"runs"`
			Total  int                      `json:"total"`
			Offset int                      `json:"offset"`
			Limit  int                      `json:"limit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || body.Data.Limit != 50 || len(body.Data.Runs) != 1 || body.Data.Runs[0]["id"] != "run-1" || body.Data.Runs[0]["last_error"] != "boom" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	a := audits.records[len(audits.records)-1]
	if a.Action != string(adminapp.AuditSearchReindexList) || a.Result != "success" || a.Metadata["count"] != 1 || a.Metadata["total"] != 41 ||
		a.Metadata["id"] != "ab-1" || a.Metadata["scope"] != "products" || a.Metadata["status"] != "failed" || a.Metadata["sort"] != "-finished_at" {
		t.Fatalf("audit = %+v", a)
	}
	if rec := get(""); rec.Code != http.StatusOK || grid.filters[1] != (domainsearch.RunGridFilter{Limit: 20}) {
		t.Fatalf("default: %d %+v", rec.Code, grid.filters)
	}
	if rec := get("?scope=all&status=completed&sort=status&id=" + strings.Repeat("a", 36)); rec.Code != http.StatusOK || grid.filters[2].Scope != "all" || grid.filters[2].Status != domainsearch.RunStatusCompleted || grid.filters[2].Desc {
		t.Fatalf("all: %d %+v", rec.Code, grid.filters)
	}
	if rec := get("?status=processing"); rec.Code != http.StatusOK {
		t.Fatalf("processing: %d", rec.Code)
	}
	n := len(grid.filters)
	for _, q := range []string{"scope=categories", "status=done", "sort=scope", "sort=--status", "id=xyz", "id=" + strings.Repeat("a", 37), "limit=0"} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	if len(grid.filters) != n {
		t.Fatal("a bad value does not reach the reader")
	}
	for name, set := range map[string]func(){
		"list":  func() { grid.listErr = errors.New("db down") },
		"count": func() { grid.listErr, grid.countErr = nil, errors.New("db down") },
	} {
		set()
		rec := get("")
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
			t.Fatalf("%s error: %d %s", name, rec.Code, rec.Body.String())
		}
		if last := audits.records[len(audits.records)-1]; last.Result != "error" || last.ErrorMessage == "" {
			t.Fatalf("%s error audit = %+v", name, last)
		}
	}
}

func TestSearchAdminHandler_WithGridNil(t *testing.T) {
	h := newSearchAdminHandler(t, newRunGridDeps())
	defer func() {
		if recover() == nil {
			t.Fatal("WithGrid(nil) must panic")
		}
	}()
	h.WithGrid(nil)
}
