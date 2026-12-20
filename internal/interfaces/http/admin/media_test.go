package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	mediaApp "github.com/akarso/shopanda/internal/application/media"
	"github.com/akarso/shopanda/internal/domain/catalog"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/event"
)

// --- mocks (handler-level) ---

type hMockStorage struct{}

func (hMockStorage) Name() string                     { return "test" }
func (hMockStorage) Save(_ string, r io.Reader) error { io.Copy(io.Discard, r); return nil }
func (hMockStorage) Delete(_ string) error            { return nil }
func (hMockStorage) URL(path string) string           { return "/media/" + path }

type hMockAssetRepo struct{}

func (hMockAssetRepo) Save(_ context.Context, _ *domainMedia.Asset) error { return nil }
func (hMockAssetRepo) FindByID(_ context.Context, _ string) (*domainMedia.Asset, error) {
	return nil, nil
}
func (hMockAssetRepo) List(_ context.Context, _ domainMedia.ListFilter) ([]domainMedia.Asset, error) {
	return nil, nil
}
func (hMockAssetRepo) Delete(_ context.Context, _ string) error { return nil }

type hMockLogger struct{}

func (hMockLogger) Info(_ string, _ map[string]interface{})           {}
func (hMockLogger) Warn(_ string, _ map[string]interface{})           {}
func (hMockLogger) Error(_ string, _ error, _ map[string]interface{}) {}

func newTestMediaService() *mediaApp.Service {
	bus := event.NewBus(hMockLogger{})
	return mediaApp.NewService(hMockStorage{}, hMockAssetRepo{}, bus, hMockLogger{})
}

func TestMediaHandler_Upload(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaService())

	// Minimal JPEG header so http.DetectContentType returns image/jpeg.
	jpegHeader := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(jpegHeader)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()

	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
}

func TestMediaHandler_Upload_PrivateDownload(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaService())

	jpegHeader := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="guide.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(jpegHeader); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("private_download", "1"); err != nil {
		t.Fatal(err)
	}
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()

	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	var envelope struct {
		Data struct {
			Path string `json:"path"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v; body = %s", err, rec.Body.String())
	}
	if !domainMedia.IsPrivateDownloadsPath(envelope.Data.Path) {
		t.Fatalf("path = %q, want under %s (private_download=1 → UploadInput.PrivateDownload)", envelope.Data.Path, domainMedia.PrivateDownloadsPrefix)
	}
}

func TestMediaHandler_Upload_MissingFile(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaService())

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", nil)
	rec := httptest.NewRecorder()

	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
}

func TestMediaHandler_Upload_TooLarge(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaService())

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="big.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	// Write just over 10MB to exceed MaxBytesReader limit.
	part.Write(bytes.Repeat([]byte("x"), 10<<20+1))
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()

	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("status = %d, want %d; body = %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
	}
}

// --- mock processor for handler tests ---

type hMockProcessor struct{}

func (hMockProcessor) Resize(_ io.Reader, _ domainMedia.ResizeOpts) (io.Reader, error) {
	return bytes.NewReader([]byte("thumb")), nil
}

func (hMockProcessor) Format(_ io.Reader, _ string, _ int) (io.Reader, error) {
	return bytes.NewReader([]byte("webp")), nil
}

func newTestMediaServiceWithThumbnails() *mediaApp.Service {
	bus := event.NewBus(hMockLogger{})
	svc := mediaApp.NewService(hMockStorage{}, hMockAssetRepo{}, bus, hMockLogger{})
	svc.SetImageProcessor(hMockProcessor{}, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
		{Name: "medium", Width: 400, Height: 400, Fit: "contain"},
	})
	return svc
}

func TestMediaHandler_Upload_WithThumbnails(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaServiceWithThumbnails())

	jpegHeader := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(jpegHeader)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()

	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var envelope struct {
		Data struct {
			Thumbnails map[string]string `json:"thumbnails"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	resp := envelope.Data
	if len(resp.Thumbnails) != 2 {
		t.Fatalf("thumbnails = %d, want 2", len(resp.Thumbnails))
	}
	if resp.Thumbnails["small"] == "" {
		t.Error("missing thumbnail URL for 'small'")
	}
	if resp.Thumbnails["medium"] == "" {
		t.Error("missing thumbnail URL for 'medium'")
	}
}

func newTestMediaServiceWithWebP() *mediaApp.Service {
	bus := event.NewBus(hMockLogger{})
	svc := mediaApp.NewService(hMockStorage{}, hMockAssetRepo{}, bus, hMockLogger{})
	svc.SetImageProcessor(hMockProcessor{}, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})
	svc.SetWebPConfig(true, 80)
	return svc
}

