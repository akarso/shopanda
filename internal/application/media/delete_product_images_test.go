package media

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/catalog"
	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
)

type fakeProductImages struct {
	products      []catalog.Product
	err           error
	gotID, gotURL string
	gotLimit      int
}

func (f *fakeProductImages) ListUsingImage(_ context.Context, assetID, url string, limit int) ([]catalog.Product, error) {
	f.gotID, f.gotURL, f.gotLimit = assetID, url, limit
	if f.err != nil {
		return nil, f.err
	}
	if len(f.products) > limit {
		return f.products[:limit], nil
	}
	return f.products, nil
}

func deleteSvc(t *testing.T, images productImageUsage) (*Service, *mockStorage, *mockAssetRepo) {
	t.Helper()
	asset, err := domainMedia.NewAsset("asset-1", "uploads/asset-1/photo.jpg", "photo.jpg", "image/jpeg", 12)
	if err != nil {
		t.Fatalf("NewAsset: %v", err)
	}
	storage := &mockStorage{name: "test"}
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{"asset-1": &asset}}
	svc := NewService(storage, repo, event.NewBus(mockLogger{}), mockLogger{}).
		WithAssetAttachments(mockAssetAttachments{}).
		WithAssetGrants(mockAssetGrants{}).
		WithAssetUses(&fakeAssetUses{})
	if images != nil {
		svc = svc.WithProductImages(images)
	}
	return svc, storage, repo
}

func products(n int) []catalog.Product {
	out := make([]catalog.Product, n)
	for i := range out {
		out[i] = catalog.Product{ID: fmt.Sprint("p", i), Name: fmt.Sprint("Mug ", i), Slug: fmt.Sprint("mug-", i)}
	}
	return out
}

// PR-2124: a media file shown as a product's featured or gallery image cannot
// be deleted; the error names the products.
func TestDelete_UsedByProductImagesRejected(t *testing.T) {
	images := &fakeProductImages{products: products(2)}
	svc, storage, repo := deleteSvc(t, images)
	err := svc.Delete(context.Background(), "asset-1")
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	want := "media file is used as a product image: Mug 0 (mug-0), Mug 1 (mug-1); remove it from those products first"
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Message != want {
		t.Fatalf("message = %v, want %q", err, want)
	}
	if images.gotID != "asset-1" || images.gotURL != "/media/uploads/asset-1/photo.jpg" {
		t.Fatalf("lookup = %q %q", images.gotID, images.gotURL)
	}
	if len(storage.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatalf("deleted storage=%v repo=%v, want none", storage.deleted, repo.deleted)
	}
}

func TestDelete_UsedByManyProductsListsTen(t *testing.T) {
	svc, _, _ := deleteSvc(t, &fakeProductImages{products: products(12)})
	err := svc.Delete(context.Background(), "asset-1")
	if err == nil || !strings.Contains(err.Error(), "Mug 9 (mug-9) and more;") || strings.Contains(err.Error(), "mug-10") {
		t.Fatalf("message = %v, want ten products and \"and more\"", err)
	}
}

func TestDelete_ProductImageCheckFailsClosed(t *testing.T) {
	for name, images := range map[string]productImageUsage{
		"not wired":    nil,
		"lookup error": &fakeProductImages{err: errors.New("db down")},
	} {
		t.Run(name, func(t *testing.T) {
			svc, storage, repo := deleteSvc(t, images)
			if err := svc.Delete(context.Background(), "asset-1"); err == nil {
				t.Fatal("Delete succeeded, want error")
			}
			if len(storage.deleted) != 0 || len(repo.deleted) != 0 {
				t.Fatalf("deleted storage=%v repo=%v, want none", storage.deleted, repo.deleted)
			}
		})
	}
}

func TestDelete_UnusedByProductsAllowed(t *testing.T) {
	svc, _, repo := deleteSvc(t, &fakeProductImages{})
	if err := svc.Delete(context.Background(), "asset-1"); err != nil || len(repo.deleted) != 1 {
		t.Fatalf("Delete = %v, deleted %v", err, repo.deleted)
	}
}
