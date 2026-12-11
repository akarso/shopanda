package postgres_test

import (
	"context"
	"database/sql"
	"io"
	"testing"

	"github.com/akarso/shopanda/internal/application/account"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// staleReadTxCustomerRepo is staleReadCustomerRepo that keeps transaction
// binding, so account.Service still takes its transactional delete path.
type staleReadTxCustomerRepo struct {
	staleReadCustomerRepo
	repo *postgres.CustomerRepo
}

func (r *staleReadTxCustomerRepo) WithTx(tx *sql.Tx) customer.CustomerRepository {
	return r.repo.WithTx(tx)
}

// A customer promoted to an admin role after the service read it must not be
// deleted: the delete statement refuses the row, the transaction rolls back
// (consent row kept) and the caller gets the validation error.
func TestAccountService_DeleteAccount_PromotedDuringDeleteKept(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	consents, err := postgres.NewConsentRepo(db)
	if err != nil {
		t.Fatalf("NewConsentRepo: %v", err)
	}
	ctx := context.Background()

	customerID := seedConsentCustomer(t, db, "promoted-during-delete@example.com")
	if err := consents.Upsert(ctx, mustNewConsent(t, customerID)); err != nil {
		t.Fatalf("Upsert consent: %v", err)
	}

	stale := &staleReadTxCustomerRepo{
		staleReadCustomerRepo: staleReadCustomerRepo{CustomerRepository: repo},
		repo:                  repo,
	}
	stale.afterFind = func() {
		mustExec(t, db, "UPDATE customers SET role = 'manager' WHERE id = $1", customerID)
	}
	log := logger.NewWithWriter(io.Discard, "error")
	svc := account.NewService(stale, consents, event.NewBus(log), log, db)

	err = svc.DeleteAccount(ctx, customerID)
	if !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("DeleteAccount err = %v, want validation", err)
	}
	if got := mustFindCustomer(t, repo, customerID); got.Role != customer.RoleManager {
		t.Errorf("role = %q, want manager", got.Role)
	}
	consent, err := consents.FindByCustomerID(ctx, customerID)
	if err != nil || consent == nil {
		t.Fatalf("consent after refused delete = %v, %v; want kept (tx rolled back)", consent, err)
	}
}

func TestAccountService_DeleteAccount_CustomerInTx(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	consents, err := postgres.NewConsentRepo(db)
	if err != nil {
		t.Fatalf("NewConsentRepo: %v", err)
	}
	ctx := context.Background()

	customerID := seedConsentCustomer(t, db, "delete-in-tx@example.com")
	if err := consents.Upsert(ctx, mustNewConsent(t, customerID)); err != nil {
		t.Fatalf("Upsert consent: %v", err)
	}
	log := logger.NewWithWriter(io.Discard, "error")
	svc := account.NewService(repo, consents, event.NewBus(log), log, db)

	if err := svc.DeleteAccount(ctx, customerID); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	got, err := repo.FindByID(ctx, customerID)
	if err != nil || got != nil {
		t.Fatalf("FindByID after delete = %v, %v; want nil, nil", got, err)
	}
}
