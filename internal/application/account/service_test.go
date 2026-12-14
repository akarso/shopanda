package account_test

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/akarso/shopanda/internal/application/account"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/domain/legal"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// ── mocks ───────────────────────────────────────────────────────────────

type mockCustomerRepo struct {
	findByIDFn func(ctx context.Context, id string) (*customer.Customer, error)
	deleteFn   func(ctx context.Context, id string) error
}

func (m *mockCustomerRepo) FindByID(ctx context.Context, id string) (*customer.Customer, error) {
	if m.findByIDFn != nil {
		return m.findByIDFn(ctx, id)
	}
	return nil, nil
}
func (m *mockCustomerRepo) FindByEmail(context.Context, string) (*customer.Customer, error) {
	return nil, nil
}
func (m *mockCustomerRepo) Create(context.Context, *customer.Customer) error            { return nil }
func (m *mockCustomerRepo) UpdateProfile(context.Context, string, string, string) error { return nil }
func (m *mockCustomerRepo) SetPendingEmailNonce(context.Context, string, string) error  { return nil }
func (m *mockCustomerRepo) ConfirmEmailChange(context.Context, string, string, string) error {
	return nil
}
func (m *mockCustomerRepo) MarkEmailVerified(context.Context, string) error { return nil }
func (m *mockCustomerRepo) ListCustomers(context.Context, int, int) ([]customer.Customer, error) {
	return nil, nil
}
func (m *mockCustomerRepo) BumpTokenGeneration(context.Context, string) error { return nil }
func (m *mockCustomerRepo) ChangePasswordAndBumpTokenGeneration(context.Context, string, string) error {
	return nil
}
func (m *mockCustomerRepo) Delete(ctx context.Context, id string) error {
	if m.deleteFn != nil {
		return m.deleteFn(ctx, id)
	}
	return nil
}

type mockConsentRepo struct {
	deleteByCustomerIDFn func(ctx context.Context, customerID string) error
}

func (m *mockConsentRepo) FindByCustomerID(context.Context, string) (*legal.Consent, error) {
	return nil, nil
}
func (m *mockConsentRepo) Upsert(context.Context, *legal.Consent) error { return nil }
func (m *mockConsentRepo) DeleteByCustomerID(ctx context.Context, customerID string) error {
	if m.deleteByCustomerIDFn != nil {
		return m.deleteByCustomerIDFn(ctx, customerID)
	}
	return nil
}

func testLogger() logger.Logger {
	return logger.NewWithWriter(io.Discard, "error")
}

// ── tests ───────────────────────────────────────────────────────────────

func TestDeleteAccount_OK(t *testing.T) {
	var deletedCustomerID, deletedConsentID string

	customers := &mockCustomerRepo{
		deleteFn: func(_ context.Context, id string) error {
			deletedCustomerID = id
			return nil
		},
	}
	consents := &mockConsentRepo{
		deleteByCustomerIDFn: func(_ context.Context, id string) error {
			deletedConsentID = id
			return nil
		},
	}

	log := testLogger()
	bus := event.NewBus(log)
	var published bool
	bus.On(customer.EventCustomerDeleted, func(_ context.Context, e event.Event) error {
		data, ok := e.Data.(customer.CustomerDeletedData)
		if !ok {
			t.Fatalf("event data type = %T, want CustomerDeletedData", e.Data)
		}
		if data.CustomerID != "cust-42" {
			t.Fatalf("event CustomerID = %q, want cust-42", data.CustomerID)
		}
		published = true
		return nil
	})

	svc := account.NewService(customers, consents, bus, log, nil)
	err := svc.DeleteAccount(context.Background(), "cust-42")
	if err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if deletedConsentID != "cust-42" {
		t.Fatalf("consent deleted for %q, want cust-42", deletedConsentID)
	}
	if deletedCustomerID != "cust-42" {
		t.Fatalf("customer deleted for %q, want cust-42", deletedCustomerID)
	}
	if !published {
		t.Fatal("expected customer.deleted event to be published")
	}
}

func TestDeleteAccount_ConsentDeleteFails(t *testing.T) {
	customers := &mockCustomerRepo{}
	consents := &mockConsentRepo{
		deleteByCustomerIDFn: func(context.Context, string) error {
			return errors.New("consent gone")
		},
	}
	log := testLogger()
	bus := event.NewBus(log)
	svc := account.NewService(customers, consents, bus, log, nil)
	err := svc.DeleteAccount(context.Background(), "cust-1")
	if err == nil {
		t.Fatal("expected error when consent delete fails")
	}
}

func TestDeleteAccount_CustomerDeleteFails(t *testing.T) {
	customers := &mockCustomerRepo{
		deleteFn: func(context.Context, string) error {
			return errors.New("db down")
		},
	}
	consents := &mockConsentRepo{}
	log := testLogger()
	bus := event.NewBus(log)
	svc := account.NewService(customers, consents, bus, log, nil)
	err := svc.DeleteAccount(context.Background(), "cust-1")
	if err == nil {
		t.Fatal("expected error when customer delete fails")
	}
}

