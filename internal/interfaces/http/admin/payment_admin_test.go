package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/interfaces/http/admin"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/rbac"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type mockPaymentListRepo struct {
	list []payment.Payment
	last payment.ListFilter
}

func (m *mockPaymentListRepo) FindByID(context.Context, string) (*payment.Payment, error) {
	return nil, nil
}
func (m *mockPaymentListRepo) FindByOrderID(context.Context, string) (*payment.Payment, error) {
	return nil, nil
}
func (m *mockPaymentListRepo) Create(context.Context, *payment.Payment) error { return nil }
func (m *mockPaymentListRepo) UpdateStatus(context.Context, *payment.Payment, time.Time) error {
	return nil
}
func (m *mockPaymentListRepo) List(_ context.Context, filter payment.ListFilter) ([]payment.Payment, error) {
	m.last = filter
	return m.list, nil
}

func TestPaymentAdmin_List_ReturnsPayments(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	pay, err := payment.NewPaymentFromDB("pay-1", "ord-1", payment.MethodStripe, string(payment.StatusCompleted),
		shared.MustNewMoney(2500, "EUR"), "pi_123", now, now)
	if err != nil {
		t.Fatalf("NewPaymentFromDB: %v", err)
	}

	repo := &mockPaymentListRepo{list: []payment.Payment{*pay}}
	h := admin.NewPaymentAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/payments", admin.RequirePermission(rbac.OrdersRead)(h.List()))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/payments?offset=0&limit=20&status=completed", nil)
	req = testhelper.AdminRequest(req, "admin-1")
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body: %s", rec.Code, rec.Body.String())
	}
	if repo.last.Status != payment.StatusCompleted {
		t.Fatalf("filter status = %q", repo.last.Status)
	}

	var envelope struct {
		Data struct {
			Payments []map[string]interface{} `json:"payments"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(envelope.Data.Payments) != 1 {
		t.Fatalf("payments len = %d, want 1", len(envelope.Data.Payments))
	}
	if envelope.Data.Payments[0]["order_id"] != "ord-1" {
		t.Fatalf("order_id = %v", envelope.Data.Payments[0]["order_id"])
	}
}

func TestPaymentAdmin_List_InvalidStatus(t *testing.T) {
	repo := &mockPaymentListRepo{}
	h := admin.NewPaymentAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/payments", admin.RequirePermission(rbac.OrdersRead)(h.List()))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/payments?status=bogus", nil)
	req = testhelper.AdminRequest(req, "admin-1")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

type fakeStaffSettle struct {
	gotID, gotRef string
	failed        bool
	result        *payment.Payment
	err           error
}

func (f *fakeStaffSettle) MarkPaid(_ context.Context, id, ref string) (*payment.Payment, error) {
	f.gotID, f.gotRef = id, ref
	return f.result, f.err
}

func (f *fakeStaffSettle) MarkFailed(_ context.Context, id string) (*payment.Payment, error) {
	f.gotID, f.failed = id, true
	return f.result, f.err
}

func paymentWithStatus(t *testing.T, method payment.PaymentMethod, status payment.PaymentStatus) *payment.Payment {
	t.Helper()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	ref := ""
	if status == payment.StatusCompleted {
		ref = "TX-1"
	}
	p, err := payment.NewPaymentFromDB("pay-1", "ord-1", method, string(status), shared.MustNewMoney(2500, "EUR"), ref, now, now)
	if err != nil {
		t.Fatalf("NewPaymentFromDB: %v", err)
	}
	return p
}

func settleMux(h *admin.PaymentAdminHandler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("POST /api/v1/admin/payments/{paymentId}/mark-paid", admin.RequirePermission(rbac.OrdersWrite)(h.MarkPaid()))
	mux.Handle("POST /api/v1/admin/payments/{paymentId}/mark-failed", admin.RequirePermission(rbac.OrdersWrite)(h.MarkFailed()))
	return mux
}

func postSettle(t *testing.T, mux *http.ServeMux, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, testhelper.AdminRequest(req, "admin-1"))
	return rec
}

func TestPaymentAdmin_MarkPaid(t *testing.T) {
	staff := &fakeStaffSettle{result: paymentWithStatus(t, "example_invoice", payment.StatusCompleted)}
	h := admin.NewPaymentAdminHandler(&mockPaymentListRepo{}, adminapp.NewAuditor(logger.New("error"))).WithStaffSettle(staff)
	rec := postSettle(t, settleMux(h), "/api/v1/admin/payments/pay-1/mark-paid", `{"reference":"TX-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body: %s", rec.Code, rec.Body.String())
	}
	if staff.gotID != "pay-1" || staff.gotRef != "TX-1" {
		t.Fatalf("staff got %q %q", staff.gotID, staff.gotRef)
	}
	var envelope struct {
		Data struct {
			Payment map[string]interface{} `json:"payment"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if envelope.Data.Payment["status"] != "completed" || envelope.Data.Payment["settle_by_hand"] != false {
		t.Fatalf("payment = %v", envelope.Data.Payment)
	}
}

func TestPaymentAdmin_MarkFailed(t *testing.T) {
	staff := &fakeStaffSettle{result: paymentWithStatus(t, "example_invoice", payment.StatusFailed)}
	h := admin.NewPaymentAdminHandler(&mockPaymentListRepo{}, adminapp.NewAuditor(logger.New("error"))).WithStaffSettle(staff)
	rec := postSettle(t, settleMux(h), "/api/v1/admin/payments/pay-1/mark-failed", `{"reason":"provider has no record"}`)
	if rec.Code != http.StatusOK || !staff.failed || staff.gotID != "pay-1" {
		t.Fatalf("status = %d failed=%v id=%q body: %s", rec.Code, staff.failed, staff.gotID, rec.Body.String())
	}
}

func TestPaymentAdmin_SettleErrors(t *testing.T) {
	conflict := &fakeStaffSettle{err: apperror.Conflict("payment is completed; only a pending payment is settled by hand")}
	h := admin.NewPaymentAdminHandler(&mockPaymentListRepo{}, adminapp.NewAuditor(logger.New("error"))).WithStaffSettle(conflict)
	if rec := postSettle(t, settleMux(h), "/api/v1/admin/payments/pay-1/mark-paid", `{"reference":"TX"}`); rec.Code != http.StatusConflict {
		t.Fatalf("conflict: status = %d", rec.Code)
	}
	if rec := postSettle(t, settleMux(h), "/api/v1/admin/payments/pay-1/mark-paid", `{"reference":`); rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad json: status = %d", rec.Code)
	}

	unwired := admin.NewPaymentAdminHandler(&mockPaymentListRepo{}, adminapp.NewAuditor(logger.New("error")))
	if rec := postSettle(t, settleMux(unwired), "/api/v1/admin/payments/pay-1/mark-failed", `{}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unwired: status = %d", rec.Code)
	}
}

type orderPaymentRepo struct {
	mockPaymentListRepo
	byOrder map[string]*payment.Payment
}

func (r *orderPaymentRepo) FindByOrderID(_ context.Context, orderID string) (*payment.Payment, error) {
	return r.byOrder[orderID], nil
}

func TestPaymentAdmin_List_ByOrder(t *testing.T) {
	repo := &orderPaymentRepo{byOrder: map[string]*payment.Payment{"ord-1": paymentWithStatus(t, "example_invoice", payment.StatusPending)}}
	h := admin.NewPaymentAdminHandler(repo, adminapp.NewAuditor(logger.New("error")))
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/admin/payments", admin.RequirePermission(rbac.OrdersRead)(h.List()))

	for orderID, want := range map[string]int{"ord-1": 1, "ord-2": 0} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/payments?order_id="+orderID, nil)
		mux.ServeHTTP(rec, testhelper.AdminRequest(req, "admin-1"))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body: %s", orderID, rec.Code, rec.Body.String())
		}
		var envelope struct {
			Data struct {
				Payments []map[string]interface{} `json:"payments"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if len(envelope.Data.Payments) != want {
			t.Fatalf("%s: payments = %v, want %d", orderID, envelope.Data.Payments, want)
		}
		if want == 1 && envelope.Data.Payments[0]["settle_by_hand"] != true {
			t.Fatalf("pending plugin payment: settle_by_hand = %v", envelope.Data.Payments[0]["settle_by_hand"])
		}
	}
	if repo.last != (payment.ListFilter{}) {
		t.Fatalf("order filter must not page the whole ledger: %+v", repo.last)
	}
}
