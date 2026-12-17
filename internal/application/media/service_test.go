package media

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	domainDownload "github.com/akarso/shopanda/internal/domain/download"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

// --- mocks ---

type mockStorage struct {
	name     string
	saveErr  error
	delErr   error
	saved    map[string]bool
	deleted  []string
	onDelete func(path string)
}

func (m *mockStorage) Name() string { return m.name }
func (m *mockStorage) Save(path string, r io.Reader) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	if m.saved == nil {
		m.saved = make(map[string]bool)
	}
	// Drain the reader so countingReader records bytes.
	io.Copy(io.Discard, r)
	m.saved[path] = true
	return nil
}
func (m *mockStorage) Delete(path string) error {
	if m.onDelete != nil {
		m.onDelete(path)
	}
	m.deleted = append(m.deleted, path)
	return m.delErr
}
func (m *mockStorage) URL(path string) string { return "/media/" + path }

type mockAssetRepo struct {
	saveErr   error
	saved     []*domainMedia.Asset
	assets    []domainMedia.Asset
	findByID  map[string]*domainMedia.Asset
	deleteErr error
	deleted   []string
	onDelete  func(id string)
}

func (m *mockAssetRepo) Save(_ context.Context, a *domainMedia.Asset) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	m.saved = append(m.saved, a)
	return nil
}

func (m *mockAssetRepo) FindByID(_ context.Context, id string) (*domainMedia.Asset, error) {
	if m.findByID == nil {
		return nil, nil
	}
	return m.findByID[id], nil
}

func (m *mockAssetRepo) List(_ context.Context, _ domainMedia.ListFilter) ([]domainMedia.Asset, error) {
	return m.assets, nil
}

func (m *mockAssetRepo) Delete(_ context.Context, id string) error {
	if m.deleteErr != nil {
		return m.deleteErr
	}
	if m.onDelete != nil {
		m.onDelete(id)
	}
	m.deleted = append(m.deleted, id)
	return nil
}

type mockLogger struct{}

func (mockLogger) Info(_ string, _ map[string]interface{})           {}
func (mockLogger) Warn(_ string, _ map[string]interface{})           {}
func (mockLogger) Error(_ string, _ error, _ map[string]interface{}) {}

type capturingLogger struct {
	errors []string
	warns  []string
}

func (c *capturingLogger) Info(_ string, _ map[string]interface{})   {}
func (c *capturingLogger) Warn(evt string, _ map[string]interface{}) { c.warns = append(c.warns, evt) }
func (c *capturingLogger) Error(evt string, _ error, _ map[string]interface{}) {
	c.errors = append(c.errors, evt)
}

// --- tests ---

// jpegHeader is a minimal JPEG file header (SOI + APP0 marker).
var jpegHeader = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}

// pdfHeader is enough for http.DetectContentType → application/pdf.
var pdfHeader = []byte("%PDF-1.4\n")

// zipHeader is a minimal local-file ZIP header (PK\x03\x04…).
var zipHeader = append([]byte{0x50, 0x4B, 0x03, 0x04}, make([]byte, 26)...)

func TestUpload(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "test.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Asset.Filename != "test.jpg" {
		t.Errorf("filename = %q, want %q", result.Asset.Filename, "test.jpg")
	}
	if result.Asset.MimeType != "image/jpeg" {
		t.Errorf("mime_type = %q, want %q", result.Asset.MimeType, "image/jpeg")
	}
	if result.Asset.Size != int64(len(jpegHeader)) {
		t.Errorf("size = %d, want %d", result.Asset.Size, len(jpegHeader))
	}
	if result.URL == "" {
		t.Error("url is empty")
	}
	if len(storage.saved) != 1 {
		t.Errorf("saved files = %d, want 1", len(storage.saved))
	}
	if len(repo.saved) != 1 {
		t.Errorf("saved assets = %d, want 1", len(repo.saved))
	}
}

