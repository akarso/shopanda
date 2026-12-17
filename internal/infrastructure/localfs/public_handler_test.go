package localfs_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/localfs"
)

func TestPublicHandler_ServesUploadAndHidesPrivate(t *testing.T) {
	t.Parallel()
	s, err := localfs.NewWithSecret(t.TempDir(), "/media", []byte("test-secret-32-bytes-long-enough!"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save("uploads/a/dot.png", strings.NewReader("png-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("uploads/a/favicon.ico", strings.NewReader("ico-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("uploads/a/logo.svg", strings.NewReader("<svg/>")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("uploads/a/Manual v2.pdf", strings.NewReader("%PDF-1.4")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("private/downloads/secret.bin", strings.NewReader("secret-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := s.Save("private/blobs/art.bin", strings.NewReader("art-bytes")); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("GET /media/{path...}", s.PublicHandler())

	ok := httptest.NewRecorder()
	mux.ServeHTTP(ok, httptest.NewRequest(http.MethodGet, "/media/uploads/a/dot.png", nil))
	if ok.Code != http.StatusOK {
		t.Fatalf("public status = %d body=%s", ok.Code, ok.Body.String())
	}
	if got := ok.Body.String(); got != "png-bytes" {
		t.Fatalf("body = %q", got)
	}
	if cc := ok.Header().Get("Cache-Control"); !strings.HasPrefix(cc, "public") {
		t.Fatalf("Cache-Control = %q", cc)
	}

	ico := httptest.NewRecorder()
	mux.ServeHTTP(ico, httptest.NewRequest(http.MethodGet, "/media/uploads/a/favicon.ico", nil))
	if ico.Code != http.StatusOK {
		t.Fatalf("ico status = %d body=%s", ico.Code, ico.Body.String())
	}
	if ct := ico.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/x-icon") {
		t.Fatalf("ico Content-Type = %q", ct)
	}

	svg := httptest.NewRecorder()
	mux.ServeHTTP(svg, httptest.NewRequest(http.MethodGet, "/media/uploads/a/logo.svg", nil))
	if svg.Code != http.StatusOK || svg.Header().Get("Content-Type") != "image/svg+xml" ||
		svg.Header().Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'; sandbox" ||
		svg.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("svg = %d %v", svg.Code, svg.Header())
	}
	if ok.Header().Get("Content-Security-Policy") != "" || ico.Header().Get("Content-Security-Policy") != "" {
		t.Fatal("the SVG policy is for SVG only")
	}
	pdf := httptest.NewRecorder()
	mux.ServeHTTP(pdf, httptest.NewRequest(http.MethodGet, "/media/uploads/a/Manual%20v2.pdf", nil))
	if pdf.Code != http.StatusOK || pdf.Header().Get("Content-Type") != "application/pdf" ||
		pdf.Header().Get("Content-Security-Policy") != "sandbox" ||
		pdf.Header().Get("Content-Disposition") != `inline; filename="Manual v2.pdf"` ||
		pdf.Header().Get("X-Content-Type-Options") != "nosniff" || pdf.Body.String() != "%PDF-1.4" {
		t.Fatalf("pdf = %d %v", pdf.Code, pdf.Header())
	}
	if ok.Header().Get("Content-Disposition") != "" || svg.Header().Get("Content-Disposition") != "" {
		t.Fatal("inline disposition is for PDF only")
	}

	for _, u := range []string{
		"/media/private/downloads/secret.bin",
		"/media/private/blobs/art.bin",
		"/media/missing.png",
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d", u, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "secret-bytes") || strings.Contains(rec.Body.String(), "art-bytes") {
			t.Fatalf("%s leaked private bytes", u)
		}
	}

	escaped := httptest.NewRequest(http.MethodGet, "/media/x", nil)
	escaped.SetPathValue("path", "uploads/../../private/downloads/secret.bin")
	rec := httptest.NewRecorder()
	s.PublicHandler().ServeHTTP(rec, escaped)
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "secret-bytes") {
		t.Fatalf("escaped status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPublicPathPrefix(t *testing.T) {
	t.Parallel()
	secret := []byte("test-secret-32-bytes-long-enough!")
	cases := []struct {
		base string
		want string
	}{
		{base: "/media", want: "/media"},
		{base: "/media/", want: "/media"},
		{base: "https://cdn.example/media", want: ""},
		{base: "/", want: ""},
		{base: "/../admin", want: ""},
	}
	for _, tc := range cases {
		s, err := localfs.NewWithSecret(t.TempDir(), tc.base, secret)
		if err != nil {
			t.Fatal(err)
		}
		if got := s.PublicPathPrefix(); got != tc.want {
			t.Fatalf("base %q prefix = %q, want %q", tc.base, got, tc.want)
		}
	}
}
