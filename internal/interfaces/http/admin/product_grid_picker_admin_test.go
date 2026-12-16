package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
)

func TestProductGridPicker_Node(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node is required for product grid picker tests: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--test", "product_grid_picker_test.js")
	cmd.Dir = "."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node --test product_grid_picker_test.js: %v\n%s", err, out)
	}
}

type fakeProductCounter struct {
	filter catalog.ListFilter
	n      int
	err    error
	calls  int
}

func (f *fakeProductCounter) Count(_ context.Context, filter catalog.ListFilter) (int, error) {
	f.calls++
	f.filter = filter
	return f.n, f.err
}

func gridListRequest(t *testing.T, h *admin.ProductAdminHandler, query string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	rec := httptest.NewRecorder()
	newAdminRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/products"+query, nil))
	var body map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

// PR-1918: sku, name, category_id and not_in_category_id reach the
// filter; include_total=1 counts with the same filter.
func TestProductAdminList_GridFilters(t *testing.T) {
	var got catalog.ListFilter
	repo := &mockAdminProductRepo{listFn: func(_ context.Context, f catalog.ListFilter) ([]catalog.Product, error) {
		got = f
		return []catalog.Product{{ID: "p1", Name: "Mug"}}, nil
	}}
	counter := &fakeProductCounter{n: 42}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).WithProductCounter(counter)

	rec, body := gridListRequest(t, h, "?offset=20&limit=20&sku=%20MUG%20&name=red&category_id=cat-1&include_total=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; %s", rec.Code, rec.Body.String())
	}
	if got.SKU != "MUG" || got.Name != "red" || got.CategoryID != "cat-1" || got.NotInCategoryID != "" || got.Offset != 20 {
		t.Fatalf("filter = %+v", got)
	}
	if counter.calls != 1 || counter.filter.SKU != "MUG" || counter.filter.CategoryID != "cat-1" {
		t.Fatalf("count filter = %+v (calls %d), want the list filter", counter.filter, counter.calls)
	}
	data := body["data"].(map[string]interface{})
	if data["total"] != float64(42) {
		t.Fatalf("total = %v, want 42", data["total"])
	}

	_, body = gridListRequest(t, h, "?not_in_category_id=cat-2")
	if got.NotInCategoryID != "cat-2" || got.CategoryID != "" {
		t.Fatalf("filter = %+v", got)
	}
	if _, ok := body["data"].(map[string]interface{})["total"]; ok || counter.calls != 1 {
		t.Fatal("total must be omitted, and not counted, without include_total")
	}
}

func TestProductAdminList_GridFilterLimits(t *testing.T) {
	repo := &mockAdminProductRepo{listFn: func(context.Context, catalog.ListFilter) ([]catalog.Product, error) {
		t.Fatal("refused request must not list")
		return nil, nil
	}}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).WithProductCounter(&fakeProductCounter{})
	long := strings.Repeat("x", 101)
	for name, q := range map[string]string{
		"sku":           "?sku=" + long,
		"name":          "?name=" + long,
		"category":      "?category_id=" + strings.Repeat("c", 201),
		"not category":  "?not_in_category_id=" + strings.Repeat("c", 201),
		"include_total": "?include_total=yes",
	} {
		if rec, _ := gridListRequest(t, h, q); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status = %d, want 422", name, rec.Code)
		}
	}
	unwired := admin.NewProductAdminHandler(repo, testAdminBus())
	if rec, _ := gridListRequest(t, unwired, "?include_total=1"); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("include_total without a counter: status = %d, want 422", rec.Code)
	}
}

func TestProductAdminList_CountFails(t *testing.T) {
	repo := &mockAdminProductRepo{listFn: func(context.Context, catalog.ListFilter) ([]catalog.Product, error) {
		return nil, nil
	}}
	h := admin.NewProductAdminHandler(repo, testAdminBus()).WithProductCounter(&fakeProductCounter{err: errors.New("db down")})
	if rec, _ := gridListRequest(t, h, "?include_total=1"); rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

// PR-1947: type lists several types; the bundle and grouped pickers pass the
// leaf types. A single type still fills Type; a bad entry is refused.
func TestProductAdminHandler_List_TypeList(t *testing.T) {
	var got catalog.ListFilter
	repo := &mockAdminProductRepo{
		listFn: func(_ context.Context, filter catalog.ListFilter) ([]catalog.Product, error) {
			got = filter
			return nil, nil
		},
	}
	h := admin.NewProductAdminHandler(repo, testAdminBus())

	rec := httptest.NewRecorder()
	newAdminRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/products?type=simple,%20virtual,downloadable", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	want := []catalog.Type{catalog.TypeSimple, catalog.TypeVirtual, catalog.TypeDownloadable}
	if got.Type != "" || len(got.Types) != len(want) {
		t.Fatalf("filter Type=%q Types=%v, want Types %v", got.Type, got.Types, want)
	}
	for i := range want {
		if got.Types[i] != want[i] {
			t.Fatalf("Types = %v, want %v", got.Types, want)
		}
	}

	rec = httptest.NewRecorder()
	newAdminRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/products?type=bundle", nil))
	if rec.Code != http.StatusOK || got.Type != catalog.TypeBundle || len(got.Types) != 0 {
		t.Fatalf("single type: status %d Type=%q Types=%v", rec.Code, got.Type, got.Types)
	}

	for _, q := range []string{"simple,kit", "simple,", ",virtual"} {
		got = catalog.ListFilter{Name: "untouched"}
		rec = httptest.NewRecorder()
		newAdminRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/products?type="+q, nil))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("type=%s: status = %d, want 422", q, rec.Code)
		}
		if got.Name != "untouched" {
			t.Fatalf("type=%s: List must not be called", q)
		}
	}
}
