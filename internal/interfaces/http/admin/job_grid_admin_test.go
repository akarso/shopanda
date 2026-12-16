package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	jobsApp "github.com/akarso/shopanda/internal/application/jobs"
	domainjobs "github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type filterJobReader struct {
	fakeJobReader
	filters []domainjobs.ListFilter
}

func (f *filterJobReader) List(_ context.Context, filter domainjobs.ListFilter) ([]domainjobs.Summary, error) {
	f.filters = append(f.filters, filter)
	return f.listResult, f.listErr
}

type fakeJobGrid struct {
	types    []string
	typesErr error
	ids      []string
	err      error
}

func (f *fakeJobGrid) ListTypes(context.Context, int) ([]string, error) { return f.types, f.typesErr }
func (f *fakeJobGrid) RetryMany(_ context.Context, ids []string) error {
	f.ids = ids
	return f.err
}

func newJobGridMux(t *testing.T, reader domainjobs.Reader, grid domainjobs.GridAdmin) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	svc, err := jobsApp.NewService(reader, &fakeJobAdmin{})
	if err != nil {
		t.Fatal(err)
	}
	if grid != nil {
		svc.WithGrid(grid)
	}
	auditor, audits := newRecordingAuditor()
	h := admin.NewJobAdminHandler(svc, auditor)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/jobs", h.List())
	mux.HandleFunc("GET /api/v1/admin/jobs/types", h.Types())
	mux.HandleFunc("POST /api/v1/admin/jobs/batch", h.Batch())
	return mux, audits
}

// PR-1918g: id, sort and status reach the reader; one row more than the
// page gives has_more; bad values are 422.
func TestJobAdminHandler_GridList(t *testing.T) {
	reader := &filterJobReader{}
	reader.listResult = make([]domainjobs.Summary, 3)
	for i := range reader.listResult {
		reader.listResult[i].ID = fmt.Sprint("job-", i)
	}
	mux, audits := newJobGridMux(t, reader, nil)
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs"+q, nil))
		return rec
	}

	rec := get("?type=+email.send+&status=+failed+&id=+AB-12+&sort=+-attempts+&offset=4&limit=2")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := domainjobs.ListFilter{Type: "email.send", Status: domainjobs.StatusFailed, ID: "ab-12", Sort: domainjobs.SortAttempts, Desc: true, Offset: 4, Limit: 3}
	if len(reader.filters) != 1 || reader.filters[0] != want {
		t.Fatalf("filters = %+v", reader.filters)
	}
	var body struct {
		Data struct {
			Jobs    []map[string]interface{} `json:"jobs"`
			Offset  int                      `json:"offset"`
			Limit   int                      `json:"limit"`
			HasMore bool                     `json:"has_more"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Data.Jobs) != 2 || body.Data.Jobs[1]["id"] != "job-1" || !body.Data.HasMore || body.Data.Offset != 4 || body.Data.Limit != 2 {
		t.Fatalf("body = %s", rec.Body.String())
	}
	last := audits.inserted[len(audits.inserted)-1]
	if last.Action != string(adminapp.AuditJobList) || last.Metadata["id"] != "ab-12" || last.Metadata["sort"] != "-attempts" || last.Metadata["count"] != 2 || last.Metadata["status"] != "failed" || last.Metadata["type"] != "email.send" {
		t.Fatalf("audit = %+v", last)
	}

	rec = get("?limit=5")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"has_more":false`) || len(reader.filters) != 2 || reader.filters[1] != (domainjobs.ListFilter{Limit: 6}) {
		t.Fatalf("last page: %s %+v", rec.Body.String(), reader.filters)
	}
	if rec := get("?offset=150000"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"offset":100000`) {
		t.Fatalf("the answer reports the offset used: %d %s", rec.Code, rec.Body.String())
	}
	if rec := get("?id=" + strings.Repeat("a", 36)); rec.Code != http.StatusOK {
		t.Fatalf("36 characters: %d", rec.Code)
	}
	if rec := get("?status=cancelled&sort=run_at"); rec.Code != http.StatusOK || reader.filters[4].Status != domainjobs.StatusCancelled || reader.filters[4].Sort != domainjobs.SortRunAt || reader.filters[4].Desc {
		t.Fatalf("cancelled: %d %+v", rec.Code, reader.filters)
	}
	for _, q := range []string{"status=running", "sort=payload", "id=xyz", "id=a%25", "id=" + strings.Repeat("a", 37), "limit=0"} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	reader.listErr = errors.New("db down")
	if rec := get(""); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("reader error: %d %s", rec.Code, rec.Body.String())
	}
}

func TestJobAdminHandler_Types(t *testing.T) {
	grid := &fakeJobGrid{types: []string{"email.send", "webhook.deliver"}}
	mux, _ := newJobGridMux(t, &fakeJobReader{}, grid)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs/types", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"types":["email.send","webhook.deliver"]`) {
		t.Fatalf("types: %d %s", rec.Code, rec.Body.String())
	}
	grid.typesErr = errors.New("db down")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/jobs/types", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("error: %d %s", rec.Code, rec.Body.String())
	}
}

