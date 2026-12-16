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

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
)

type fakeAssetCounter struct {
	total  int
	err    error
	filter *domainMedia.ListFilter
}

func (c *fakeAssetCounter) Count(_ context.Context, f domainMedia.ListFilter) (int, error) {
	c.filter = &f
	return c.total, c.err
}

// hUses reports a hero block for the listed ids.
type hUses map[string]bool

func (u hUses) ListAssetUses(_ context.Context, id, _ string, _ int) ([]domainMedia.AssetUse, error) {
	if u[id] {
		return []domainMedia.AssetUse{{Kind: domainMedia.UseHeroBlock, Name: "Spring"}}, nil
	}
	return nil, nil
}

// PR-1918f3: type and sort reach the repo; with WithGrid the answer carries
// the total; without it, as before.
func TestMediaHandler_GridList(t *testing.T) {
	bus := event.NewBus(hMockLogger{})
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatal(err)
	}
	repo := &hListAssetRepo{assets: []domainMedia.Asset{asset}}
	counter := &fakeAssetCounter{total: 41}
	handler := admin.NewMediaHandler(mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{})).WithGrid(counter)
	get := func(q string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/media"+q, nil))
		return rec
	}

	rec := get("?q=+pho+&type=+pdf+&sort=+-size+&offset=20&limit=50")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	want := domainMedia.ListFilter{Search: "pho", Type: domainMedia.TypePDF, Sort: domainMedia.SortSize, Desc: true, Offset: 20, Limit: 50}
	if len(repo.filters) != 1 || repo.filters[0] != want || counter.filter == nil || *counter.filter != want {
		t.Fatalf("filters = %+v, count %+v", repo.filters, counter.filter)
	}
	var body struct {
		Data struct {
			Assets []map[string]interface{} `json:"assets"`
			Total  int                      `json:"total"`
			Offset int                      `json:"offset"`
			Limit  int                      `json:"limit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Total != 41 || body.Data.Offset != 20 || body.Data.Limit != 50 || len(body.Data.Assets) != 1 || body.Data.Assets[0]["mime_type"] != "image/jpeg" {
		t.Fatalf("body = %s", rec.Body.String())
	}
	if rec := get("?sort=filename"); rec.Code != http.StatusOK || repo.filters[1].Sort != domainMedia.SortFilename || repo.filters[1].Desc {
		t.Fatalf("filename: %d %+v", rec.Code, repo.filters)
	}
	if rec := get(""); rec.Code != http.StatusOK || repo.filters[2] != (domainMedia.ListFilter{Limit: 20}) {
		t.Fatalf("no sort keeps newest first: %+v", repo.filters[2])
	}
	for _, q := range []string{"type=video", "sort=mime_type", "sort=--size"} {
		if rec := get("?" + q); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", q, rec.Code)
		}
	}
	counter.err = errors.New("db down")
	if rec := get(""); rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("count error: %d %s", rec.Code, rec.Body.String())
	}

	plain := admin.NewMediaHandler(mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{}))
	rec = httptest.NewRecorder()
	plain.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/media", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"total"`) {
		t.Fatalf("without the grid: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMediaHandler_WithGridNil(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("nil counter: want panic")
		}
	}()
	admin.NewMediaHandler(newTestMediaService()).WithGrid(nil)
}