func TestUpload_PrivateDownload(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename:        "guide.jpg",
		File:            bytes.NewReader(jpegHeader),
		PrivateDownload: true,
	})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if !domainMedia.IsPrivateDownloadsPath(result.Asset.Path) {
		t.Fatalf("path = %q, want under %s", result.Asset.Path, domainMedia.PrivateDownloadsPrefix)
	}
	found := false
	for path := range storage.saved {
		if domainMedia.IsPrivateDownloadsPath(path) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("storage.saved = %#v, want private/downloads/ key", storage.saved)
	}
}

func TestUpload_PrivateDownload_PDF(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})
	svc.SetImageProcessor(&mockProcessor{}, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename:        "guide.pdf",
		File:            bytes.NewReader(pdfHeader),
		PrivateDownload: true,
	})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if result.Asset.MimeType != "application/pdf" {
		t.Fatalf("MimeType = %q, want application/pdf", result.Asset.MimeType)
	}
	if !domainMedia.IsPrivateDownloadsPath(result.Asset.Path) {
		t.Fatalf("path = %q, want under %s", result.Asset.Path, domainMedia.PrivateDownloadsPrefix)
	}
	if len(result.Thumbnails) != 0 {
		t.Fatalf("Thumbnails = %v, want none for non-image private download", result.Thumbnails)
	}
	if len(storage.saved) != 1 {
		t.Fatalf("saved = %d, want 1 (no resize outputs)", len(storage.saved))
	}
}

func TestUpload_PrivateDownload_ZIP(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename:        "pack.zip",
		File:            bytes.NewReader(zipHeader),
		PrivateDownload: true,
	})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if result.Asset.MimeType != "application/zip" {
		t.Fatalf("MimeType = %q, want application/zip", result.Asset.MimeType)
	}
	if !domainMedia.IsPrivateDownloadsPath(result.Asset.Path) {
		t.Fatalf("path = %q, want under %s", result.Asset.Path, domainMedia.PrivateDownloadsPrefix)
	}
}

// PR-1962c: a public PDF is a document: stored as-is under uploads/, with
// a .pdf name, and no thumbnails.
func TestUpload_PublicPDF(t *testing.T) {
	storage := &mockStorage{name: "test"}
	svc := NewService(storage, &mockAssetRepo{}, event.NewBus(mockLogger{}), mockLogger{})
	svc.SetImageProcessor(&mockProcessor{}, []domainMedia.ThumbnailPreset{{Name: "small", Width: 150, Height: 150, Fit: "cover"}})
	for name, want := range map[string]string{"guide.pdf": "guide.pdf", "Guide.PDF": "Guide.pdf", "manual.png": "manual.pdf", "manual": "manual.pdf"} {
		storage.saved = nil
		res, err := svc.Upload(context.Background(), UploadInput{Filename: name, File: bytes.NewReader(pdfHeader)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		a := res.Asset
		if a.MimeType != "application/pdf" || a.Filename != want || !strings.HasPrefix(a.Path, "uploads/") || !strings.HasSuffix(a.Path, "/"+want) {
			t.Fatalf("%s: %q %q %q", name, a.MimeType, a.Filename, a.Path)
		}
		if len(res.Thumbnails) != 0 || len(storage.saved) != 1 || res.Sanitized {
			t.Fatalf("%s: thumbnails %v saved %v", name, res.Thumbnails, storage.saved)
		}
	}
	for _, name := range []string{"photo.pdf", "photo.PDF"} {
		_, err := svc.Upload(context.Background(), UploadInput{Filename: name, File: bytes.NewReader(jpegHeader)})
		if !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "named .pdf but is not a PDF") {
			t.Fatalf("%s: a renamed non-PDF: %v", name, err)
		}
	}
}

func TestUpload_FileLimits(t *testing.T) {
	big := func(head []byte, n int) []byte {
		return append(append([]byte{}, head...), make([]byte, n-len(head))...)
	}
	storage := &mockStorage{name: "test"}
	svc := NewService(storage, &mockAssetRepo{}, event.NewBus(mockLogger{}), mockLogger{})
	if _, err := svc.Upload(context.Background(), UploadInput{Filename: "a.pdf", File: bytes.NewReader(big(pdfHeader, 5000))}); err != nil {
		t.Fatalf("no limits set: %v", err)
	}
	svc.SetFileLimits(100, 1000)
	for _, c := range []struct {
		name    string
		data    []byte
		private bool
		err     string
	}{
		{"a.pdf", big(pdfHeader, 1000), false, ""},
		{"a.pdf", big(pdfHeader, 1001), false, "PDF files may be at most 1000 bytes"},
		{"a.pdf", big(pdfHeader, 1001), true, "PDF files may be at most 1000 bytes"},
		{"a.jpg", big(jpegHeader, 100), false, ""},
		{"a.jpg", big(jpegHeader, 101), false, "file exceeds maximum upload size of 100 bytes"},
		{"a.zip", big(zipHeader, 101), true, "file exceeds maximum upload size of 100 bytes"},
		{"a.pdf", big(pdfHeader, 500), true, ""},
	} {
		_, err := svc.Upload(context.Background(), UploadInput{Filename: c.name, File: bytes.NewReader(c.data), PrivateDownload: c.private})
		if c.err == "" && err != nil || c.err != "" && (!apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s %d private=%v: %v, want %q", c.name, len(c.data), c.private, err, c.err)
		}
	}
	// A PDF limit below the general one holds only PDFs.
	svc.SetFileLimits(1000, 100)
	if _, err := svc.Upload(context.Background(), UploadInput{Filename: "b.jpg", File: bytes.NewReader(big(jpegHeader, 500))}); err != nil {
		t.Errorf("jpeg 500 under a 100-byte PDF limit: %v", err)
	}
	if _, err := svc.Upload(context.Background(), UploadInput{Filename: "b.pdf", File: bytes.NewReader(big(pdfHeader, 101))}); err == nil || !strings.Contains(err.Error(), "at most 100 bytes") {
		t.Errorf("pdf 101 under a 100-byte PDF limit: %v", err)
	}
}

// icoHeader is the ICONDIR magic http.DetectContentType maps to image/x-icon.
var icoHeader = []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}

