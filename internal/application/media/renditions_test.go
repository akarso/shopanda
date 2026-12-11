package media

import (
	"context"
	"testing"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/event"
)

// PR-1990: the storefront reads stored sizes by asset id.
func TestImageRenditions_ReturnsSizesSkipsPrivateAndUnknown(t *testing.T) {
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"a1": {ID: "a1", Path: "uploads/a1/x.jpg", Thumbnails: map[string]string{
			"large":       "uploads/a1/large/x.jpg",
			"small":       "uploads/a1/small/x.jpg",
			"small_webp":  "uploads/a1/small/x.webp",
			"legacy_crop": "uploads/a1/legacy_crop/x.jpg",
		}},
		"priv": {ID: "priv", Path: "private/downloads/priv/x.pdf"},
	}}
	svc := NewService(&mockStorage{}, repo, event.NewBus(mockLogger{}), mockLogger{})
	svc.SetImageProcessor(&mockProcessor{}, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150}, {Name: "medium", Width: 400}, {Name: "large", Width: 800},
	})

	got, err := svc.ImageRenditions(context.Background(), []string{"a1", " a1 ", "", "missing", "priv"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d assets, want only a1: %+v", len(got), got)
	}
	a1 := got["a1"]
	if a1.URL != "/media/uploads/a1/x.jpg" {
		t.Fatalf("URL = %q", a1.URL)
	}
	want := []Rendition{
		{Name: "small", URL: "/media/uploads/a1/small/x.jpg", Width: 150},
		{Name: "large", URL: "/media/uploads/a1/large/x.jpg", Width: 800},
		{Name: "legacy_crop", URL: "/media/uploads/a1/legacy_crop/x.jpg", Width: 0},
	}
	if len(a1.Sizes) != len(want) {
		t.Fatalf("sizes = %+v", a1.Sizes)
	}
	for i := range want {
		if a1.Sizes[i] != want[i] {
			t.Fatalf("sizes[%d] = %+v, want %+v", i, a1.Sizes[i], want[i])
		}
	}
	if a1.Size("large") != "/media/uploads/a1/large/x.jpg" || a1.Size("medium") != "" {
		t.Fatalf("Size lookup: large=%q medium=%q", a1.Size("large"), a1.Size("medium"))
	}
}
