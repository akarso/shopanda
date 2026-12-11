package media

import (
	"bytes"
	"context"
	"image"
	stdpng "image/png"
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
		{Name: "small", Width: 150, Height: 150, Fit: "cover"}, {Name: "medium", Width: 400, Height: 400, Fit: "contain"}, {Name: "large", Width: 800, Height: 800, Fit: "contain"},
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

// PR-1991: with the original size known, "contain" sizes get their real
// width (no enlarging); "cover" keeps the box width.
func TestImageRenditions_RealWidthsFromOriginalSize(t *testing.T) {
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"tall": {ID: "tall", Path: "uploads/tall/x.jpg", Meta: map[string]interface{}{"width": float64(1600), "height": float64(2000)},
			Thumbnails: map[string]string{"small": "s", "medium": "m", "large": "l"}},
		"tiny": {ID: "tiny", Path: "uploads/tiny/x.jpg", Meta: map[string]interface{}{"width": 300, "height": 200},
			Thumbnails: map[string]string{"small": "s", "medium": "m", "large": "l"}},
	}}
	svc := NewService(&mockStorage{}, repo, event.NewBus(mockLogger{}), mockLogger{})
	svc.SetImageProcessor(&mockProcessor{}, []domainMedia.ThumbnailPreset{
		{Name: "small", Width: 150, Height: 150, Fit: "cover"}, {Name: "medium", Width: 400, Height: 400, Fit: "contain"}, {Name: "large", Width: 800, Height: 800, Fit: "contain"},
	})
	got, err := svc.ImageRenditions(context.Background(), []string{"tall", "tiny"})
	if err != nil {
		t.Fatal(err)
	}
	widths := func(r ImageRenditions) map[string]int {
		out := map[string]int{}
		for _, s := range r.Sizes {
			out[s.Name] = s.Width
		}
		return out
	}
	if w := widths(got["tall"]); w["small"] != 150 || w["medium"] != 320 || w["large"] != 640 || got["tall"].Width != 1600 || got["tall"].Height != 2000 {
		t.Fatalf("tall: %+v %+v", w, got["tall"])
	}
	if w := widths(got["tiny"]); w["medium"] != 300 || w["large"] != 300 || got["tiny"].Width != 300 {
		t.Fatalf("tiny: %+v", w)
	}
}

type batchAssetRepo struct {
	mockAssetRepo
	batchCalls int
}

func (b *batchAssetRepo) FindByIDs(_ context.Context, ids []string) ([]domainMedia.Asset, error) {
	b.batchCalls++
	out := []domainMedia.Asset{}
	for _, id := range ids {
		if a := b.findByID[id]; a != nil {
			out = append(out, *a)
		}
	}
	return out, nil
}

func (b *batchAssetRepo) FindByID(context.Context, string) (*domainMedia.Asset, error) {
	panic("ImageRenditions must use FindByIDs when the repo has it")
}

func TestImageRenditions_UsesBatchRead(t *testing.T) {
	repo := &batchAssetRepo{mockAssetRepo: mockAssetRepo{findByID: map[string]*domainMedia.Asset{
		"a": {ID: "a", Path: "uploads/a/x.jpg"}, "b": {ID: "b", Path: "uploads/b/x.jpg"},
	}}}
	svc := NewService(&mockStorage{}, repo, event.NewBus(mockLogger{}), mockLogger{})
	got, err := svc.ImageRenditions(context.Background(), []string{"a", "b", "a", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if repo.batchCalls != 1 || len(got) != 2 {
		t.Fatalf("batch calls = %d, got = %+v", repo.batchCalls, got)
	}
}

// PR-1991: upload records the original pixel size for srcset widths.
func TestUpload_RecordsImageSize(t *testing.T) {
	var png bytes.Buffer
	if err := stdpng.Encode(&png, image.NewRGBA(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	repo := &mockAssetRepo{}
	svc := NewService(&mockStorage{name: "test"}, repo, event.NewBus(mockLogger{}), mockLogger{})
	result, err := svc.Upload(context.Background(), UploadInput{Filename: "x.png", File: bytes.NewReader(png.Bytes())})
	if err != nil {
		t.Fatal(err)
	}
	if result.Asset.Meta[MetaWidth] != 30 || result.Asset.Meta[MetaHeight] != 20 {
		t.Fatalf("meta = %+v", result.Asset.Meta)
	}
}