func TestUpload_ICO(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})
	svc.SetImageProcessor(&mockProcessor{}, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "favicon.ico",
		File:     bytes.NewReader(icoHeader),
	})
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if result.Asset.MimeType != "image/x-icon" {
		t.Fatalf("MimeType = %q, want image/x-icon", result.Asset.MimeType)
	}
	if len(result.Thumbnails) != 0 {
		t.Fatalf("Thumbnails = %v, want none for ico", result.Thumbnails)
	}
	if len(storage.saved) != 1 {
		t.Fatalf("saved = %d, want 1 (no resize outputs)", len(storage.saved))
	}
}

func TestUpload_UnsupportedMimeType(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	_, err := svc.Upload(context.Background(), UploadInput{
		Filename: "test.exe",
		File:     bytes.NewReader([]byte("plain text content, not an image")),
	})
	if err == nil {
		t.Fatal("expected error for unsupported mime type")
	}
	if len(storage.saved) != 0 {
		t.Error("file should not be saved for unsupported type")
	}
}

func TestUpload_StorageSaveFails(t *testing.T) {
	storage := &mockStorage{name: "test", saveErr: errors.New("disk full")}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	_, err := svc.Upload(context.Background(), UploadInput{
		Filename: "test.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err == nil {
		t.Fatal("expected error when storage fails")
	}
	if len(repo.saved) != 0 {
		t.Error("asset should not be persisted when storage fails")
	}
}

func TestUpload_PersistFails(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{saveErr: errors.New("db error")}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	_, err := svc.Upload(context.Background(), UploadInput{
		Filename: "test.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err == nil {
		t.Fatal("expected error when persist fails")
	}
	if len(storage.deleted) != 1 {
		t.Errorf("should clean up stored file on persist failure, deleted = %d", len(storage.deleted))
	}
}

func TestUpload_PersistFails_DeleteAlsoFails(t *testing.T) {
	storage := &mockStorage{name: "test", delErr: errors.New("rm failed")}
	repo := &mockAssetRepo{saveErr: errors.New("db error")}
	log := &capturingLogger{}
	bus := event.NewBus(log)
	svc := NewService(storage, repo, bus, log)

	_, err := svc.Upload(context.Background(), UploadInput{
		Filename: "test.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err == nil {
		t.Fatal("expected error when persist fails")
	}
	if len(log.errors) != 1 {
		t.Fatalf("expected 1 logged error, got %d", len(log.errors))
	}
	if log.errors[0] != "media: rollback delete failed" {
		t.Errorf("logged error = %q, want %q", log.errors[0], "media: rollback delete failed")
	}
}

func TestList(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	asset.Thumbnails["small"] = "uploads/asset-1/small/photo.jpg"
	repo := &mockAssetRepo{assets: []domainMedia.Asset{asset}}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	views, err := svc.List(context.Background(), domainMedia.ListFilter{Limit: 20})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(views) != 1 {
		t.Fatalf("len = %d, want 1", len(views))
	}
	if views[0].URL != "/media/uploads/asset-1/photo.jpg" {
		t.Fatalf("url = %q", views[0].URL)
	}
	if views[0].Thumbnails["small"] != "/media/uploads/asset-1/small/photo.jpg" {
		t.Fatalf("thumb url = %q", views[0].Thumbnails["small"])
	}
}

type mockAssetAttachments struct {
	count int
	err   error
}

func (m mockAssetAttachments) CountByAssetID(context.Context, string) (int, error) {
	return m.count, m.err
}

type mockAssetGrants struct {
	count int
	err   error
}

func (m mockAssetGrants) CountByAssetID(context.Context, string) (int, error) {
	return m.count, m.err
}

// trackingGrantGate tracks expired-row purge so tests can assert history
// survives a rejected Delete (live grants still present).
type trackingGrantGate struct {
	live    int
	expired int
	purged  int
}

func (g *trackingGrantGate) CountByAssetID(context.Context, string) (int, error) {
	return g.live, nil
}

func (g *trackingGrantGate) DeleteExpiredOrRevokedByAssetID(context.Context, string) (int, error) {
	n := g.expired
	g.purged += n
	g.expired = 0
	return n, nil
}

// txGrantGate implements grantTXBinder for the preferred TX purge path.
// Rollback restores expired rows via mediaFakeTx hooks.
type txGrantGate struct {
	mu              sync.Mutex
	live            int
	expired         int
	snapshotExpired int
}

func (g *txGrantGate) CountByAssetID(context.Context, string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.live, nil
}

func (g *txGrantGate) DeleteExpiredOrRevokedByAssetID(context.Context, string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.expired
	g.expired = 0
	return n, nil
}

func (g *txGrantGate) BindsTx() bool { return true }

func (g *txGrantGate) WithTxRepository(tx *sql.Tx) domainDownload.Repository {
	g.mu.Lock()
	g.snapshotExpired = g.expired
	snap := g.snapshotExpired
	g.mu.Unlock()
	mediaTxOnRollback(func() {
		g.mu.Lock()
		g.expired = snap
		g.mu.Unlock()
	})
	return g
}

var _ domainDownload.Repository = (*txGrantGate)(nil)

func (g *txGrantGate) Insert(context.Context, *domainDownload.DownloadGrant) error {
	return nil
}
func (g *txGrantGate) Update(context.Context, *domainDownload.DownloadGrant) error {
	return nil
}
func (g *txGrantGate) UpdateCount(context.Context, string, int, int) error { return nil }
func (g *txGrantGate) ClaimDownload(context.Context, string, string) (*domainDownload.DownloadGrant, error) {
	return nil, domainDownload.ErrCountConflict
}
func (g *txGrantGate) FindByID(context.Context, string) (*domainDownload.DownloadGrant, error) {
	return nil, nil
}
func (g *txGrantGate) FindByOrderItemAndAsset(context.Context, string, string) (*domainDownload.DownloadGrant, error) {
	return nil, nil
}
func (g *txGrantGate) ListByCustomerID(context.Context, string) ([]domainDownload.DownloadGrant, error) {
	return nil, nil
}
func (g *txGrantGate) ListByOrderItemID(context.Context, string) ([]domainDownload.DownloadGrant, error) {
	return nil, nil
}

type txAssetRepo struct {
	*mockAssetRepo
}

func (r *txAssetRepo) WithTx(*sql.Tx) domainMedia.AssetRepository { return r }

var (
	mediaFakeTxOnce   sync.Once
	mediaFakeTxDBConn *sql.DB
	mediaTxHookMu     sync.Mutex
	mediaTxHooks      []func()
)

func init() {
	sql.Register("shopanda-media-fake-tx", mediaFakeTxDriver{})
}

type mediaFakeTxDriver struct{}

func (mediaFakeTxDriver) Open(string) (driver.Conn, error) { return mediaFakeTxConn{}, nil }

type mediaFakeTxConn struct{}

func (mediaFakeTxConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (mediaFakeTxConn) Close() error                        { return nil }
func (mediaFakeTxConn) Begin() (driver.Tx, error)           { return mediaFakeTx{}, nil }

type mediaFakeTx struct{}

func (mediaFakeTx) Commit() error {
	mediaTxHookMu.Lock()
	mediaTxHooks = nil
	mediaTxHookMu.Unlock()
	return nil
}

func (mediaFakeTx) Rollback() error {
	mediaTxHookMu.Lock()
	hooks := mediaTxHooks
	mediaTxHooks = nil
	mediaTxHookMu.Unlock()
	for _, h := range hooks {
		h()
	}
	return nil
}

func mediaTxOnRollback(h func()) {
	mediaTxHookMu.Lock()
	mediaTxHooks = append(mediaTxHooks, h)
	mediaTxHookMu.Unlock()
}

func mediaFakeTxDB() *sql.DB {
	mediaFakeTxOnce.Do(func() {
		db, err := sql.Open("shopanda-media-fake-tx", "")
		if err != nil {
			panic(err)
		}
		mediaFakeTxDBConn = db
	})
	return mediaFakeTxDBConn
}

func TestDelete_NilAttachmentsFailsClosed(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})

	err = svc.Delete(context.Background(), "asset-1")
	if !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("err = %v, want internal fail-closed when counter nil", err)
	}
	if len(storage.deleted) != 0 {
		t.Fatalf("storage deleted = %#v, want none when counter nil", storage.deleted)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("repo deleted = %#v, want none when counter nil", repo.deleted)
	}
}

func TestDelete_NilGrantsFailsClosed(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{count: 0})

	err = svc.Delete(context.Background(), "asset-1")
	if !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("err = %v, want internal fail-closed when grant counter nil", err)
	}
	if len(storage.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatalf("deleted when grant counter nil: storage=%#v repo=%#v", storage.deleted, repo.deleted)
	}
}

