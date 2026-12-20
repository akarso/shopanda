package admin_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-1983d: stock passes a known state (trimmed) to the repository and
// the audit details; an unknown state is 422 and nothing is listed.
func TestProductAdminHandler_List_StockFilter(t *testing.T) {
	for query, want := range map[string]catalog.StockFilter{
		"":                 "",
		"?stock=in_stock":  catalog.StockFilterInStock,
		"?stock=%20out%20": catalog.StockFilterOut,
		"?stock=backorder": catalog.StockFilterBackorder,
		"?stock=untracked": catalog.StockFilterUntracked,
		"?stock=":          "",
	} {
		sink := &auditSink{}
		var got catalog.StockFilter
		repo := &mockAdminProductRepo{listFn: func(_ context.Context, f catalog.ListFilter) ([]catalog.Product, error) {
			got = f.Stock
			return []catalog.Product{}, nil
		}}
		h := admin.NewProductAdminHandlerWithAuditor(repo, testAdminBus(), adminapp.NewAuditor(sink), logger.NewWithWriter(io.Discard, "info"))
		rec := httptest.NewRecorder()
		newAdminRouterWithAudit(h).ServeHTTP(rec, testhelper.AdminRequest(httptest.NewRequest("GET", "/api/v1/admin/products"+query, nil), "admin-1"))
		if rec.Code != http.StatusOK || got != want {
			t.Fatalf("%q: status %d, stock %q; body %s", query, rec.Code, got, rec.Body.String())
		}
		detail, ok := sink.Last(t).context["detail_stock"]
		if (want != "") != ok || (ok && detail != string(want)) {
			t.Errorf("%q: detail_stock = %v (%v)", query, detail, ok)
		}
	}

	repo := &mockAdminProductRepo{listFn: func(context.Context, catalog.ListFilter) ([]catalog.Product, error) {
		t.Fatal("List must not be called for an unknown stock state")
		return nil, nil
	}}
	h := admin.NewProductAdminHandler(repo, testAdminBus())
	rec := httptest.NewRecorder()
	newAdminRouter(h).ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/products?stock=low", nil))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "stock must be one of in_stock, out, backorder, untracked") {
		t.Fatalf("unknown: status %d, body %s", rec.Code, rec.Body.String())
	}
}
