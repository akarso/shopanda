package admin_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	returnsApp "github.com/akarso/shopanda/internal/application/returns"
	"github.com/akarso/shopanda/internal/domain/order"
	domainReturns "github.com/akarso/shopanda/internal/domain/returns"
	"github.com/akarso/shopanda/internal/domain/shared"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PR-1933 (F17): storefront Get/Cancel (JSON and SSR) need the caller's
// customer id on the return; a return with no customer is not reachable.

func returnOwnerFixture(t *testing.T, ord *order.Order, returnCustomer string) (*returnsApp.Service, *returnHTTPReturnRepo) {
	t.Helper()
	repo := &returnHTTPReturnRepo{byID: make(map[string]*domainReturns.Return)}
	item, err := domainReturns.NewItem("v1", "SKU-1", "Widget", 1, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	ret, err := domainReturns.NewReturn("r1", ord.ID, returnCustomer, "damaged", "EUR", []domainReturns.Item{item})
	if err != nil {
		t.Fatalf("NewReturn: %v", err)
	}
	repo.byID[ret.ID] = &ret
	log := logger.NewWithWriter(io.Discard, "info")
	svc := returnsApp.NewService(repo, &returnHTTPOrderRepo{order: ord}, &returnHTTPStockRepo{qty: map[string]int{"v1": 5}},
		returnHTTPVariantRepo{}, &returnHTTPPaymentRepo{}, nil, event.NewBus(log), log)
	return svc, repo
}

func returnHTTPGuestPaidOrder(t *testing.T) *order.Order {
	t.Helper()
	item, err := order.NewItem("v1", "SKU-1", "Widget", 2, shared.MustNewMoney(1000, "EUR"))
	if err != nil {
		t.Fatalf("NewItem: %v", err)
	}
	ord, err := order.NewOrder("o1", "", "guest@example.com", "EUR", []order.Item{item})
	if err != nil {
		t.Fatalf("NewOrder: %v", err)
	}
	if err := ord.Confirm(); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := ord.MarkPaid(); err != nil {
		t.Fatalf("MarkPaid: %v", err)
	}
	return &ord
}

func returnAccountMux(svc *returnsApp.Service) http.Handler {
	h := storefront.NewReturnAccountHandler(svc)
	sf := storefront.NewStorefrontHandler(nil, nil, nil, nil, nil, nil).WithReturns(svc)
	requireAuth := storefront.RequireAuth()
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/account/returns/{returnId}", requireAuth(h.Get()))
	mux.Handle("POST /api/v1/account/returns/{returnId}/cancel", requireAuth(h.Cancel()))
	mux.Handle("POST /api/v1/orders/{orderId}/returns", requireAuth(h.Request()))
	mux.Handle("GET /api/v1/orders/{orderId}/returns", requireAuth(h.ListByOrder()))
	mux.Handle("GET /api/v1/orders/{orderId}/returnable-lines", requireAuth(h.ReturnableLines()))
	mux.Handle("POST /account/returns/{returnId}/cancel", sf.AccountReturnCancel())
	return mux
}

func serveAs(mux http.Handler, method, path, customerID, body string) *httptest.ResponseRecorder {
	var rdr io.Reader
	if body != "" {
		rdr = bytes.NewBufferString(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	if method == http.MethodPost && body == "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req = testhelper.CustomerRequest(req, customerID)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestReturnAccount_ReturnWithoutCustomer_NotReachable(t *testing.T) {
	svc, repo := returnOwnerFixture(t, returnHTTPGuestPaidOrder(t), "")
	mux := returnAccountMux(svc)

	if rec := serveAs(mux, http.MethodGet, "/api/v1/account/returns/r1", "cB", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("JSON get status = %d, want 403; body: %s", rec.Code, rec.Body.String())
	}
	if rec := serveAs(mux, http.MethodPost, "/api/v1/account/returns/r1/cancel", "cB", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("JSON cancel status = %d, want 403; body: %s", rec.Code, rec.Body.String())
	}
	if rec := serveAs(mux, http.MethodPost, "/account/returns/r1/cancel", "cB", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("SSR cancel status = %d, want 404; location: %s", rec.Code, rec.Header().Get("Location"))
	}
	if got := repo.byID["r1"].Status(); got != domainReturns.StatusRequested {
		t.Fatalf("return status = %q, want requested", got)
	}
}

func TestReturnAccount_GuestOrder_SignedInCustomerRefused(t *testing.T) {
	svc, repo := returnOwnerFixture(t, returnHTTPGuestPaidOrder(t), "")
	mux := returnAccountMux(svc)

	if rec := serveAs(mux, http.MethodGet, "/api/v1/orders/o1/returnable-lines", "cB", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("returnable-lines status = %d, want 403; body: %s", rec.Code, rec.Body.String())
	}
	if rec := serveAs(mux, http.MethodGet, "/api/v1/orders/o1/returns", "cB", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("list order returns status = %d, want 403; body: %s", rec.Code, rec.Body.String())
	}
	body := `{"reason":"wrong size","lines":[{"variant_id":"v1","quantity":1}]}`
	if rec := serveAs(mux, http.MethodPost, "/api/v1/orders/o1/returns", "cB", body); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("request status = %d, want 422; body: %s", rec.Code, rec.Body.String())
	}
	if len(repo.byID) != 1 {
		t.Fatalf("returns = %d, want only the seeded one", len(repo.byID))
	}
}

func TestReturnAccount_OwnerGetAndCancel(t *testing.T) {
	t.Run("json", func(t *testing.T) {
		svc, repo := returnOwnerFixture(t, returnHTTPPaidOrder(t), "c1")
		mux := returnAccountMux(svc)
		if rec := serveAs(mux, http.MethodGet, "/api/v1/account/returns/r1", "cB", ""); rec.Code != http.StatusForbidden {
			t.Fatalf("foreign get status = %d, want 403", rec.Code)
		}
		if rec := serveAs(mux, http.MethodGet, "/api/v1/account/returns/r1", "c1", ""); rec.Code != http.StatusOK {
			t.Fatalf("get status = %d; body: %s", rec.Code, rec.Body.String())
		}
		if rec := serveAs(mux, http.MethodPost, "/api/v1/account/returns/r1/cancel", "c1", ""); rec.Code != http.StatusOK {
			t.Fatalf("cancel status = %d; body: %s", rec.Code, rec.Body.String())
		}
		if got := repo.byID["r1"].Status(); got != domainReturns.StatusCancelled {
			t.Fatalf("return status = %q, want cancelled", got)
		}
	})
	t.Run("ssr", func(t *testing.T) {
		svc, repo := returnOwnerFixture(t, returnHTTPPaidOrder(t), "c1")
		mux := returnAccountMux(svc)
		if rec := serveAs(mux, http.MethodPost, "/account/returns/r1/cancel", "cB", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("foreign SSR cancel status = %d, want 404", rec.Code)
		}
		rec := serveAs(mux, http.MethodPost, "/account/returns/r1/cancel", "c1", "")
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/account/returns?cancelled=1" {
			t.Fatalf("SSR cancel = %d %q", rec.Code, rec.Header().Get("Location"))
		}
		if got := repo.byID["r1"].Status(); got != domainReturns.StatusCancelled {
			t.Fatalf("return status = %q, want cancelled", got)
		}
	})
}