func TestDelete_AttachedDownloadableRejected(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{count: 1}).
		WithAssetGrants(mockAssetGrants{count: 0})

	err = svc.Delete(context.Background(), "asset-1")
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err = %v, want validation", err)
	}
	if len(storage.deleted) != 0 {
		t.Fatalf("storage deleted = %#v, want none before reject", storage.deleted)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("repo deleted = %#v, want none", repo.deleted)
	}
}

func TestDelete_ZeroAttachmentsAllows(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	asset.Thumbnails["small"] = "uploads/asset-1/small/photo.jpg"
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{count: 0}).
		WithProductImages(&fakeProductImages{}).
		WithAssetUses(&fakeAssetUses{}).
		WithAssetGrants(mockAssetGrants{count: 0})

	if err := svc.Delete(context.Background(), "asset-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != "asset-1" {
		t.Fatalf("deleted ids = %#v", repo.deleted)
	}
	if len(storage.deleted) != 2 {
		t.Fatalf("deleted paths = %d, want 2", len(storage.deleted))
	}
}

func TestDelete_DeletesAssetRowBeforeBlob(t *testing.T) {
	var order []string
	storage := &mockStorage{name: "test", onDelete: func(path string) {
		order = append(order, "blob:"+path)
	}}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	repo := &mockAssetRepo{
		findByID: map[string]*domainMedia.Asset{"asset-1": &asset},
		onDelete: func(id string) {
			order = append(order, "row:"+id)
		},
	}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{count: 0}).
		WithProductImages(&fakeProductImages{}).
		WithAssetUses(&fakeAssetUses{}).
		WithAssetGrants(mockAssetGrants{count: 0})

	if err := svc.Delete(context.Background(), "asset-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if len(order) < 2 || order[0] != "row:asset-1" || !strings.HasPrefix(order[1], "blob:") {
		t.Fatalf("order = %#v, want row then blob", order)
	}
}

