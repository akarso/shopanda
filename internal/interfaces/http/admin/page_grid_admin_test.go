package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
)

type fakePageGrid struct {
	rows     []*cms.Page
	total    int
	filter   *cms.GridFilter
	err      error
	countErr error
}

func (f *fakePageGrid) ListPageGrid(_ context.Context, filter cms.GridFilter) ([]*cms.Page, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakePageGrid) CountPageGrid(_ context.Context, _ cms.GridFilter) (int, error) {
	return f.total, f.countErr
}

type fakePageActiveWriter struct {
	ids     []string
	active  bool
	changed []*cms.Page
	err     error
}

func (f *fakePageActiveWriter) SetPagesActive(_ context.Context, ids []string, active bool) ([]*cms.Page, error) {
	f.ids, f.active = ids, active
	return f.changed, f.err
}

func newPageGridMux(t *testing.T, bus *event.Bus, grid *fakePageGrid, writer *fakePageActiveWriter) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	auditor, audits := newRecordingAuditor()
	h := admin.NewPageAdminHandlerWithAuditor(&mockPageRepo{}, bus, auditor).WithGrid(grid, adminapp.NewPageBatch(writer))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/pages", h.List())
	mux.HandleFunc("POST /api/v1/admin/pages/batch", h.Batch())
	return mux, audits
}

