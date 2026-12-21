package media

import (
	"context"
	"errors"
	"testing"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
)

type pathFinder struct {
	byPath map[string]*domainMedia.Asset
	err    error
}

func (f pathFinder) FindByPath(_ context.Context, path string) (*domainMedia.Asset, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.byPath[path], nil
}

type baseURLStorage struct{ *mockStorage }

func (baseURLStorage) URL(path string) string { return "https://cdn.example/media/" + path }

func TestURLResolverResolveImageURL(t *testing.T) {
	assets := pathFinder{byPath: map[string]*domainMedia.Asset{
		"uploads/a1/mug.png":              {ID: "a1", Path: "uploads/a1/mug.png", MimeType: "image/png"},
		"uploads/d1/guide.pdf":            {ID: "d1", Path: "uploads/d1/guide.pdf", MimeType: "application/pdf"},
		"private/downloads/p1/manual.pdf": {ID: "p1", Path: "private/downloads/p1/manual.pdf", MimeType: "application/pdf"},
	}}
	r := NewURLResolver(baseURLStorage{&mockStorage{}}, assets)
	ctx := context.Background()

	got, err := r.ResolveImageURL(ctx, "  https://cdn.example/media/uploads/a1/mug.png ")
	if err != nil || got != "a1" {
		t.Fatalf("ResolveImageURL = %q, %v; want a1", got, err)
	}
	for _, raw := range []string{
		"",
		"https://cdn.example/media/uploads/a9/missing.png",
		"https://evil.example/media/uploads/a1/mug.png",
		"https://cdn.example/media/uploads/a1/./mug.png",
		"https://cdn.example/media/private/downloads/p1/manual.pdf",
		"https://cdn.example/media/uploads/d1/guide.pdf",
	} {
		if _, err := r.ResolveImageURL(ctx, raw); !errors.Is(err, ErrImageNotInLibrary) {
			t.Errorf("ResolveImageURL(%q) err = %v; want ErrImageNotInLibrary", raw, err)
		}
	}
}

func TestURLResolverRepoError(t *testing.T) {
	boom := errors.New("db down")
	r := NewURLResolver(baseURLStorage{&mockStorage{}}, pathFinder{err: boom})
	_, err := r.ResolveImageURL(context.Background(), "https://cdn.example/media/uploads/a1/mug.png")
	if !errors.Is(err, boom) || errors.Is(err, ErrImageNotInLibrary) {
		t.Fatalf("err = %v; want wrapped repo error", err)
	}
}

func TestURLResolverResolveDocumentURL(t *testing.T) {
	assets := pathFinder{byPath: map[string]*domainMedia.Asset{
		"uploads/d1/guide.pdf":            {ID: "d1", Path: "uploads/d1/guide.pdf", MimeType: "application/pdf"},
		"uploads/a1/mug.png":              {ID: "a1", Path: "uploads/a1/mug.png", MimeType: "image/png"},
		"private/downloads/p1/manual.pdf": {ID: "p1", Path: "private/downloads/p1/manual.pdf", MimeType: "application/pdf"},
	}}
	r := NewURLResolver(baseURLStorage{&mockStorage{}}, assets)
	ctx := context.Background()
	if got, err := r.ResolveDocumentURL(ctx, " https://cdn.example/media/uploads/d1/guide.pdf "); err != nil || got != "d1" {
		t.Fatalf("ResolveDocumentURL = %q, %v; want d1", got, err)
	}
	for _, raw := range []string{
		"",
		"https://cdn.example/media/uploads/a1/mug.png",
		"https://cdn.example/media/private/downloads/p1/manual.pdf",
		"https://cdn.example/media/uploads/d9/missing.pdf",
		"https://evil.example/media/uploads/d1/guide.pdf",
	} {
		if _, err := r.ResolveDocumentURL(ctx, raw); !errors.Is(err, ErrDocumentNotInLibrary) {
			t.Errorf("ResolveDocumentURL(%q) err = %v; want ErrDocumentNotInLibrary", raw, err)
		}
	}
	boom := errors.New("db down")
	bad := NewURLResolver(baseURLStorage{&mockStorage{}}, pathFinder{err: boom})
	if _, err := bad.ResolveDocumentURL(ctx, "https://cdn.example/media/uploads/d1/guide.pdf"); !errors.Is(err, boom) || errors.Is(err, ErrDocumentNotInLibrary) {
		t.Fatalf("repo error = %v", err)
	}
}