func TestDelete_LiveGrantRejects_PreservesExpiredRows(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	grants := &trackingGrantGate{live: 1, expired: 2}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{count: 0}).
		WithProductImages(&fakeProductImages{}).
		WithAssetUses(&fakeAssetUses{}).
		WithAssetGrants(grants)

	err = svc.Delete(context.Background(), "asset-1")
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err = %v, want validation for live grant", err)
	}
	if grants.expired != 2 || grants.purged != 0 {
		t.Fatalf("expired=%d purged=%d, want expired history preserved (no purge)", grants.expired, grants.purged)
	}
	if len(repo.deleted) != 0 || len(storage.deleted) != 0 {
		t.Fatalf("delete must not proceed: repo=%#v storage=%#v", repo.deleted, storage.deleted)
	}
}

func TestDelete_LiveGrantInTx_RollsBackPurge(t *testing.T) {
	storage := &mockStorage{name: "test"}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	repo := &txAssetRepo{mockAssetRepo: &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}}
	grants := &txGrantGate{live: 1, expired: 3}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{count: 0}).
		WithProductImages(&fakeProductImages{}).
		WithAssetUses(&fakeAssetUses{}).
		WithAssetGrants(grants).
		WithTxStarter(mediaFakeTxDB())

	err = svc.Delete(context.Background(), "asset-1")
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err = %v, want validation for live grant", err)
	}
	grants.mu.Lock()
	expired := grants.expired
	grants.mu.Unlock()
	if expired != 3 {
		t.Fatalf("expired=%d after rejected Delete, want 3 (TX rolled back purge)", expired)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("asset row deleted=%#v, want none", repo.deleted)
	}
}

