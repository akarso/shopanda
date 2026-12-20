package admin_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

func uploadFile(t *testing.T, h http.Handler, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	part.Write(data)
	w.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/media/upload", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// PR-1962b: an SVG is stored sanitised, and the audit entry says so.
func TestMediaHandler_Upload_SVG(t *testing.T) {
	logs := &recordingAuditLogger{}
	handler := admin.NewMediaHandlerWithAuditor(newTestMediaService(), adminapp.NewAuditor(logs)).Upload()

	rec := uploadFile(t, handler, "logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 5" onload="x()"><script>x()</script><path d="M0 0"/></svg>`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Data struct {
			MimeType string                 `json:"mime_type"`
			Filename string                 `json:"filename"`
			Meta     map[string]interface{} `json:"meta"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Data.MimeType != "image/svg+xml" || got.Data.Filename != "logo.svg" {
		t.Fatalf("asset = %+v (%s)", got.Data, rec.Body.String())
	}
	f := logs.last(t)
	if f["detail_sanitized"] != true || f["detail_removed"] != 2 || f["detail_filename"] != "logo.svg" {
		t.Fatalf("audit = %v", f)
	}

	rec = uploadFile(t, handler, "photo.jpg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00})
	if rec.Code != http.StatusCreated {
		t.Fatalf("jpeg status = %d", rec.Code)
	}
	if f := logs.last(t); f["detail_sanitized"] != nil || f["detail_removed"] != nil {
		t.Fatalf("a bitmap is not marked sanitised: %v", f)
	}

	for name, data := range map[string][]byte{
		"evil.svg": []byte(`<html><script>alert(1)</script></html>`),
		"x.svg":    []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
	} {
		rec = uploadFile(t, handler, name, data)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d %s", name, rec.Code, rec.Body.String())
		}
		if f := logs.last(t); f["result"] != "error" {
			t.Fatalf("%s: audit = %v", name, f)
		}
	}
}

// PR-1962c: a public PDF is accepted by the upload route.
func TestMediaHandler_Upload_PDF(t *testing.T) {
	handler := admin.NewMediaHandler(newTestMediaService()).Upload()
	rec := uploadFile(t, handler, "Manual.PDF", []byte("%PDF-1.7\n"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Data struct {
			MimeType string `json:"mime_type"`
			Filename string `json:"filename"`
			Path     string `json:"path"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Data.MimeType != "application/pdf" || got.Data.Filename != "Manual.pdf" {
		t.Fatalf("asset = %+v %v", got.Data, err)
	}
	if rec := uploadFile(t, handler, "photo.pdf", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("renamed JPEG: %d", rec.Code)
	}
}