// PR-1918g: batch retry, all or nothing, one audit entry.
func TestJobAdminHandler_Batch(t *testing.T) {
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"
	grid := &fakeJobGrid{}
	mux, audits := newJobGridMux(t, &fakeJobReader{}, grid)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/jobs/batch", bytes.NewBufferString(body))
		req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"job_ids":["` + strings.ToUpper(id1) + `","` + id2 + `"],"action":"retry"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"retried":2`) || !strings.Contains(rec.Body.String(), id1) || strings.Join(grid.ids, ",") != id1+","+id2 {
		t.Fatalf("retry: %d %s %+v", rec.Code, rec.Body.String(), grid)
	}
	if len(audits.inserted) != 1 {
		t.Fatalf("one audit entry: %+v", audits.inserted)
	}
	a := audits.inserted[0]
	if a.Action != string(adminapp.AuditJobBatch) || a.Result != "success" || a.Metadata["action"] != "retry" || a.Metadata["count"] != 2 || a.StoreID != "store-eu" || fmt.Sprint(a.Metadata["job_ids"]) != fmt.Sprint([]interface{}{id1, id2}) {
		t.Fatalf("audit = %+v", a)
	}

	grid.err = &domainjobs.BatchRefusedError{Rows: []domainjobs.BatchRowError{{JobID: id2, Message: "job is done, not failed"}}}
	rec = post(`{"job_ids":["` + id1 + `","` + id2 + `"],"action":"retry"}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "1 job could not be retried; nothing was changed") ||
		!strings.Contains(rec.Body.String(), `"rows":[{"job_id":"`+id2+`","message":"job is done, not failed"}]`) {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
	}
	if a := audits.inserted[1]; a.Result != "error" || fmt.Sprint(a.Metadata["refused_job_ids"]) != fmt.Sprint([]interface{}{id2}) {
		t.Fatalf("refused audit = %+v", a)
	}
	grid.err = errors.New("db down")
	if rec := post(`{"job_ids":["` + id1 + `"],"action":"retry"}`); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("writer error: %d %s", rec.Code, rec.Body.String())
	}
	if a := audits.inserted[2]; a.Result != "error" || a.ErrorMessage != "db down" {
		t.Fatalf("error audit = %+v", a)
	}
	for _, body := range []string{`{"job_ids":["` + id1 + `"],"action":"cancel"}`, `{"job_ids":[],"action":"retry"}`, `{"job_ids":["` + id1 + `"],"action":"retry","x":1}`, `not json`} {
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	if a := audits.inserted[3]; a.Metadata["action"] != "cancel" || a.Result != "error" {
		t.Fatalf("bad action audit = %+v", a)
	}
	if len(audits.inserted) != 7 {
		t.Fatalf("every request is audited: %d", len(audits.inserted))
	}

	plain, _ := newJobGridMux(t, &fakeJobReader{}, nil)
	rec = httptest.NewRecorder()
	plain.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/jobs/batch", bytes.NewBufferString(`{"job_ids":["`+id1+`"],"action":"retry"}`)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("not wired: %d", rec.Code)
	}
}