func TestDelete_BlobFailureAfterRowDelete_PublishesEventReturnsNil(t *testing.T) {
	storage := &mockStorage{name: "test", delErr: errors.New("s3 unavailable")}
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	asset.Thumbnails["small"] = "uploads/asset-1/small/photo.jpg"
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	log := &capturingLogger{}
	bus := event.NewBus(log)
	var published int
	bus.On(domainMedia.EventAssetDeleted, func(_ context.Context, evt event.Event) error {
		published++
		return nil
	})
	svc := NewService(storage, repo, bus, log).
		WithAssetAttachments(mockAssetAttachments{count: 0}).
		WithProductImages(&fakeProductImages{}).
		WithAssetUses(&fakeAssetUses{}).
		WithAssetGrants(mockAssetGrants{count: 0})

	if err := svc.Delete(context.Background(), "asset-1"); err != nil {
		t.Fatalf("Delete = %v, want nil after completed unlist", err)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != "asset-1" {
		t.Fatalf("repo deleted = %#v, want asset row gone", repo.deleted)
	}
	if published != 1 {
		t.Fatalf("EventAssetDeleted published = %d, want 1", published)
	}
	foundBlobWarn := false
	for _, w := range log.warns {
		if strings.Contains(w, "blob delete failed") {
			foundBlobWarn = true
			break
		}
	}
	if !foundBlobWarn {
		t.Fatalf("warns = %#v, want blob delete failure logged", log.warns)
	}
}

// --- mock processor ---

type mockProcessor struct {
	resizeErr   error
	webpErr     error // returned only when MimeType == "image/webp"
	formatErr   error
	called      int
	formatted   int
	resizeMimes []string
}

func (m *mockProcessor) Resize(input io.Reader, opts domainMedia.ResizeOpts) (io.Reader, error) {
	m.called++
	m.resizeMimes = append(m.resizeMimes, opts.MimeType)
	if opts.MimeType == "image/webp" && m.webpErr != nil {
		return nil, m.webpErr
	}
	if m.resizeErr != nil {
		return nil, m.resizeErr
	}
	// Drain input and return a tiny placeholder.
	io.Copy(io.Discard, input)
	return bytes.NewReader([]byte("thumb")), nil
}

func (m *mockProcessor) Format(input io.Reader, mime string, quality int) (io.Reader, error) {
	m.formatted++
	if m.formatErr != nil {
		return nil, m.formatErr
	}
	io.Copy(io.Discard, input)
	return bytes.NewReader([]byte("webp")), nil
}

// --- thumbnail tests ---

func TestUpload_WithThumbnails(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	proc := &mockProcessor{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})
	svc.SetImageProcessor(proc, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
		{Name: "large", Width: 800, Height: 800, Fit: "contain"},
	})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "photo.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if proc.called != 2 {
		t.Errorf("processor called %d times, want 2", proc.called)
	}
	// 1 original + 2 thumbnails = 3 saved files.
	if len(storage.saved) != 3 {
		t.Errorf("saved files = %d, want 3", len(storage.saved))
	}
	if len(result.Thumbnails) != 2 {
		t.Errorf("thumbnail URLs = %d, want 2", len(result.Thumbnails))
	}
	if result.Thumbnails["small"] == "" {
		t.Error("missing thumbnail URL for 'small'")
	}
	if result.Thumbnails["large"] == "" {
		t.Error("missing thumbnail URL for 'large'")
	}
	// Asset should contain thumbnail paths (not URLs).
	if len(result.Asset.Thumbnails) != 2 {
		t.Errorf("asset thumbnails = %d, want 2", len(result.Asset.Thumbnails))
	}
}