// PR-1918f3: batch delete of unused files; in-use or missing files refuse
// the whole batch; one audit entry.
func TestMediaHandler_Batch(t *testing.T) {
	bus := event.NewBus(hMockLogger{})
	var assets []domainMedia.Asset
	for _, id := range []string{"a1", "a2", "used"} {
		a, err := domainMedia.NewAsset(id, "uploads/"+id+".jpg", id+".jpg", "image/jpeg", 12)
		if err != nil {
			t.Fatal(err)
		}
		assets = append(assets, a)
	}
	repo := &hListAssetRepo{assets: assets}
	uses := hUses{"used": true}
	svc := mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{}).
		WithAssetAttachments(hMockAssetAttachments{}).
		WithAssetGrants(hMockAssetGrants{}).
		WithProductImages(hNoProductImages{}).
		WithAssetUses(uses)
	auditor, audits := newRecordingAuditor()
	handler := admin.NewMediaHandlerWithAuditor(svc, auditor)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/batch", bytes.NewBufferString(body))
		req = req.WithContext((&adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "EUR"}).WithContext(req.Context()))
		rec := httptest.NewRecorder()
		handler.Batch().ServeHTTP(rec, req)
		return rec
	}
	var errBody struct {
		Error struct {
			Message string `json:"message"`
			Details struct {
				Rows    []map[string]string `json:"rows"`
				Deleted []string            `json:"deleted_asset_ids"`
			} `json:"details"`
		} `json:"error"`
	}

	rec := post(`{"asset_ids":["a1","used","nope"],"action":"delete"}`)
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusUnprocessableEntity || errBody.Error.Message != "2 files could not be deleted; nothing was deleted" ||
		len(errBody.Error.Details.Rows) != 2 || errBody.Error.Details.Rows[0]["asset_id"] != "used" ||
		errBody.Error.Details.Rows[0]["message"] != "media file is in use: hero block (Spring); choose another file there first" ||
		errBody.Error.Details.Rows[1]["asset_id"] != "nope" || errBody.Error.Details.Rows[1]["message"] != "file not found" || len(repo.deleted) != 0 {
		t.Fatalf("refused: %d %s %v", rec.Code, rec.Body.String(), repo.deleted)
	}
	last := audits.inserted[len(audits.inserted)-1]
	if bad, _ := last.Metadata["refused_asset_ids"].([]string); last.Action != string(adminapp.AuditMediaBatch) || last.Result != "error" || strings.Join(bad, ",") != "used,nope" ||
		last.Metadata["count"] != 3 || last.Metadata["action"] != "delete" {
		t.Fatalf("refusal audit = %+v", last)
	}
	if _, ok := last.Metadata["deleted_asset_ids"]; ok {
		t.Fatalf("a refusal records no deleted ids: %+v", last.Metadata)
	}

	rec = post(`{"asset_ids":[" a2 ","a1"],"action":"delete"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":2`) || !strings.Contains(rec.Body.String(), `"asset_ids":["a2","a1"]`) ||
		strings.Join(repo.deleted, ",") != "a2,a1" {
		t.Fatalf("delete: %d %s %v", rec.Code, rec.Body.String(), repo.deleted)
	}
	last = audits.inserted[len(audits.inserted)-1]
	if ids, _ := last.Metadata["deleted_asset_ids"].([]string); last.Result != "success" || strings.Join(ids, ",") != "a2,a1" || last.StoreID != "store-eu" {
		t.Fatalf("audit = %+v", last)
	}

	// A file that came into use in between: the others go; 409 names it.
	repo.deleted = nil
	late := &lateUses{}
	svc.WithAssetUses(late)
	rec = post(`{"asset_ids":["a1","used"],"action":"delete"}`)
	errBody.Error.Details.Rows, errBody.Error.Details.Deleted = nil, nil
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusConflict || errBody.Error.Message != "1 of 2 files deleted; the others could not be deleted" ||
		strings.Join(errBody.Error.Details.Deleted, ",") != "a1" || len(errBody.Error.Details.Rows) != 1 || errBody.Error.Details.Rows[0]["asset_id"] != "used" {
		t.Fatalf("incomplete: %d %s", rec.Code, rec.Body.String())
	}
	last = audits.inserted[len(audits.inserted)-1]
	if ids, _ := last.Metadata["deleted_asset_ids"].([]string); last.Result != "error" || strings.Join(ids, ",") != "a1" {
		t.Fatalf("incomplete audit = %+v", last)
	}
	if bad, _ := last.Metadata["failed_asset_ids"].([]string); strings.Join(bad, ",") != "used" {
		t.Fatalf("incomplete audit failed = %+v", last.Metadata)
	}
	svc.WithAssetUses(uses)

	for _, body := range []string{`{`, `{"asset_ids":["a1"],"action":"delete","x":1}`, `{"asset_ids":["a1"],"action":"purge"}`, `{"asset_ids":[],"action":"delete"}`} {
		n := len(audits.inserted)
		if rec := post(body); rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: %d", body, rec.Code)
		}
		if len(audits.inserted) != n+1 || audits.inserted[n].Result != "error" {
			t.Fatalf("%s: not audited", body)
		}
	}
	svc.WithAssetUses(hUsesErr{})
	if rec := post(`{"asset_ids":["a1"],"action":"delete"}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("lookup error: %d", rec.Code)
	}
	if last := audits.inserted[len(audits.inserted)-1]; last.Result != "error" {
		t.Fatalf("lookup error audit = %+v", last)
	}
}

// lateUses reports "used" as a hero image from its second check on.
type lateUses struct{ calls int }

func (l *lateUses) ListAssetUses(_ context.Context, id, _ string, _ int) ([]domainMedia.AssetUse, error) {
	if id != "used" {
		return nil, nil
	}
	l.calls++
	if l.calls >= 2 {
		return []domainMedia.AssetUse{{Kind: domainMedia.UseHeroBlock, Name: "Late"}}, nil
	}
	return nil, nil
}

type hUsesErr struct{}

func (hUsesErr) ListAssetUses(context.Context, string, string, int) ([]domainMedia.AssetUse, error) {
	return nil, errors.New("db down")
}