// PR-1918f: the grid list takes title, slug, active and sort and carries a
// total; it is not audited.
func TestPageAdminHandler_GridList(t *testing.T) {
	p := cms.NewPageFromDB("11111111-1111-4111-8111-111111111111", "about", "About", "<p>x</p>", "en", false, pageFixedTime, pageFixedTime)
	grid := &fakePageGrid{total: 41, rows: []*cms.Page{p}}
	mux, audits := newPageGridMux(t, pageBus(), grid, &fakePageActiveWriter{})
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/pages"+q, nil))
		return rec
	}

	rec := get("?offset=20&limit=50&title=+Abo+&slug=+ab+&active=false&sort=-title")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	f := grid.filter
	if f == nil || f.Title != "Abo" || f.Slug != "ab" || f.Active == nil || *f.Active || f.Sort != cms.SortTitle || !f.Desc || f.Offset != 20 || f.Limit != 50 {
		t.Fatalf("filter = %+v", f)
	}
	var body struct {
		Data struct {
			Pages  []map[string]interface{} `json:"pages"`
			Total  int                      `json:"total"`
			Offset int                      `json:"offset"`
			Limit  int                      `json:"limit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || body.Data.Limit != 50 || len(body.Data.Pages) != 1 ||
		body.Data.Pages[0]["slug"] != "about" || body.Data.Pages[0]["is_active"] != false || body.Data.Pages[0]["language"] != "en" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if len(audits.inserted) != 0 {
		t.Fatalf("the list is not audited: %+v", audits.inserted)
	}
	if rec := get("?active=true&sort=updated_at"); rec.Code != http.StatusOK || grid.filter.Active == nil || !*grid.filter.Active || grid.filter.Sort != cms.SortUpdatedAt || grid.filter.Desc {
		t.Fatalf("active=true: %d %+v", rec.Code, grid.filter)
	}
	if rec := get(""); rec.Code != http.StatusOK || grid.filter.Active != nil || grid.filter.Sort != cms.SortUpdatedAt || !grid.filter.Desc ||
		grid.filter.Title != "" || grid.filter.Slug != "" || grid.filter.Limit != 20 {
		t.Fatalf("defaults: %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"sort=slug", "active=yes", "title=" + strings.Repeat("a", 201), "slug=" + strings.Repeat("a", 201)} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if rec := get("?title=" + strings.Repeat("é", 200) + "&slug=" + strings.Repeat("é", 200)); rec.Code != http.StatusOK {
		t.Fatalf("200 characters: %d", rec.Code)
	}
	grid.err = errors.New("db down")
	if rec := get(""); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("error: %d %s", rec.Code, rec.Body.String())
	}
	grid.err, grid.countErr = nil, errors.New("count down")
	if rec := get(""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("count error: %d", rec.Code)
	}
}

// PR-1918f: batch publish / unpublish, all or nothing, one audit entry, and
// cms.page.updated for each page that changed.
func TestPageAdminHandler_Batch(t *testing.T) {
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"
	bus := pageBus()
	var mu sync.Mutex
	var got []cms.PageUpdatedData
	bus.On(cms.EventPageUpdated, func(_ context.Context, evt event.Event) error {
		data := evt.Data.(cms.PageUpdatedData)
		mu.Lock()
		got = append(got, data)
		mu.Unlock()
		if data.Slug == "broken" {
			return errors.New("rewrite failed")
		}
		return nil
	})
	changed := cms.NewPageFromDB(id2, "contact", "Contact", "", "", false, pageFixedTime, pageFixedTime)
	writer := &fakePageActiveWriter{changed: []*cms.Page{changed}}
	mux, audits := newPageGridMux(t, bus, &fakePageGrid{}, writer)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/pages/batch", bytes.NewBufferString(body))
		req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"page_ids":["` + strings.ToUpper(id1) + `","` + id2 + `"],"action":"unpublish"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":2`) || !strings.Contains(rec.Body.String(), id1) || writer.active || strings.Join(writer.ids, ",") != id1+","+id2 {
		t.Fatalf("unpublish: %d %s %+v", rec.Code, rec.Body.String(), writer)
	}
	if len(audits.inserted) != 1 {
		t.Fatalf("one audit entry: %+v", audits.inserted)
	}
	last := audits.inserted[0]
	if last.Action != string(adminapp.AuditPageBatch) || last.Result != "success" || last.Metadata["action"] != "unpublish" || last.Metadata["count"] != 2 || last.StoreID != "store-eu" {
		t.Fatalf("audit = %+v", last)
	}
	if ids, _ := last.Metadata["page_ids"].([]string); strings.Join(ids, ",") != id1+","+id2 {
		t.Fatalf("audit ids = %#v", last.Metadata["page_ids"])
	}
	if ids, _ := last.Metadata["changed_page_ids"].([]string); strings.Join(ids, ",") != id2 {
		t.Fatalf("audit changed = %#v", last.Metadata["changed_page_ids"])
	}
	if len(got) != 1 || got[0] != (cms.PageUpdatedData{PageID: id2, Slug: "contact", Title: "Contact", Active: false, ActiveChanged: true}) {
		t.Fatalf("events = %+v", got)
	}

	// A failed sync handler is audited per page, as for a single edit; the
	// batch still succeeds.
	got = nil
	writer.changed = []*cms.Page{cms.NewPageFromDB(id1, "broken", "Broken", "", "", true, pageFixedTime, pageFixedTime)}
	if rec := post(`{"page_ids":["` + id1 + `"],"action":"publish"}`); rec.Code != http.StatusOK || !writer.active {
		t.Fatalf("publish: %d %+v", rec.Code, writer)
	}
	if n := len(audits.inserted); n != 3 || audits.inserted[1].Action != string(adminapp.AuditPageBatch) ||
		audits.inserted[2].Action != string(adminapp.AuditPageUpdate) || audits.inserted[2].Result != "error" || audits.inserted[2].ResourceID != id1 {
		t.Fatalf("event failure audit = %+v", audits.inserted)
	}
	if len(got) != 1 || got[0] != (cms.PageUpdatedData{PageID: id1, Slug: "broken", Title: "Broken", Active: true, ActiveChanged: true}) {
		t.Fatalf("publish events = %+v", got)
	}

	got = nil
	writer.changed = nil
	if rec := post(`{"page_ids":["` + id1 + `"],"action":"publish"}`); rec.Code != http.StatusOK || len(got) != 0 {
		t.Fatalf("nothing changed: no event: %d %+v", rec.Code, got)
	}

	rec = post(`{"page_ids":["nope"],"action":"publish"}`)
	var refusal struct {
		Error struct {
			Details struct {
				Rows []map[string]string `json:"rows"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refusal); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || len(refusal.Error.Details.Rows) != 1 || refusal.Error.Details.Rows[0]["page_id"] != "nope" || refusal.Error.Details.Rows[0]["message"] != "invalid page id" {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
	}
	last = audits.inserted[len(audits.inserted)-1]
	if bad, _ := last.Metadata["refused_page_ids"].([]string); last.Result != "error" || len(bad) != 1 || bad[0] != "nope" {
		t.Fatalf("refusal audit = %+v", last)
	}

	for _, body := range []string{`{`, `{"page_ids":["` + id1 + `"],"action":"publish","x":1}`, `{"page_ids":["` + id1 + `"],"action":"delete"}`} {
		n := len(audits.inserted)
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", body, rec.Code)
		}
		if len(audits.inserted) != n+1 || audits.inserted[n].Result != "error" {
			t.Fatalf("%s: not audited", body)
		}
	}

	writer.err = errors.New("db down")
	got = nil
	if rec := post(`{"page_ids":["` + id1 + `"],"action":"publish"}`); rec.Code != http.StatusInternalServerError || len(got) != 0 {
		t.Fatalf("writer error: %d", rec.Code)
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("writer error audit = %+v", last)
	}
}

func TestPageAdminHandler_WithGridNil(t *testing.T) {
	for name, fn := range map[string]func(){
		"grid": func() {
			admin.NewPageAdminHandler(&mockPageRepo{}, pageBus()).WithGrid(nil, adminapp.NewPageBatch(&fakePageActiveWriter{}))
		},
		"batch": func() { admin.NewPageAdminHandler(&mockPageRepo{}, pageBus()).WithGrid(&fakePageGrid{}, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s nil: want panic", name)
				}
			}()
			fn()
		}()
	}
}

// Without WithGrid the batch route answers 500 and is audited.
func TestPageAdminHandler_BatchWithoutGrid(t *testing.T) {
	auditor, audits := newRecordingAuditor()
	h := admin.NewPageAdminHandlerWithAuditor(&mockPageRepo{}, pageBus(), auditor)
	rec := httptest.NewRecorder()
	h.Batch().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/pages/batch", bytes.NewBufferString(`{}`)))
	if rec.Code != http.StatusInternalServerError || len(audits.inserted) != 1 || audits.inserted[0].Result != "error" {
		t.Fatalf("no batch: %d %+v", rec.Code, audits.inserted)
	}
}