func TestUpload_ThumbnailResizeFails(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	proc := &mockProcessor{resizeErr: errors.New("decode error")}
	log := &capturingLogger{}
	bus := event.NewBus(log)
	svc := NewService(storage, repo, bus, log)
	svc.SetImageProcessor(proc, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "photo.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Upload succeeds even if thumbnails fail.
	if result.Asset.ID == "" {
		t.Error("asset ID is empty")
	}
	// Only 1 saved file (original); thumbnail was not saved.
	if len(storage.saved) != 1 {
		t.Errorf("saved files = %d, want 1", len(storage.saved))
	}
	if len(result.Thumbnails) != 0 {
		t.Errorf("thumbnail URLs = %d, want 0", len(result.Thumbnails))
	}
	if len(log.warns) == 0 {
		t.Error("expected warning log for failed thumbnail")
	}
}

func TestUpload_NoProcessor(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})
	// No SetImageProcessor call.

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "photo.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Thumbnails) != 0 {
		t.Errorf("thumbnail URLs = %d, want 0 (no processor)", len(result.Thumbnails))
	}
	// Only original saved.
	if len(storage.saved) != 1 {
		t.Errorf("saved files = %d, want 1", len(storage.saved))
	}
}

func TestUpload_WithWebP(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	proc := &mockProcessor{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})
	svc.SetImageProcessor(proc, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})
	svc.SetWebPConfig(true, 80)

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "photo.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 1 original + 1 thumbnail + 1 WebP = 3 saved.
	if len(storage.saved) != 3 {
		t.Errorf("saved files = %d, want 3", len(storage.saved))
	}
	// Resize called twice: once for JPEG thumbnail, once for WebP variant.
	if proc.called != 2 {
		t.Errorf("resize called %d times, want 2", proc.called)
	}
	if proc.formatted != 0 {
		t.Errorf("format called %d times, want 0", proc.formatted)
	}
	// Verify the second Resize targeted WebP.
	if len(proc.resizeMimes) != 2 || proc.resizeMimes[1] != "image/webp" {
		t.Errorf("resize mimes = %v, want [..., image/webp]", proc.resizeMimes)
	}
	if result.Thumbnails["small"] == "" {
		t.Error("missing thumbnail URL for 'small'")
	}
	if result.Thumbnails["small_webp"] == "" {
		t.Error("missing thumbnail URL for 'small_webp'")
	}
	if len(result.Thumbnails) != 2 {
		t.Errorf("thumbnail URLs = %d, want 2", len(result.Thumbnails))
	}
}

