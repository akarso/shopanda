package admin_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	"github.com/akarso/shopanda/internal/application/exporter"
	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/domain/order"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
)

type ossReportOrderRepo struct {
	rows     []order.TaxSnapshotRow
	from, to time.Time
}

func (m *ossReportOrderRepo) FindByID(context.Context, string) (*order.Order, error) { return nil, nil }

func (m *ossReportOrderRepo) FindByIDs(ctx context.Context, ids []string) (map[string]*order.Order, error) {
	out := make(map[string]*order.Order, len(ids))
	for _, id := range ids {
		o, err := m.FindByID(ctx, id)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out[o.ID] = o
		}
	}
	return out, nil
}
func (m *ossReportOrderRepo) FindByCustomerID(context.Context, string) ([]order.Order, error) {
	return nil, nil
}
func (m *ossReportOrderRepo) FindByContactEmail(context.Context, string) ([]order.Order, error) {
	return nil, nil
}
func (m *ossReportOrderRepo) List(context.Context, int, int) ([]order.Order, error) { return nil, nil }
func (m *ossReportOrderRepo) Save(context.Context, *order.Order) error              { return nil }
func (m *ossReportOrderRepo) UpdateStatus(context.Context, *order.Order) error      { return nil }
func (m *ossReportOrderRepo) LinkToCustomer(context.Context, *order.Order) error    { return nil }
func (m *ossReportOrderRepo) LinkToCustomerByContactEmail(context.Context, string, string, time.Time) (int64, error) {
	return 0, nil
}
func (m *ossReportOrderRepo) ListPaidTaxSnapshots(_ context.Context, from, to time.Time) ([]order.TaxSnapshotRow, error) {
	m.from, m.to = from, to
	return m.rows, nil
}
func (m *ossReportOrderRepo) ListCreatedSince(context.Context, time.Time, string, int) ([]order.Order, error) {
	return nil, nil
}

type stubOssReportConfig map[string]interface{}

func (s stubOssReportConfig) Get(_ context.Context, key string) (interface{}, error) {
	v, ok := s[key]
	if !ok {
		return nil, nil
	}
	return v, nil
}

func TestOssReportHandler_ExportDetailCSV(t *testing.T) {
	repo := &ossReportOrderRepo{
		rows: []order.TaxSnapshotRow{{
			OrderID:            "ord-99",
			CreatedAt:          time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC),
			DestinationCountry: "NL",
			Currency:           "EUR",
			SubtotalAmount:     5000,
			TaxAmount:          1050,
		}},
	}
	cfg := stubOssReportConfig{legal.OssEnabledConfigKey: true}
	exp := exporter.NewOssExporter(repo, cfg)
	h := admin.NewOssReportHandler(exp)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/oss?from=2026-01-01&to=2026-12-31", nil)
	h.Export()(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "ord-99") || !strings.Contains(body, "NL") {
		t.Fatalf("unexpected csv: %s", body)
	}
}

func TestOssReportHandler_GuestUnauthorized(t *testing.T) {
	exp := exporter.NewOssExporter(&ossReportOrderRepo{}, stubOssReportConfig{legal.OssEnabledConfigKey: true})
	h := admin.NewOssReportHandler(exp)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/reports/oss", admin.RequirePermission(rbac.OrdersRead)(h.Export()))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/oss", nil)
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestOssReportHandler_CustomerForbidden(t *testing.T) {
	exp := exporter.NewOssExporter(&ossReportOrderRepo{}, stubOssReportConfig{legal.OssEnabledConfigKey: true})
	h := admin.NewOssReportHandler(exp)
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/reports/oss", admin.RequirePermission(rbac.OrdersRead)(h.Export()))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/oss", nil)
	req = testhelper.CustomerRequest(req, "cust-1")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
}

func TestOssReportHandler_DisabledForbidden(t *testing.T) {
	exp := exporter.NewOssExporter(&ossReportOrderRepo{}, stubOssReportConfig{legal.OssEnabledConfigKey: false})
	h := admin.NewOssReportHandler(exp)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/oss?from=2026-01-01&to=2026-12-31", nil)
	h.Export()(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusForbidden, rec.Body.String())
	}
}

// PR-2212: report days are calendar days in the shop time zone, or the
// selected store's.
func TestOssReportHandler_RangeInTimeZone(t *testing.T) {
	cfg := stubOssReportConfig{
		legal.OssEnabledConfigKey:           true,
		"locale.time_zone":                  "Europe/Warsaw",
		"store::store-us::locale.time_zone": "America/New_York",
	}
	cases := []struct {
		name     string
		storeID  string
		from, to time.Time
	}{
		{"shop zone", "", time.Date(2025, 12, 31, 23, 0, 0, 0, time.UTC), time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC)},
		{"selected store", "store-us", time.Date(2026, 1, 1, 5, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 5, 0, 0, 0, time.UTC)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &ossReportOrderRepo{}
			h := admin.NewOssReportHandler(exporter.NewOssExporter(repo, cfg)).WithRegionalConfig(cfg)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/reports/oss?from=2026-01-01&to=2026-01-31", nil)
			if c.storeID != "" {
				req = req.WithContext(testhelper.AdminRequest(req, "admin-1").Context())
				req.URL.RawQuery += "&store_id=" + c.storeID
			}
			rec := httptest.NewRecorder()
			h.Export()(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if !repo.from.Equal(c.from) || !repo.to.Equal(c.to) {
				t.Fatalf("range = %v – %v, want %v – %v", repo.from.UTC(), repo.to.UTC(), c.from, c.to)
			}
		})
	}
}
