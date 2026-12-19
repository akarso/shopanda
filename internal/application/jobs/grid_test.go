package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	jobsApp "github.com/akarso/shopanda/internal/application/jobs"
	domainjobs "github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type fakeGrid struct {
	typesLimit int
	types      []string
	typesErr   error
	retried    [][]string
	retryErr   error
}

func (f *fakeGrid) ListTypes(_ context.Context, limit int) ([]string, error) {
	f.typesLimit = limit
	return f.types, f.typesErr
}

func (f *fakeGrid) RetryMany(_ context.Context, ids []string) error {
	f.retried = append(f.retried, ids)
	return f.retryErr
}

func gridService(t *testing.T, r *fakeReader, g *fakeGrid) *jobsApp.Service {
	t.Helper()
	svc, err := jobsApp.NewService(r, &fakeAdmin{})
	if err != nil {
		t.Fatal(err)
	}
	if g != nil {
		svc.WithGrid(g)
	}
	return svc
}

func summaries(n int) []domainjobs.Summary {
	out := make([]domainjobs.Summary, n)
	for i := range out {
		out[i].ID = fmt.Sprint("j", i)
	}
	return out
}

// PR-1918g: one row more than the page tells whether there is a next one.
func TestService_ListPage(t *testing.T) {
	ctx := context.Background()
	r := &fakeReader{listResult: summaries(21)}
	svc := gridService(t, r, nil)
	rows, more, used, err := svc.ListPage(ctx, domainjobs.ListFilter{Type: "x", Sort: domainjobs.SortType, Desc: true, ID: "ab", Offset: 40})
	if err != nil || !more || len(rows) != 20 || rows[19].ID != "j19" {
		t.Fatalf("full: %d %v %v", len(rows), more, err)
	}
	want := domainjobs.ListFilter{Type: "x", Sort: domainjobs.SortType, Desc: true, ID: "ab", Offset: 40, Limit: 21}
	if r.listFilter != want {
		t.Fatalf("reader got %+v", r.listFilter)
	}
	if used.Limit != 20 || used.Offset != 40 {
		t.Fatalf("used = %+v", used)
	}
	r.listResult = summaries(20)
	if rows, more, _, err := svc.ListPage(ctx, domainjobs.ListFilter{}); err != nil || more || len(rows) != 20 {
		t.Fatalf("exactly a page: %d %v %v", len(rows), more, err)
	}
	// PR-2152: up to 200 a page, as the admin Per page.
	r.listResult = summaries(201)
	rows, more, used, err = svc.ListPage(ctx, domainjobs.ListFilter{Limit: 500, Offset: -3})
	if err != nil || !more || len(rows) != 200 || r.listFilter.Limit != 201 || r.listFilter.Offset != 0 || used.Limit != 200 || used.Offset != 0 {
		t.Fatalf("bounds: %d %v %+v %+v", len(rows), more, r.listFilter, used)
	}
	r.listErr = errors.New("db down")
	if _, _, _, err := svc.ListPage(ctx, domainjobs.ListFilter{}); err == nil {
		t.Fatal("reader error: want error")
	}
}

func TestService_ListTypes(t *testing.T) {
	ctx := context.Background()
	g := &fakeGrid{types: []string{"a", "b"}}
	got, err := gridService(t, &fakeReader{}, g).ListTypes(ctx)
	if err != nil || strings.Join(got, ",") != "a,b" || g.typesLimit != domainjobs.MaxJobTypesListed {
		t.Fatalf("types: %v %v limit %d", got, err, g.typesLimit)
	}
	g.typesErr = errors.New("db down")
	if _, err := gridService(t, &fakeReader{}, g).ListTypes(ctx); err == nil {
		t.Fatal("error: want error")
	}
	if _, err := gridService(t, &fakeReader{}, nil).ListTypes(ctx); !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("not wired: %v", err)
	}
}

func TestService_RetryMany(t *testing.T) {
	ctx := context.Background()
	a := "A0000000-0000-4000-8000-00000000000A"
	b := "b0000000-0000-4000-8000-00000000000b"
	g := &fakeGrid{}
	svc := gridService(t, &fakeReader{}, g)

	got, err := svc.RetryMany(ctx, []string{" " + a + " ", b})
	if err != nil || strings.Join(got, ",") != strings.ToLower(a)+","+b || fmt.Sprint(g.retried) != fmt.Sprint([][]string{{strings.ToLower(a), b}}) {
		t.Fatalf("retry: %v %v %v", got, err, g.retried)
	}
	for name, ids := range map[string][]string{"empty": nil, "too many": make([]string, domainjobs.MaxRetryBatch+1)} {
		if _, err := svc.RetryMany(ctx, ids); !apperror.Is(err, apperror.CodeValidation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = svc.RetryMany(ctx, []string{"x", a, strings.ToLower(a), ""})
	var refused *domainjobs.BatchRefusedError
	if !errors.As(err, &refused) || fmt.Sprint(refused.Rows) != fmt.Sprint([]domainjobs.BatchRowError{
		{JobID: "x", Message: "invalid job id"},
		{JobID: strings.ToLower(a), Message: "job listed twice"},
		{JobID: "", Message: "invalid job id"},
	}) || refused.Error() != "3 jobs could not be retried; nothing was changed" {
		t.Fatalf("ids: %v", err)
	}
	if len(g.retried) != 1 {
		t.Fatalf("a refusal writes nothing: %v", g.retried)
	}
	full := make([]string, domainjobs.MaxRetryBatch)
	for i := range full {
		full[i] = fmt.Sprintf("00000000-0000-4000-8000-%012d", i)
	}
	if _, err := svc.RetryMany(ctx, full); err != nil || len(g.retried[1]) != domainjobs.MaxRetryBatch {
		t.Fatalf("500 ids: %v", err)
	}
	g.retryErr = &domainjobs.BatchRefusedError{Rows: []domainjobs.BatchRowError{{JobID: b, Message: "job not found"}}}
	if _, err := svc.RetryMany(ctx, []string{b}); !errors.As(err, &refused) || refused.Rows[0].JobID != b {
		t.Fatalf("writer refusal: %v", err)
	}
	if _, err := gridService(t, &fakeReader{}, nil).RetryMany(ctx, []string{b}); !apperror.Is(err, apperror.CodeInternal) {
		t.Fatalf("not wired: %v", err)
	}
}