func TestUpload_WebPConversionFails(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	proc := &mockProcessor{webpErr: errors.New("webp encode failed")}
	log := &capturingLogger{}
	bus := event.NewBus(log)
	svc := NewService(storage, repo, bus, log)
	svc.SetImageProcessor(proc, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})
	svc.SetWebPConfig(true, 80)

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "photo.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Upload succeeds; original + JPEG thumbnail saved, WebP skipped.
	if len(storage.saved) != 2 {
		t.Errorf("saved files = %d, want 2", len(storage.saved))
	}
	// Only JPEG thumbnail, no WebP.
	if len(result.Thumbnails) != 1 {
		t.Errorf("thumbnail URLs = %d, want 1", len(result.Thumbnails))
	}
	if result.Thumbnails["small"] == "" {
		t.Error("missing thumbnail URL for 'small'")
	}
	if len(log.warns) == 0 {
		t.Error("expected warning log for failed WebP conversion")
	}
}

func TestUpload_WebPDisabled(t *testing.T) {
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{}
	proc := &mockProcessor{}
	bus := event.NewBus(mockLogger{})
	svc := NewService(storage, repo, bus, mockLogger{})
	svc.SetImageProcessor(proc, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"},
	})
	// WebP not enabled — no SetWebPConfig call.

	result, err := svc.Upload(context.Background(), UploadInput{
		Filename: "photo.jpg",
		File:     bytes.NewReader(jpegHeader),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 1 original + 1 thumbnail, no WebP.
	if len(storage.saved) != 2 {
		t.Errorf("saved files = %d, want 2", len(storage.saved))
	}
	if proc.called != 1 {
		t.Errorf("resize called %d times, want 1", proc.called)
	}
	if proc.formatted != 0 {
		t.Errorf("format called %d times, want 0", proc.formatted)
	}
	if len(result.Thumbnails) != 1 {
		t.Errorf("thumbnail URLs = %d, want 1", len(result.Thumbnails))
	}
}

func TestService_PublicImageURL_RejectsPrivatePath(t *testing.T) {
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"priv": {ID: "priv", Path: "private/downloads/x/y.pdf", Filename: "y.pdf", MimeType: "application/pdf", Size: 1},
	}}
	svc := NewService(&mockStorage{name: "local"}, repo, event.NewBus(mockLogger{}), mockLogger{})
	_, err := svc.PublicImageURL(context.Background(), "priv")
	if err == nil || !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err=%v", err)
	}
}

func TestService_PublicImageURL_RejectsPDF(t *testing.T) {
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"doc": {ID: "doc", Path: "uploads/doc/manual.pdf", Filename: "manual.pdf", MimeType: "application/pdf", Size: 1},
	}}
	svc := NewService(&mockStorage{name: "local"}, repo, event.NewBus(mockLogger{}), mockLogger{})
	_, err := svc.PublicImageURL(context.Background(), "doc")
	if err == nil || !apperror.Is(err, apperror.CodeValidation) || !strings.Contains(err.Error(), "not an image") {
		t.Fatalf("err=%v", err)
	}
}

func TestService_PublicImageURL_OK(t *testing.T) {
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"a1": {ID: "a1", Path: "uploads/a1/logo.png", Filename: "logo.png", MimeType: "image/png", Size: 1},
	}}
	svc := NewService(&mockStorage{name: "local"}, repo, event.NewBus(mockLogger{}), mockLogger{})
	u, err := svc.PublicImageURL(context.Background(), "a1")
	if err != nil || u != "/media/uploads/a1/logo.png" {
		t.Fatalf("u=%q err=%v", u, err)
	}
}
