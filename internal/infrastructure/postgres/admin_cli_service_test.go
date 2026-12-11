package postgres_test

import (
	"context"
	"testing"

	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/password"
)

// PR-1969: CLI helpers create, set the password of, and disable an admin.
func TestAdminUserCLI_CreateSetPasswordDisable(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()
	svc := adminuserApp.NewService(repo)

	// A second active admin so disabling the new one is allowed.
	other := mustNewCustomer(t, "cli-keep-"+id.New()+"@example.com")
	other.Role = customer.RoleAdmin
	if err := repo.Create(ctx, &other); err != nil {
		t.Fatalf("Create other: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM customers WHERE id = $1", other.ID) })

	email := "cli-" + id.New() + "@example.com"
	c, err := svc.Create(ctx, adminuserApp.CreateInput{Email: email, Password: "first-pass1", FirstName: "Ops", Role: customer.RoleAdmin})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM customers WHERE id = $1", c.ID) })

	if err := svc.SetPasswordByEmail(ctx, email, "second-pass2"); err != nil {
		t.Fatalf("SetPasswordByEmail: %v", err)
	}
	got, err := repo.FindByID(ctx, c.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if err := password.Compare(got.PasswordHash, "second-pass2"); err != nil {
		t.Fatal("new password does not verify")
	}
	if got.TokenGeneration != c.TokenGeneration+1 {
		t.Fatalf("token generation = %d, want %d", got.TokenGeneration, c.TokenGeneration+1)
	}

	if _, err := svc.DisableByEmail(ctx, email); err != nil {
		t.Fatalf("DisableByEmail: %v", err)
	}
	got, _ = repo.FindByID(ctx, c.ID)
	if got.Status != customer.StatusDisabled || got.TokenGeneration != c.TokenGeneration+2 {
		t.Fatalf("status = %v, token generation = %d; want disabled, %d", got.Status, got.TokenGeneration, c.TokenGeneration+2)
	}
}