func TestMediaHandler_Upload_WithWebP(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaServiceWithWebP())

	jpegHeader := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(jpegHeader)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	rec := httptest.NewRecorder()

	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var envelope struct {
		Data struct {
			Thumbnails map[string]string `json:"thumbnails"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	resp := envelope.Data
	if resp.Thumbnails["small"] == "" {
		t.Error("missing thumbnail URL for 'small'")
	}
	if resp.Thumbnails["small_webp"] == "" {
		t.Error("missing WebP thumbnail URL for 'small_webp'")
	}
}

type hListAssetRepo struct {
	assets  []domainMedia.Asset
	deleted []string
	filters []domainMedia.ListFilter
}

func (r *hListAssetRepo) Save(_ context.Context, _ *domainMedia.Asset) error { return nil }
func (r *hListAssetRepo) FindByID(_ context.Context, id string) (*domainMedia.Asset, error) {
	for i := range r.assets {
		if r.assets[i].ID == id {
			return &r.assets[i], nil
		}
	}
	return nil, nil
}
func (r *hListAssetRepo) List(_ context.Context, f domainMedia.ListFilter) ([]domainMedia.Asset, error) {
	r.filters = append(r.filters, f)
	return r.assets, nil
}
func (r *hListAssetRepo) Delete(_ context.Context, id string) error {
	r.deleted = append(r.deleted, id)
	return nil
}

type hMockAssetAttachments struct {
	count int
}

func (m hMockAssetAttachments) CountByAssetID(context.Context, string) (int, error) {
	return m.count, nil
}

type hMockAssetGrants struct {
	count int
}

func (m hMockAssetGrants) CountByAssetID(context.Context, string) (int, error) {
	return m.count, nil
}

func TestMediaHandler_List(t *testing.T) {
	bus := event.NewBus(hMockLogger{})
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatal(err)
	}
	repo := &hListAssetRepo{assets: []domainMedia.Asset{asset}}
	handler := admin.NewMediaHandler(mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/media", nil)
	handler.List().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
}

// PR-2113: q searches filenames; trimmed; over 100 characters → 422.
func TestMediaHandler_List_Search(t *testing.T) {
	bus := event.NewBus(hMockLogger{})
	repo := &hListAssetRepo{}
	handler := admin.NewMediaHandler(mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{}))

	rec := httptest.NewRecorder()
	handler.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/media?q=+boot+&offset=24&limit=25", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", rec.Code, rec.Body.String())
	}
	want := domainMedia.ListFilter{Search: "boot", Offset: 24, Limit: 25}
	if len(repo.filters) != 1 || repo.filters[0] != want {
		t.Fatalf("filters = %+v, want %+v", repo.filters, want)
	}

	rec = httptest.NewRecorder()
	handler.List().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/media?q="+strings.Repeat("ż", 101), nil))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("long q: status = %d; body = %s", rec.Code, rec.Body.String())
	}
	if len(repo.filters) != 1 {
		t.Fatalf("long q must not reach the repo: %+v", repo.filters)
	}
}

func TestMediaHandler_Delete(t *testing.T) {
	bus := event.NewBus(hMockLogger{})
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatal(err)
	}
	repo := &hListAssetRepo{assets: []domainMedia.Asset{asset}}
	svc := mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{}).
		WithAssetAttachments(hMockAssetAttachments{count: 0}).
		WithAssetGrants(hMockAssetGrants{count: 0}).
		WithProductImages(hNoProductImages{}).
		WithAssetUses(hNoAssetUses{})
	handler := admin.NewMediaHandler(svc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/media/asset-1", nil)
	req.SetPathValue("assetId", "asset-1")
	handler.Delete().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != "asset-1" {
		t.Fatalf("deleted = %#v", repo.deleted)
	}
}

// --- audit assertions ---

type recordingAuditLogger struct {
	fields []map[string]interface{}
}

func (l *recordingAuditLogger) Info(_ string, f map[string]interface{}) {
	l.fields = append(l.fields, f)
}
func (l *recordingAuditLogger) Warn(_ string, f map[string]interface{}) {
	l.fields = append(l.fields, f)
}
func (l *recordingAuditLogger) Error(_ string, _ error, f map[string]interface{}) {
	l.fields = append(l.fields, f)
}

func (l *recordingAuditLogger) last(t *testing.T) map[string]interface{} {
	t.Helper()
	if len(l.fields) == 0 {
		t.Fatal("expected at least one audit log entry")
	}
	return l.fields[len(l.fields)-1]
}

func withMediaAdminScope(req *http.Request) *http.Request {
	ac := &adminapp.AdminContext{AdminID: "admin-1", StoreID: "store-eu", Language: "en", Currency: "USD"}
	return req.WithContext(ac.WithContext(req.Context()))
}

func assertMediaScopeTriad(t *testing.T, fields map[string]interface{}, action adminapp.AuditAction) {
	t.Helper()
	if fields["action"] != action {
		t.Errorf("audit action = %v, want %v", fields["action"], action)
	}
	if fields["detail_store_id"] != "store-eu" {
		t.Errorf("detail_store_id = %v, want store-eu", fields["detail_store_id"])
	}
	if fields["detail_language"] != "en" {
		t.Errorf("detail_language = %v, want en", fields["detail_language"])
	}
	if fields["detail_currency"] != "USD" {
		t.Errorf("detail_currency = %v, want USD", fields["detail_currency"])
	}
}

func TestMediaHandler_Upload_AuditsScope(t *testing.T) {
	rec0 := &recordingAuditLogger{}
	handler := admin.NewMediaHandlerWithAuditor(newTestMediaService(), adminapp.NewAuditor(rec0))

	jpegHeader := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="photo.jpg"`)
	h.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(jpegHeader)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req = withMediaAdminScope(req)
	rec := httptest.NewRecorder()
	handler.Upload().ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	assertMediaScopeTriad(t, rec0.last(t), adminapp.AuditMediaUpload)
}

