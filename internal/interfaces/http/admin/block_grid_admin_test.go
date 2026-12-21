package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

type fakeBlockGrid struct {
	rows     []*cms.ContentBlock
	total    int
	filter   *cms.BlockGridFilter
	err      error
	countErr error
}

func (f *fakeBlockGrid) ListBlockGrid(_ context.Context, filter cms.BlockGridFilter) ([]*cms.ContentBlock, error) {
	f.filter = &filter
	return f.rows, f.err
}

func (f *fakeBlockGrid) CountBlockGrid(_ context.Context, _ cms.BlockGridFilter) (int, error) {
	return f.total, f.countErr
}

type fakeBlockActiveWriter struct {
	ids     []string
	active  bool
	changed []string
	err     error
}

func (f *fakeBlockActiveWriter) SetBlocksActive(_ context.Context, ids []string, active bool) ([]string, error) {
	f.ids, f.active = ids, active
	return f.changed, f.err
}

func newBlockGridMux(t *testing.T, grid *fakeBlockGrid, writer *fakeBlockActiveWriter) (*http.ServeMux, *recordingAuditLogRepo) {
	t.Helper()
	auditor, audits := newRecordingAuditor()
	h := admin.NewContentBlockAdminHandler(&mockContentBlockRepo{
		listFn: func(context.Context, int, int) ([]*cms.ContentBlock, error) {
			t.Fatal("with the grid wired, the plain list is not used")
			return nil, nil
		},
	}, auditor).WithGrid(grid, adminapp.NewBlockBatch(writer))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/content-blocks", h.List())
	mux.HandleFunc("POST /api/v1/admin/content-blocks/batch", h.Batch())
	return mux, audits
}

