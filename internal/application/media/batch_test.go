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

type perIDCount map[string]int

func (m perIDCount) CountByAssetID(_ context.Context, id string) (int, error) {
	if m["!err"] > 0 {
		return 0, errors.New("count down")
	}
	return m[id], nil
}

type perIDImages map[string][]catalog.Product

func (m perIDImages) ListUsingImage(_ context.Context, id, _ string, _ int) ([]catalog.Product, error) {
	return m[id], nil
}

// laterUses reports a hero block for ids in from once they have been
// checked that many times (a use that appears between the check and the
// delete).
type laterUses struct {
	from  map[string]int
	calls map[string]int
	err   error
}

func (l *laterUses) ListAssetUses(_ context.Context, id, _ string, _ int) ([]domainMedia.AssetUse, error) {
	if l.err != nil {
		return nil, l.err
	}
	if l.calls == nil {
		l.calls = map[string]int{}
	}
	l.calls[id]++
	if n, ok := l.from[id]; ok && l.calls[id] >= n {
		return []domainMedia.AssetUse{{Kind: domainMedia.UseHeroBlock, Name: "Late"}}, nil
	}
	return nil, nil
}

func batchSvc(t *testing.T, ids ...string) (*Service, *mockAssetRepo, *mockStorage, perIDCount, perIDCount, perIDImages, *laterUses) {
	t.Helper()
	repo := &mockAssetRepo{findByID: map[string]*domainMedia.Asset{}}
	for _, id := range ids {
		a, err := domainMedia.NewAsset(id, "uploads/"+id+".jpg", id+".jpg", "image/jpeg", 12)
		if err != nil {
			t.Fatal(err)
		}
		repo.findByID[id] = &a
	}
	storage := &mockStorage{name: "test"}
	att, grants, images, uses := perIDCount{}, perIDCount{}, perIDImages{}, &laterUses{}
	svc := NewService(storage, repo, event.NewBus(mockLogger{}), mockLogger{}).
		WithAssetAttachments(att).
		WithAssetGrants(grants).
		WithProductImages(images).
		WithAssetUses(uses)
	return svc, repo, storage, att, grants, images, uses
}

// PR-1918f3: every file is checked before any is deleted; a refusal names
// each file and its reason, and nothing is deleted.
func TestDeleteMany_RefusesWholeBatch(t *testing.T) {
	ctx := context.Background()
	svc, repo, storage, att, grants, images, uses := batchSvc(t, "a1", "a2", "a3", "a4", "a5", "ok")
	att["a1"] = 1
	images["a2"] = []catalog.Product{{Name: "Mug", Slug: "mug"}}
	uses.from = map[string]int{"a3": 1}
	grants["a4"] = 1
	_, err := svc.DeleteMany(ctx, []string{"a1", "a2", "a3", "a4", "missing", "ok"})
	var refused *domainMedia.BatchRefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v", err)
	}
	want := []domainMedia.BatchRowError{
		{AssetID: "a1", Message: "asset is still attached to a downloadable product"},
		{AssetID: "a2", Message: "media file is used as a product image: Mug (mug); remove it from those products first"},
		{AssetID: "a3", Message: "media file is in use: hero block (Late); choose another file there first"},
		{AssetID: "a4", Message: "asset is referenced by a download grant"},
		{AssetID: "missing", Message: "file not found"},
	}
	if fmt.Sprint(refused.Rows) != fmt.Sprint(want) {
		t.Fatalf("rows = %+v", refused.Rows)
	}
	if refused.Error() != "5 files could not be deleted; nothing was deleted" {
		t.Fatalf("text = %q", refused.Error())
	}
	if len(repo.deleted) != 0 || len(storage.deleted) != 0 {
		t.Fatalf("deleted %v %v", repo.deleted, storage.deleted)
	}
}

