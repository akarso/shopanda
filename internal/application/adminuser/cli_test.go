package adminuser_test

import (
	"context"
	"testing"

	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	"github.com/akarso/shopanda/internal/domain/customer"
)

// PR-1969: server CLI helpers act by email with no signed-in actor.

func TestService_SetPasswordByEmail(t *testing.T) {
	admin := &customer.Customer{ID: "u1", Email: "a@example.com", Role: customer.RoleAdmin, Status: customer.StatusActive}
	repo := &stubAdminUserRepo{byEmail: map[string]*customer.Customer{"a@example.com": admin}}
	svc := adminuserApp.NewService(repo)

	if err := svc.SetPasswordByEmail(context.Background(), " A@Example.com ", "short"); err == nil {
		t.Fatal("expected short password to fail")
	}
	if repo.pwChanged {
		t.Fatal("password changed despite validation error")
	}
	if err := svc.SetPasswordByEmail(context.Background(), " A@Example.com ", "longenough1"); err != nil {
		t.Fatalf("SetPasswordByEmail: %v", err)
	}
	if !repo.pwChanged {
		t.Fatal("expected password change with token bump")
	}
}

func TestService_SetPasswordByEmail_NotAdmin(t *testing.T) {
	shopper := &customer.Customer{ID: "c1", Email: "c@example.com", Role: customer.RoleCustomer, Status: customer.StatusActive}
	repo := &stubAdminUserRepo{byEmail: map[string]*customer.Customer{"c@example.com": shopper}}
	svc := adminuserApp.NewService(repo)
	if err := svc.SetPasswordByEmail(context.Background(), "c@example.com", "longenough1"); err == nil {
		t.Fatal("expected refusal for a non-admin account")
	}
	if err := svc.SetPasswordByEmail(context.Background(), "missing@example.com", "longenough1"); err == nil {
		t.Fatal("expected not found for unknown email")
	}
	if repo.pwChanged {
		t.Fatal("password changed for non-admin")
	}
}

func TestService_DisableByEmail(t *testing.T) {
	target := &customer.Customer{ID: "u2", Email: "m@example.com", Role: customer.RoleManager, Status: customer.StatusActive, TokenGeneration: 1}
	repo := &stubAdminUserRepo{byEmail: map[string]*customer.Customer{"m@example.com": target}}
	svc := adminuserApp.NewService(repo)

	got, err := svc.DisableByEmail(context.Background(), "m@example.com")
	if err != nil {
		t.Fatalf("DisableByEmail: %v", err)
	}
	if got.Status != customer.StatusDisabled || repo.updated == nil || repo.updated.TokenGeneration != 2 {
		t.Fatalf("status = %v, updated = %+v; want disabled with token bump", got.Status, repo.updated)
	}

	// Already disabled: no second write.
	repo.updated = nil
	if _, err := svc.DisableByEmail(context.Background(), "m@example.com"); err != nil {
		t.Fatalf("second DisableByEmail: %v", err)
	}
	if repo.updated != nil {
		t.Fatal("already disabled account written again")
	}
}

func TestService_DisableByEmail_LastAdminRefused(t *testing.T) {
	admin := &customer.Customer{ID: "u1", Email: "a@example.com", Role: customer.RoleAdmin, Status: customer.StatusActive}
	repo := &stubAdminUserRepo{byEmail: map[string]*customer.Customer{"a@example.com": admin}, admins: 1}
	svc := adminuserApp.NewService(repo)
	if _, err := svc.DisableByEmail(context.Background(), "a@example.com"); err == nil {
		t.Fatal("expected last active admin disable to fail")
	}
}
