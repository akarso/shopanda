package media

import (
	"context"
	"errors"
	"testing"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/event"
)

func TestPublicDocuments_PublicPDFsOnly(t *testing.T) {
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"d1":   {ID: "d1", Path: "uploads/d1/manual.pdf", Filename: "manual.pdf", MimeType: "application/pdf", Size: 2048},
		"img":  {ID: "img", Path: "uploads/img/x.png", Filename: "x.png", MimeType: "image/png", Size: 1},
		"priv": {ID: "priv", Path: "private/downloads/priv/x.pdf", Filename: "x.pdf", MimeType: "application/pdf", Size: 1},
	}}
	svc := NewService(&mockStorage{}, repo, event.NewBus(mockLogger{}), mockLogger{})
	got, err := svc.PublicDocuments(context.Background(), []string{"d1", " d1 ", "", "img", "priv", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	want := domainMedia.PublicDocument{ID: "d1", Filename: "manual.pdf", URL: "/media/uploads/d1/manual.pdf", Size: 2048}
	if len(got) != 1 || got["d1"] != want {
		t.Fatalf("got %+v", got)
	}
	empty, err := svc.PublicDocuments(context.Background(), nil)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v, %v", empty, err)
	}
}

func TestPublicDocuments_RepoError(t *testing.T) {
	boom := errors.New("db down")
	svc := NewService(&mockStorage{}, failingFinder{mockAssetRepo: &mockAssetRepo{}, err: boom}, event.NewBus(mockLogger{}), mockLogger{})
	if _, err := svc.PublicDocuments(context.Background(), []string{"d1"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

type failingFinder struct {
	*mockAssetRepo
	err error
}

func (f failingFinder) FindByID(context.Context, string) (*domainMedia.Asset, error) {
	return nil, f.err
}