func customerWithRole(t *testing.T, id string, role customer.Role) *customer.Customer {
	t.Helper()
	c, err := customer.NewCustomer(id, id+"@example.com")
	if err != nil {
		t.Fatalf("NewCustomer: %v", err)
	}
	c.Role = role
	return &c
}

func TestDeleteAccount_AdminRoleRefused(t *testing.T) {
	for _, role := range []customer.Role{customer.RoleAdmin, customer.RoleManager, customer.RoleEditor, customer.RoleSupport} {
		t.Run(string(role), func(t *testing.T) {
			var customerDeleted, consentDeleted bool
			customers := &mockCustomerRepo{
				findByIDFn: func(_ context.Context, id string) (*customer.Customer, error) {
					return customerWithRole(t, id, role), nil
				},
				deleteFn: func(context.Context, string) error {
					customerDeleted = true
					return nil
				},
			}
			consents := &mockConsentRepo{
				deleteByCustomerIDFn: func(context.Context, string) error {
					consentDeleted = true
					return nil
				},
			}
			log := testLogger()
			bus := event.NewBus(log)
			var published bool
			bus.On(customer.EventCustomerDeleted, func(context.Context, event.Event) error {
				published = true
				return nil
			})

			svc := account.NewService(customers, consents, bus, log, nil)
			err := svc.DeleteAccount(context.Background(), "admin-1")
			if !apperror.Is(err, apperror.CodeValidation) {
				t.Fatalf("err = %v, want validation", err)
			}
			if customerDeleted || consentDeleted {
				t.Fatalf("deleted customer=%v consent=%v, want nothing deleted", customerDeleted, consentDeleted)
			}
			if published {
				t.Fatal("customer.deleted must not be published")
			}
		})
	}
}

func TestDeleteAccount_CustomerRoleDeleted(t *testing.T) {
	var customerDeleted bool
	customers := &mockCustomerRepo{
		findByIDFn: func(_ context.Context, id string) (*customer.Customer, error) {
			return customerWithRole(t, id, customer.RoleCustomer), nil
		},
		deleteFn: func(context.Context, string) error {
			customerDeleted = true
			return nil
		},
	}
	log := testLogger()
	svc := account.NewService(customers, &mockConsentRepo{}, event.NewBus(log), log, nil)
	if err := svc.DeleteAccount(context.Background(), "cust-1"); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if !customerDeleted {
		t.Fatal("customer should have been deleted")
	}
}

// The repo refuses a row that is no longer a customer (promoted after the
// service read it); the refusal must reach the caller unchanged and no event
// is published.
func TestDeleteAccount_RepoRefusalIsValidation(t *testing.T) {
	customers := &mockCustomerRepo{
		findByIDFn: func(_ context.Context, id string) (*customer.Customer, error) {
			return customerWithRole(t, id, customer.RoleCustomer), nil
		},
		deleteFn: func(context.Context, string) error {
			return apperror.Validation("account has an admin role")
		},
	}
	log := testLogger()
	bus := event.NewBus(log)
	var published bool
	bus.On(customer.EventCustomerDeleted, func(context.Context, event.Event) error {
		published = true
		return nil
	})
	svc := account.NewService(customers, &mockConsentRepo{}, bus, log, nil)
	err := svc.DeleteAccount(context.Background(), "cust-1")
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("err = %v, want validation", err)
	}
	if published {
		t.Fatal("customer.deleted must not be published")
	}
}

func TestDeleteAccount_FindFails(t *testing.T) {
	var customerDeleted bool
	customers := &mockCustomerRepo{
		findByIDFn: func(context.Context, string) (*customer.Customer, error) {
			return nil, errors.New("db down")
		},
		deleteFn: func(context.Context, string) error {
			customerDeleted = true
			return nil
		},
	}
	log := testLogger()
	svc := account.NewService(customers, &mockConsentRepo{}, event.NewBus(log), log, nil)
	if err := svc.DeleteAccount(context.Background(), "cust-1"); err == nil {
		t.Fatal("expected error when customer lookup fails")
	}
	if customerDeleted {
		t.Fatal("customer must not be deleted when lookup fails")
	}
}

func TestNewService_Panics(t *testing.T) {
	log := testLogger()
	bus := event.NewBus(log)
	customers := &mockCustomerRepo{}
	consents := &mockConsentRepo{}

	cases := []struct {
		name string
		fn   func()
	}{
		{"nil customers", func() { account.NewService(nil, consents, bus, log, nil) }},
		{"nil consents", func() { account.NewService(customers, nil, bus, log, nil) }},
		{"nil bus", func() { account.NewService(customers, consents, nil, log, nil) }},
		{"nil log", func() { account.NewService(customers, consents, bus, nil, nil) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Fatal("expected panic")
				}
			}()
			tc.fn()
		})
	}
}