// PR-1918f2: the grid list takes title, type, active and sort, answers
// {blocks, total, offset, limit} and is audited with the count, as before.
func TestContentBlockAdminHandler_GridList(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	blk := cms.NewContentBlockFromDB("11111111-1111-4111-8111-111111111111", "Hero", cms.BlockTypeHero, map[string]interface{}{"headline": "Hi"}, false, now, now)
	grid := &fakeBlockGrid{total: 41, rows: []*cms.ContentBlock{blk}}
	mux, audits := newBlockGridMux(t, grid, &fakeBlockActiveWriter{})
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/content-blocks"+q, nil))
		return rec
	}

	rec := get("?offset=20&limit=50&title=+He+&type=+hero+&active=false&sort=-title")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	f := grid.filter
	if f == nil || f.Title != "He" || f.Type != cms.BlockTypeHero || f.Active == nil || *f.Active || f.Sort != cms.BlockSortTitle || !f.Desc || f.Offset != 20 || f.Limit != 50 {
		t.Fatalf("filter = %+v", f)
	}
	var body struct {
		Data struct {
			Blocks []map[string]interface{} `json:"blocks"`
			Total  int                      `json:"total"`
			Offset int                      `json:"offset"`
			Limit  int                      `json:"limit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || body.Data.Limit != 50 || len(body.Data.Blocks) != 1 ||
		body.Data.Blocks[0]["block_type"] != "hero" || body.Data.Blocks[0]["is_active"] != false || body.Data.Blocks[0]["updated_at"] != "2026-01-02T03:04:05Z" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if len(audits.inserted) != 1 || audits.inserted[0].Action != string(adminapp.AuditContentBlockRead) || audits.inserted[0].Result != "success" ||
		audits.inserted[0].Metadata["count"] != 1 || audits.inserted[0].Metadata["total"] != 41 {
		t.Fatalf("list audit = %+v", audits.inserted)
	}
	if rec := get("?active=true&sort=updated_at"); rec.Code != http.StatusOK || grid.filter.Active == nil || !*grid.filter.Active || grid.filter.Sort != cms.BlockSortUpdatedAt || grid.filter.Desc {
		t.Fatalf("active=true: %d %+v", rec.Code, grid.filter)
	}
	if rec := get(""); rec.Code != http.StatusOK || grid.filter.Active != nil || grid.filter.Type != "" || grid.filter.Sort != cms.BlockSortUpdatedAt || !grid.filter.Desc ||
		grid.filter.Title != "" || grid.filter.Limit != 20 {
		t.Fatalf("defaults: %d %+v", rec.Code, grid.filter)
	}
	for _, q := range []string{"sort=block_type", "active=yes", "type=banner", "title=" + strings.Repeat("a", 201)} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%.20s: status = %d, want 422", q, rec.Code)
		}
	}
	if rec := get("?title=" + strings.Repeat("é", 200)); rec.Code != http.StatusOK {
		t.Fatalf("200 characters: %d", rec.Code)
	}
	grid.err = errors.New("db down")
	n := len(audits.inserted)
	if rec := get(""); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("error: %d %s", rec.Code, rec.Body.String())
	}
	if last := audits.inserted[len(audits.inserted)-1]; len(audits.inserted) != n+1 || last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("error audit = %+v", audits.inserted)
	}
	grid.err, grid.countErr = nil, errors.New("count down")
	if rec := get(""); rec.Code != http.StatusInternalServerError {
		t.Fatalf("count error: %d", rec.Code)
	}
}

// PR-1918f2: batch activate / deactivate, all or nothing, one audit entry.
func TestContentBlockAdminHandler_Batch(t *testing.T) {
	const id1 = "11111111-1111-4111-8111-111111111111"
	const id2 = "22222222-2222-4222-8222-222222222222"
	writer := &fakeBlockActiveWriter{changed: []string{id2}}
	mux, audits := newBlockGridMux(t, &fakeBlockGrid{}, writer)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/content-blocks/batch", bytes.NewBufferString(body))
		req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(`{"block_ids":["` + strings.ToUpper(id1) + `","` + id2 + `"],"action":"deactivate"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"changed":2`) || !strings.Contains(rec.Body.String(), id1) || writer.active || strings.Join(writer.ids, ",") != id1+","+id2 {
		t.Fatalf("deactivate: %d %s %+v", rec.Code, rec.Body.String(), writer)
	}
	if len(audits.inserted) != 1 {
		t.Fatalf("one audit entry: %+v", audits.inserted)
	}
	last := audits.inserted[0]
	if last.Action != string(adminapp.AuditContentBlockBatch) || last.Result != "success" || last.Metadata["action"] != "deactivate" || last.Metadata["count"] != 2 || last.StoreID != "store-eu" {
		t.Fatalf("audit = %+v", last)
	}
	if ids, _ := last.Metadata["block_ids"].([]string); strings.Join(ids, ",") != id1+","+id2 {
		t.Fatalf("audit ids = %#v", last.Metadata["block_ids"])
	}
	if ids, _ := last.Metadata["changed_block_ids"].([]string); strings.Join(ids, ",") != id2 {
		t.Fatalf("audit changed = %#v", last.Metadata["changed_block_ids"])
	}
	if rec := post(`{"block_ids":["` + id1 + `"],"action":"activate"}`); rec.Code != http.StatusOK || !writer.active {
		t.Fatalf("activate: %d %+v", rec.Code, writer)
	}

	rec = post(`{"block_ids":["nope"],"action":"activate"}`)
	var refusal struct {
		Error struct {
			Message string `json:"message"`
			Details struct {
				Rows []map[string]string `json:"rows"`
			} `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refusal); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || refusal.Error.Message != "1 block could not be changed; nothing was changed" ||
		len(refusal.Error.Details.Rows) != 1 || refusal.Error.Details.Rows[0]["block_id"] != "nope" || refusal.Error.Details.Rows[0]["message"] != "invalid block id" {
		t.Fatalf("refused: %d %s", rec.Code, rec.Body.String())
	}
	last = audits.inserted[len(audits.inserted)-1]
	if bad, _ := last.Metadata["refused_block_ids"].([]string); last.Result != "error" || len(bad) != 1 || bad[0] != "nope" {
		t.Fatalf("refusal audit = %+v", last)
	}

	for _, body := range []string{`{`, `{"block_ids":["` + id1 + `"],"action":"activate","x":1}`, `{"block_ids":["` + id1 + `"],"action":"publish"}`} {
		n := len(audits.inserted)
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", body, rec.Code)
		}
		if len(audits.inserted) != n+1 || audits.inserted[n].Result != "error" {
			t.Fatalf("%s: not audited", body)
		}
	}

	writer.err = errors.New("db down")
	if rec := post(`{"block_ids":["` + id1 + `"],"action":"activate"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("writer error: %d", rec.Code)
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" || last.ErrorMessage != "db down" {
		t.Fatalf("writer error audit = %+v", last)
	}
}

func TestContentBlockAdminHandler_WithGridNil(t *testing.T) {
	auditor, _ := newRecordingAuditor()
	for name, fn := range map[string]func(){
		"grid": func() {
			admin.NewContentBlockAdminHandler(&mockContentBlockRepo{}, auditor).WithGrid(nil, adminapp.NewBlockBatch(&fakeBlockActiveWriter{}))
		},
		"batch": func() {
			admin.NewContentBlockAdminHandler(&mockContentBlockRepo{}, auditor).WithGrid(&fakeBlockGrid{}, nil)
		},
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
func TestContentBlockAdminHandler_BatchWithoutGrid(t *testing.T) {
	auditor, audits := newRecordingAuditor()
	h := admin.NewContentBlockAdminHandler(&mockContentBlockRepo{}, auditor)
	rec := httptest.NewRecorder()
	h.Batch().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/admin/content-blocks/batch", bytes.NewBufferString(`{}`)))
	if rec.Code != http.StatusInternalServerError || len(audits.inserted) != 1 || audits.inserted[0].Result != "error" {
		t.Fatalf("no batch: %d %+v", rec.Code, audits.inserted)
	}
}
