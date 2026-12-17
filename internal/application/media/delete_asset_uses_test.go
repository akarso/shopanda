package media

import (
	"context"
	"errors"
	"fmt"
	"testing"

	domainMedia "github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeAssetUses struct {
	uses          []domainMedia.AssetUse
	err           error
	gotID, gotURL string
	gotLimit      int
}

func (f *fakeAssetUses) ListAssetUses(_ context.Context, assetID, url string, limit int) ([]domainMedia.AssetUse, error) {
	f.gotID, f.gotURL, f.gotLimit = assetID, url, limit
	if f.err != nil {
		return nil, f.err
	}
	if len(f.uses) > limit {
		return f.uses[:limit], nil
	}
	return f.uses, nil
}

// PR-1918f3: a file used as a store logo or favicon, or as a hero block
// image, cannot be deleted; the error names each use. PR-1962c2: so is a
// file a product lists as a document.
func TestDelete_UsedAsLogoOrHeroRejected(t *testing.T) {
	uses := &fakeAssetUses{uses: []domainMedia.AssetUse{
		{Kind: domainMedia.UseStoreLogo, Name: "Main"},
		{Kind: domainMedia.UseStoreFavicon, Name: "Main"},
		{Kind: domainMedia.UseHeroBlock, Name: "Summer"},
		{Kind: domainMedia.UseProductDocument, Name: "Boot (boot)"},
	}}
	svc, storage, repo := deleteSvc(t, &fakeProductImages{})
	svc.WithAssetUses(uses)
	err := svc.Delete(context.Background(), "asset-1")
	want := "media file is in use: store logo (Main), store favicon (Main), hero block (Summer), product document (Boot (boot)); choose another file there first"
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeConflict || appErr.Message != want {
		t.Fatalf("err = %v, want conflict %q", err, want)
	}
	if uses.gotID != "asset-1" || uses.gotURL != "/media/uploads/asset-1/photo.jpg" || uses.gotLimit != assetUsesListed+1 {
		t.Fatalf("lookup = %q %q %d", uses.gotID, uses.gotURL, uses.gotLimit)
	}
	if len(storage.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatalf("deleted storage=%v repo=%v, want none", storage.deleted, repo.deleted)
	}
}

func TestDelete_AssetUsesListCapped(t *testing.T) {
	many := make([]domainMedia.AssetUse, assetUsesListed+3)
	for i := range many {
		many[i] = domainMedia.AssetUse{Kind: domainMedia.UseHeroBlock, Name: fmt.Sprint("B", i)}
	}
	svc, _, _ := deleteSvc(t, &fakeProductImages{})
	svc.WithAssetUses(&fakeAssetUses{uses: many})
	err := svc.Delete(context.Background(), "asset-1")
	want := "media file is in use: hero block (B0), hero block (B1), hero block (B2), hero block (B3), hero block (B4), hero block (B5), hero block (B6), hero block (B7), hero block (B8), hero block (B9) and more; choose another file there first"
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Message != want {
		t.Fatalf("err = %v", err)
	}
	exact := make([]domainMedia.AssetUse, assetUsesListed)
	copy(exact, many)
	svc.WithAssetUses(&fakeAssetUses{uses: exact})
	if err := svc.Delete(context.Background(), "asset-1"); !errors.As(err, &appErr) || appErr.Message[len(appErr.Message)-len("(B9); choose another file there first"):] != "(B9); choose another file there first" {
		t.Fatalf("exactly %d: %v", assetUsesListed, err)
	}
}

func TestDelete_AssetUsesErrorsFailClosed(t *testing.T) {
	svc, storage, repo := deleteSvc(t, &fakeProductImages{})
	svc.WithAssetUses(&fakeAssetUses{err: errors.New("db down")})
	if err := svc.Delete(context.Background(), "asset-1"); err == nil {
		t.Fatal("lookup error: want error")
	}
	svc.WithAssetUses(nil)
	if err := svc.Delete(context.Background(), "asset-1"); !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("not wired: %v, want internal", err)
	}
	if len(storage.deleted) != 0 || len(repo.deleted) != 0 {
		t.Fatalf("deleted storage=%v repo=%v, want none", storage.deleted, repo.deleted)
	}
}
