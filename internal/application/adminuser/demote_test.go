package adminuser_test

import (
	"context"
	"errors"
	"testing"

	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// PR-1997: an admin user can be demoted to an ordinary customer.
func TestService_Update_DemoteToCustomer_RevokesSessions(t *testing.T) {
	target := &customer.Customer{ID: "u2", Role: customer.RoleManager, Status: customer.StatusActive, TokenGeneration: 3}
	repo := &stubAdminUserRepo{byID: map[string]*customer.Customer{"u2": target}}
	svc := adminuserApp.NewService(repo)

	got, err := svc.Update(context.Background(), "u1", "u2", adminuserApp.UpdateInput{
		FirstName: "Morgan", LastName: "Lee", Role: customer.RoleCustomer, Status: customer.StatusActive,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.Role != customer.RoleCustomer || repo.updated == nil || repo.updated.Role != customer.RoleCustomer {
		t.Fatalf("role = %v, want customer", got.Role)
	}
	if repo.updated.TokenGeneration != 4 {
		t.Errorf("token generation = %d, want 4 (sessions end on demotion)", repo.updated.TokenGeneration)
	}
}

func TestService_Update_DemoteToCustomer_NotOwnRole(t *testing.T) {
	self := &customer.Customer{ID: "u1", Role: customer.RoleAdmin, Status: customer.StatusActive}
	repo := &stubAdminUserRepo{byID: map[string]*customer.Customer{"u1": self}, admins: 2}
	svc := adminuserApp.NewService(repo)

	_, err := svc.Update(context.Background(), "u1", "u1", adminuserApp.UpdateInput{Role: customer.RoleCustomer, Status: customer.StatusActive})
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeForbidden {
		t.Fatalf("err = %v, want forbidden", err)
	}
	if repo.updated != nil {
		t.Fatal("own role was changed")
	}
}

func TestService_Update_DemoteToCustomer_NotLastAdmin(t *testing.T) {
	admin := &customer.Customer{ID: "u1", Role: customer.RoleAdmin, Status: customer.StatusActive}
	repo := &stubAdminUserRepo{byID: map[string]*customer.Customer{"u1": admin}, admins: 1}
	svc := adminuserApp.NewService(repo)

	if _, err := svc.Update(context.Background(), "u2", "u1", adminuserApp.UpdateInput{Role: customer.RoleCustomer, Status: customer.StatusActive}); err == nil {
		t.Fatal("expected last admin demotion to fail")
	}
}

func TestService_Create_RefusesCustomerRole(t *testing.T) {
	svc := adminuserApp.NewService(&stubAdminUserRepo{})
	_, err := svc.Create(context.Background(), adminuserApp.CreateInput{Email: "a@example.com", Password: "password123", Role: customer.RoleCustomer})
	if err == nil {
		t.Fatal("expected create with customer role to fail")
	}
}

func TestService_Update_RoleChangeWithinAdminRoles_KeepsSessions(t *testing.T) {
	target := &customer.Customer{ID: "u2", Role: customer.RoleManager, Status: customer.StatusActive, TokenGeneration: 3}
	repo := &stubAdminUserRepo{byID: map[string]*customer.Customer{"u2": target}}
	svc := adminuserApp.NewService(repo)
	if _, err := svc.Update(context.Background(), "u1", "u2", adminuserApp.UpdateInput{Role: customer.RoleEditor, Status: customer.StatusActive}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if repo.updated.TokenGeneration != 3 {
		t.Errorf("token generation = %d, want 3 (unchanged)", repo.updated.TokenGeneration)
	}
}
