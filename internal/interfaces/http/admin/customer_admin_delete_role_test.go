package admin_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/application/account"
	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/auth/testhelper"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// memDeleteCustomerRepo keeps customers in memory. Delete removes any role on
// purpose, so these tests prove the account service refuses admin roles on its
// own (the Postgres statement guard is tested in the postgres package).
type memDeleteCustomerRepo struct {
	*mockAdminCustomerRepo
	customers map[string]*customer.Customer
}

func newMemDeleteCustomerRepo() *memDeleteCustomerRepo {
	return &memDeleteCustomerRepo{
		mockAdminCustomerRepo: &mockAdminCustomerRepo{},
		customers:             map[string]*customer.Customer{},
	}
}

func (r *memDeleteCustomerRepo) seed(t *testing.T, id string, role customer.Role) {
	t.Helper()
	c, err := customer.NewCustomer(id, id+"@example.com")
	if err != nil {
		t.Fatalf("NewCustomer: %v", err)
	}
	c.Role = role
	r.customers[id] = &c
}

func (r *memDeleteCustomerRepo) FindByID(_ context.Context, id string) (*customer.Customer, error) {
	c, ok := r.customers[id]
	if !ok {
		return nil, nil
	}
	cp := *c
	return &cp, nil
}

func (r *memDeleteCustomerRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.customers[id]; !ok {
		return apperror.NotFound("customer not found")
	}
	delete(r.customers, id)
	return nil
}

type memDeleteConsentRepo struct{}

func (memDeleteConsentRepo) FindByCustomerID(context.Context, string) (*legal.Consent, error) {
	return nil, nil
}
func (memDeleteConsentRepo) Upsert(context.Context, *legal.Consent) error     { return nil }
func (memDeleteConsentRepo) DeleteByCustomerID(context.Context, string) error { return nil }

func newCustomerDeleteRoleRouter(repo *memDeleteCustomerRepo, sink *auditSink) *http.ServeMux {
	log := logger.NewWithWriter(io.Discard, "error")
	svc := account.NewService(repo, memDeleteConsentRepo{}, event.NewBus(log), log, nil)
	h := admin.NewCustomerAdminHandlerWithAuditorAndDeleter(repo, svc, adminapp.NewAuditor(sink))
	return newCustomerAdminRouterWithAudit(h)
}

func TestCustomerAdminHandler_Delete_AdminRoleRefused(t *testing.T) {
	for _, role := range []customer.Role{customer.RoleAdmin, customer.RoleManager} {
		t.Run(string(role), func(t *testing.T) {
			repo := newMemDeleteCustomerRepo()
			repo.seed(t, "staff-1", role)
			sink := &auditSink{}
			mux := newCustomerDeleteRoleRouter(repo, sink)

			rec := httptest.NewRecorder()
			req := httptest.NewRequest("DELETE", "/api/v1/admin/customers/staff-1", nil)
			req = testhelper.AdminRequest(req, "admin-1")
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusUnprocessableEntity, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "Admin users") {
				t.Errorf("body = %s, want hint to use Admin users", rec.Body.String())
			}
			if _, ok := repo.customers["staff-1"]; !ok {
				t.Fatal("admin-role account was deleted")
			}

			entry := sink.Last(t)
			if entry.event != "admin.action.failed" {
				t.Fatalf("event = %q, want admin.action.failed", entry.event)
			}
			if got := entry.context["action"]; got != adminapp.AuditCustomerDelete {
				t.Errorf("action = %v, want %q", got, adminapp.AuditCustomerDelete)
			}
			if got := entry.context["resource_id"]; got != "staff-1" {
				t.Errorf("resource_id = %v, want staff-1", got)
			}
			if got, _ := entry.context["error"].(string); !strings.Contains(got, "admin role") {
				t.Errorf("error = %q, want admin role refusal", got)
			}
		})
	}
}

func TestCustomerAdminHandler_Delete_CustomerRoleDeleted(t *testing.T) {
	repo := newMemDeleteCustomerRepo()
	repo.seed(t, "cust-1", customer.RoleCustomer)
	sink := &auditSink{}
	mux := newCustomerDeleteRoleRouter(repo, sink)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", "/api/v1/admin/customers/cust-1", nil)
	req = testhelper.AdminRequest(req, "admin-1")
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if _, ok := repo.customers["cust-1"]; ok {
		t.Fatal("customer should have been deleted")
	}
	if got := sink.Last(t).context["result"]; got != "success" {
		t.Errorf("result = %v, want success", got)
	}
}
