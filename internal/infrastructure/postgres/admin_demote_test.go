package postgres_test

import (
	"context"
	"testing"

	adminuserApp "github.com/akarso/shopanda/internal/application/adminuser"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
)

// PR-1997: demoting an admin user to customer persists the role, ends its
// sessions, and the account can then be deleted like any customer.
func TestAdminUser_DemoteToCustomer_ThenDeletable(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	seed := func(role customer.Role) customer.Customer {
		c := mustNewCustomer(t, "demote-"+id.New()+"@example.com")
		c.Role = role
		if err := repo.Create(ctx, &c); err != nil {
			t.Fatalf("Create: %v", err)
		}
		t.Cleanup(func() { db.Exec("DELETE FROM customers WHERE id = $1", c.ID) })
		return c
	}
	actor := seed(customer.RoleAdmin)
	target := seed(customer.RoleAdmin)

	svc := adminuserApp.NewService(repo)
	if _, err := svc.Update(ctx, actor.ID, target.ID, adminuserApp.UpdateInput{Role: customer.RoleCustomer, Status: customer.StatusActive}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := repo.FindByID(ctx, target.ID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.Role != customer.RoleCustomer {
		t.Fatalf("role = %q, want customer", got.Role)
	}
	if got.TokenGeneration != target.TokenGeneration+1 {
		t.Fatalf("token generation = %d, want %d", got.TokenGeneration, target.TokenGeneration+1)
	}
	if err := repo.Delete(ctx, target.ID); err != nil {
		t.Fatalf("Delete after demotion: %v", err)
	}
}