func TestMediaHandler_Delete_AuditsScope(t *testing.T) {
	bus := event.NewBus(hMockLogger{})
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatal(err)
	}
	repo := &hListAssetRepo{assets: []domainMedia.Asset{asset}}
	rec0 := &recordingAuditLogger{}
	svc := mediaApp.NewService(hMockStorage{}, repo, bus, hMockLogger{}).
		WithAssetAttachments(hMockAssetAttachments{count: 0}).
		WithAssetGrants(hMockAssetGrants{count: 0}).
		WithProductImages(hNoProductImages{}).
		WithAssetUses(hNoAssetUses{})
	handler := admin.NewMediaHandlerWithAuditor(svc, adminapp.NewAuditor(rec0))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/media/asset-1", nil)
	req.SetPathValue("assetId", "asset-1")
	req = withMediaAdminScope(req)
	handler.Delete().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	assertMediaScopeTriad(t, rec0.last(t), adminapp.AuditMediaDelete)
}

type hNoProductImages struct{}

func (hNoProductImages) ListUsingImage(context.Context, string, string, int) ([]catalog.Product, error) {
	return nil, nil
}

type hNoAssetUses struct{}

func (hNoAssetUses) ListAssetUses(context.Context, string, string, int) ([]domainMedia.AssetUse, error) {
	return nil, nil
}