func TestDeleteMany_IDs(t *testing.T) {
	ctx := context.Background()
	svc, repo, _, att, _, _, _ := batchSvc(t, "a1")
	for name, ids := range map[string][]string{"empty": nil, "too many": make([]string, domainMedia.MaxDeleteBatch+1)} {
		var ae *apperror.Error
		if _, err := svc.DeleteMany(ctx, ids); !errors.As(err, &ae) || ae.Code != apperror.CodeValidation {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := svc.DeleteMany(ctx, []string{" ", "a1", " a1 ", strings.Repeat("x", 65)})
	var refused *domainMedia.BatchRefusedError
	if !errors.As(err, &refused) || fmt.Sprint(refused.Rows) != fmt.Sprint([]domainMedia.BatchRowError{
		{AssetID: "", Message: "invalid file id"},
		{AssetID: "a1", Message: "file listed twice"},
		{AssetID: strings.Repeat("x", 65), Message: "invalid file id"},
	}) || refused.Error() != "3 files could not be deleted; nothing was deleted" {
		t.Fatalf("ids: %v", err)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("deleted %v", repo.deleted)
	}
	// A bad id is refused before the files are looked up.
	att["a1"] = 1
	if _, err := svc.DeleteMany(ctx, []string{"", "a1"}); !errors.As(err, &refused) || len(refused.Rows) != 1 || refused.Rows[0].Message != "invalid file id" {
		t.Fatalf("bad id first: %v %+v", err, refused)
	}
	delete(att, "a1")
	full := make([]string, domainMedia.MaxDeleteBatch)
	for i := range full {
		full[i] = fmt.Sprint("x", i)
	}
	if _, err := svc.DeleteMany(ctx, full); !errors.As(err, &refused) || len(refused.Rows) != domainMedia.MaxDeleteBatch {
		t.Fatalf("100 unknown ids are checked, not capped: %v", err)
	}
	if _, err := svc.DeleteMany(ctx, []string{strings.Repeat("é", 64)}); !errors.As(err, &refused) || refused.Rows[0].Message != "file not found" {
		t.Fatalf("64 characters is a valid id: %v", err)
	}
	if one := (&domainMedia.BatchRefusedError{Rows: []domainMedia.BatchRowError{{}}}); one.Error() != "1 file could not be deleted; nothing was deleted" {
		t.Fatal(one.Error())
	}
}

func TestDeleteMany_DeletesInOrder(t *testing.T) {
	svc, repo, storage, _, _, _, _ := batchSvc(t, "a1", "a2")
	got, err := svc.DeleteMany(context.Background(), []string{" a2 ", "a1"})
	if err != nil || strings.Join(got, ",") != "a2,a1" || strings.Join(repo.deleted, ",") != "a2,a1" || len(storage.deleted) != 2 {
		t.Fatalf("got %v %v; repo %v storage %v", got, err, repo.deleted, storage.deleted)
	}
}

// A file that comes into use between the check and its delete stays; the
// others still go.
func TestDeleteMany_Incomplete(t *testing.T) {
	svc, repo, _, _, _, _, uses := batchSvc(t, "a1", "a2", "a3")
	uses.from = map[string]int{"a2": 2}
	got, err := svc.DeleteMany(context.Background(), []string{"a1", "a2", "a3"})
	var inc *domainMedia.BatchIncompleteError
	if !errors.As(err, &inc) || strings.Join(got, ",") != "a1,a3" || strings.Join(inc.Deleted, ",") != "a1,a3" ||
		fmt.Sprint(inc.Rows) != fmt.Sprint([]domainMedia.BatchRowError{{AssetID: "a2", Message: "media file is in use: hero block (Late); choose another file there first"}}) {
		t.Fatalf("got %v err %v", got, err)
	}
	if inc.Error() != "2 of 3 files deleted; the others could not be deleted" {
		t.Fatalf("text = %q", inc.Error())
	}
	if strings.Join(repo.deleted, ",") != "a1,a3" {
		t.Fatalf("repo deleted %v", repo.deleted)
	}
	// An internal failure is not shown as it is.
	repo3svc, repo3, _, _, _, _, _ := batchSvc(t, "c1", "c2")
	repo3.deleteErr = errors.New("db down")
	got, err = repo3svc.DeleteMany(context.Background(), []string{"c1", "c2"})
	if !errors.As(err, &inc) || len(got) != 0 || len(inc.Rows) != 2 || inc.Rows[0].Message != "could not be deleted" {
		t.Fatalf("internal: %v %+v", err, inc)
	}
}

// checkErr is a lookup failure: not a refusal or an incomplete delete.
func checkErr(err error) bool {
	return err != nil && !errors.As(err, new(*domainMedia.BatchRefusedError)) && !errors.As(err, new(*domainMedia.BatchIncompleteError))
}

// Lookup failures stop the batch before anything is deleted.
func TestDeleteMany_CheckErrors(t *testing.T) {
	ctx := context.Background()
	svc, repo, _, att, _, _, uses := batchSvc(t, "a1")
	att["!err"] = 1
	if _, err := svc.DeleteMany(ctx, []string{"a1"}); !checkErr(err) {
		t.Fatalf("attachment count error: %v", err)
	}
	delete(att, "!err")
	uses.err = errors.New("db down")
	if _, err := svc.DeleteMany(ctx, []string{"a1"}); !checkErr(err) {
		t.Fatalf("use lookup error: %v", err)
	}
	uses.err = nil
	svc.WithAssetGrants(perIDCount{"!err": 1})
	if _, err := svc.DeleteMany(ctx, []string{"a1"}); !checkErr(err) {
		t.Fatalf("grant count error: %v", err)
	}
	svc.WithAssetGrants(nil)
	if _, err := svc.DeleteMany(ctx, []string{"a1"}); !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("grants not wired: %v", err)
	}
	svc.WithAssetAttachments(nil)
	if _, err := svc.DeleteMany(ctx, []string{"a1"}); !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("attachments not wired: %v", err)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("deleted %v", repo.deleted)
	}
}
