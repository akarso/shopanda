package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
)

// ensureMigrations runs all migrations. Delegates to ensureProductsTable which
// applies the full migration set.
func ensureMigrations(t *testing.T, db *sql.DB) {
	t.Helper()
	ensureProductsTable(t, db)
}

func mustNewCustomer(t *testing.T, email string) customer.Customer {
	t.Helper()
	c, err := customer.NewCustomer(id.New(), email)
	if err != nil {
		t.Fatalf("NewCustomer: %v", err)
	}
	return c
}

func TestCustomerRepo_CreateAndFindByID(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCustomer(t, "alice@example.com")
	c.FirstName = "Alice"
	c.LastName = "Smith"

	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("FindByID returned nil")
	}
	if got.ID != c.ID {
		t.Errorf("ID = %q, want %q", got.ID, c.ID)
	}
	if got.Email != "alice@example.com" {
		t.Errorf("Email = %q, want alice@example.com", got.Email)
	}
	if got.FirstName != "Alice" {
		t.Errorf("FirstName = %q, want Alice", got.FirstName)
	}
	if got.LastName != "Smith" {
		t.Errorf("LastName = %q, want Smith", got.LastName)
	}
	if got.Status != customer.StatusActive {
		t.Errorf("Status = %q, want active", got.Status)
	}
}

func TestCustomerRepo_FindByID_NotFound(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	got, err := repo.FindByID(context.Background(), id.New())
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got != nil {
		t.Error("expected nil for non-existent ID")
	}
}

func TestCustomerRepo_FindByEmail(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCustomer(t, "bob@example.com")
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.FindByEmail(ctx, "bob@example.com")
	if err != nil {
		t.Fatalf("FindByEmail: %v", err)
	}
	if got == nil {
		t.Fatal("FindByEmail returned nil")
	}
	if got.Email != "bob@example.com" {
		t.Errorf("Email = %q, want bob@example.com", got.Email)
	}
}

func TestCustomerRepo_FindByEmail_CaseInsensitive(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCustomer(t, "Mixed@Example.com")
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.FindByEmail(ctx, "mixed@example.com")
	if err != nil {
		t.Fatalf("FindByEmail: %v", err)
	}
	if got == nil {
		t.Fatal("FindByEmail returned nil")
	}
	if got.ID != c.ID {
		t.Fatalf("ID = %q, want %q", got.ID, c.ID)
	}

	got, err = repo.FindByEmail(ctx, "  mixed@example.com  ")
	if err != nil {
		t.Fatalf("FindByEmail padded: %v", err)
	}
	if got == nil || got.ID != c.ID {
		t.Fatalf("FindByEmail padded = %#v, want ID %q", got, c.ID)
	}
}

func TestCustomerRepo_FindByEmail_NotFound(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	got, err := repo.FindByEmail(context.Background(), "nobody@example.com")
	if err != nil {
		t.Fatalf("FindByEmail: %v", err)
	}
	if got != nil {
		t.Error("expected nil for non-existent email")
	}
}

func TestCustomerRepo_Create_DuplicateEmail(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	c1 := mustNewCustomer(t, "dup@example.com")
	if err := repo.Create(ctx, &c1); err != nil {
		t.Fatalf("Create first: %v", err)
	}

	c2 := mustNewCustomer(t, "dup@example.com")
	err = repo.Create(ctx, &c2)
	if err == nil {
		t.Fatal("expected error for duplicate email")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) {
		t.Fatalf("expected *apperror.Error, got %T", err)
	}
	if appErr.Code != apperror.CodeConflict {
		t.Errorf("Code = %q, want conflict", appErr.Code)
	}
}

func newCustomerRepoForTest(t *testing.T) (*postgres.CustomerRepo, context.Context) {
	t.Helper()
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })
	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	return repo, context.Background()
}

func mustFindCustomer(t *testing.T, repo *postgres.CustomerRepo, customerID string) *customer.Customer {
	t.Helper()
	got, err := repo.FindByID(context.Background(), customerID)
	if err != nil || got == nil {
		t.Fatalf("FindByID: %v, %v", got, err)
	}
	return got
}

func TestCustomerRepo_UpdateProfile_WritesOnlyNames(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	c := mustNewCustomer(t, "update@example.com")
	c.PasswordHash = "hash-1"
	c.PendingEmailNonce = "nonce-1"
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.UpdateProfile(ctx, c.ID, "Updated", "Name"); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	got := mustFindCustomer(t, repo, c.ID)
	if got.FirstName != "Updated" || got.LastName != "Name" {
		t.Errorf("name = %q %q, want Updated Name", got.FirstName, got.LastName)
	}
	if got.Email != c.Email || got.PasswordHash != "hash-1" || got.PendingEmailNonce != "nonce-1" || got.TokenGeneration != 0 {
		t.Errorf("other columns changed: %+v", got)
	}
	if !got.UpdatedAt.After(c.UpdatedAt) {
		t.Errorf("UpdatedAt = %v, want after %v", got.UpdatedAt, c.UpdatedAt)
	}
}

func TestCustomerRepo_UpdateProfile_NotFound(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	err := repo.UpdateProfile(ctx, id.New(), "A", "B")
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("err = %v, want not_found", err)
	}
}

func TestCustomerRepo_SetPendingEmailNonce(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	c := mustNewCustomer(t, "nonce@example.com")
	c.PasswordHash = "hash-1"
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.SetPendingEmailNonce(ctx, c.ID, "nonce-2"); err != nil {
		t.Fatalf("SetPendingEmailNonce: %v", err)
	}
	got := mustFindCustomer(t, repo, c.ID)
	if got.PendingEmailNonce != "nonce-2" {
		t.Errorf("PendingEmailNonce = %q, want nonce-2", got.PendingEmailNonce)
	}
	if got.PasswordHash != "hash-1" || got.Email != c.Email {
		t.Errorf("other columns changed: %+v", got)
	}

	if err := repo.SetPendingEmailNonce(ctx, id.New(), "x"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("missing customer: err = %v, want not_found", err)
	}
}

func TestCustomerRepo_ConfirmEmailChange_CompareAndSet(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	c := mustNewCustomer(t, "old@example.com")
	c.PasswordHash = "hash-1"
	c.PendingEmailNonce = "nonce-1"
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Wrong nonce: refused, nothing written.
	if err := repo.ConfirmEmailChange(ctx, c.ID, "nonce-other", "new@example.com"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("wrong nonce: err = %v, want not_found", err)
	}
	if got := mustFindCustomer(t, repo, c.ID); got.Email != "old@example.com" || got.PendingEmailNonce != "nonce-1" {
		t.Fatalf("wrong nonce changed row: %+v", got)
	}

	if err := repo.ConfirmEmailChange(ctx, c.ID, "nonce-1", "new@example.com"); err != nil {
		t.Fatalf("ConfirmEmailChange: %v", err)
	}
	got := mustFindCustomer(t, repo, c.ID)
	if got.Email != "new@example.com" {
		t.Errorf("Email = %q, want new@example.com", got.Email)
	}
	if got.EmailVerifiedAt == nil {
		t.Error("EmailVerifiedAt = nil, want set")
	}
	if got.PendingEmailNonce != "" {
		t.Errorf("PendingEmailNonce = %q, want cleared", got.PendingEmailNonce)
	}
	if got.PasswordHash != "hash-1" {
		t.Errorf("PasswordHash = %q, want hash-1", got.PasswordHash)
	}

	// Same nonce again: refused.
	if err := repo.ConfirmEmailChange(ctx, c.ID, "nonce-1", "other@example.com"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("reused nonce: err = %v, want not_found", err)
	}
	// Empty nonce never matches a cleared column.
	if err := repo.ConfirmEmailChange(ctx, c.ID, "", "other@example.com"); !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("empty nonce: err = %v, want not_found", err)
	}
	if got := mustFindCustomer(t, repo, c.ID); got.Email != "new@example.com" {
		t.Errorf("Email = %q after refused confirms, want new@example.com", got.Email)
	}
}

func TestCustomerRepo_ConfirmEmailChange_EmailTaken(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	taken := mustNewCustomer(t, "taken@example.com")
	if err := repo.Create(ctx, &taken); err != nil {
		t.Fatalf("Create taken: %v", err)
	}
	c := mustNewCustomer(t, "mover@example.com")
	c.PendingEmailNonce = "nonce-1"
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	err := repo.ConfirmEmailChange(ctx, c.ID, "nonce-1", "taken@example.com")
	if !apperror.Is(err, apperror.CodeConflict) {
		t.Fatalf("err = %v, want conflict", err)
	}
	if got := mustFindCustomer(t, repo, c.ID); got.Email != "mover@example.com" || got.PendingEmailNonce != "nonce-1" {
		t.Errorf("row changed on conflict: %+v", got)
	}
}

func TestCustomerRepo_ConfirmEmailChange_NotFound(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	err := repo.ConfirmEmailChange(ctx, id.New(), "nonce-1", "x@example.com")
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("err = %v, want not_found", err)
	}
}

func TestCustomerRepo_MarkEmailVerified_OnlyWhenNull(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	c := mustNewCustomer(t, "verified@example.com")
	c.PasswordHash = "hash-1"
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.MarkEmailVerified(ctx, c.ID); err != nil {
		t.Fatalf("MarkEmailVerified: %v", err)
	}
	first := mustFindCustomer(t, repo, c.ID)
	if first.EmailVerifiedAt == nil {
		t.Fatal("EmailVerifiedAt = nil, want set")
	}
	if first.PasswordHash != "hash-1" {
		t.Errorf("PasswordHash = %q, want hash-1", first.PasswordHash)
	}

	time.Sleep(2 * time.Millisecond)
	if err := repo.MarkEmailVerified(ctx, c.ID); err != nil {
		t.Fatalf("second MarkEmailVerified: %v", err)
	}
	second := mustFindCustomer(t, repo, c.ID)
	if !second.EmailVerifiedAt.Equal(*first.EmailVerifiedAt) {
		t.Errorf("EmailVerifiedAt moved %v -> %v, want unchanged", *first.EmailVerifiedAt, *second.EmailVerifiedAt)
	}
	if !second.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("UpdatedAt moved on no-op verify: %v -> %v", first.UpdatedAt, second.UpdatedAt)
	}

	if err := repo.MarkEmailVerified(ctx, id.New()); err != nil {
		t.Fatalf("missing customer: err = %v, want nil (no-op)", err)
	}
}

func TestCustomerRepo_ChangePasswordAndBumpTokenGeneration(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	c := mustNewCustomer(t, "password@example.com")
	c.PasswordHash = "old-hash"
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	if err := repo.ChangePasswordAndBumpTokenGeneration(ctx, c.ID, "new-hash"); err != nil {
		t.Fatalf("ChangePasswordAndBumpTokenGeneration: %v", err)
	}

	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got.PasswordHash != "new-hash" {
		t.Fatalf("PasswordHash = %q, want %q", got.PasswordHash, "new-hash")
	}
	if got.TokenGeneration != 1 {
		t.Fatalf("TokenGeneration = %d, want %d", got.TokenGeneration, 1)
	}
}

func TestCustomerRepo_ChangePasswordAndBumpTokenGeneration_NotFound(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	err = repo.ChangePasswordAndBumpTokenGeneration(ctx, id.New(), "irrelevant")
	if err == nil {
		t.Fatal("expected error for non-existent customer")
	}
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("expected not_found error, got %v", err)
	}
}

func TestCustomerRepo_WithTx_CommitVisible(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer tx.Rollback()

	txRepo := repo.WithTx(tx)

	c := mustNewCustomer(t, "tx-commit@example.com")
	if err := txRepo.Create(ctx, &c); err != nil {
		t.Fatalf("txRepo.Create: %v", err)
	}

	// Visible within the transaction.
	got, err := txRepo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("txRepo.FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("expected customer visible within tx")
	}

	// Not visible outside the transaction before commit.
	outside, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("repo.FindByID before commit: %v", err)
	}
	if outside != nil {
		t.Error("expected customer not visible outside tx before commit")
	}

	if err := tx.Commit(); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	// Visible after commit.
	afterCommit, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("repo.FindByID after commit: %v", err)
	}
	if afterCommit == nil {
		t.Fatal("expected customer visible after commit")
	}
	if afterCommit.Email != "tx-commit@example.com" {
		t.Errorf("Email = %q, want tx-commit@example.com", afterCommit.Email)
	}
}

func TestCustomerRepo_WithTx_RollbackInvisible(t *testing.T) {
	db := testDB(t)
	ensureMigrations(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM customers") })

	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	ctx := context.Background()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}

	txRepo := repo.WithTx(tx)

	c := mustNewCustomer(t, "tx-rollback@example.com")
	if err := txRepo.Create(ctx, &c); err != nil {
		t.Fatalf("txRepo.Create: %v", err)
	}

	if err := tx.Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}

	// Not visible after rollback.
	got, err := repo.FindByID(ctx, c.ID)
	if err != nil {
		t.Fatalf("repo.FindByID after rollback: %v", err)
	}
	if got != nil {
		t.Error("expected customer not visible after rollback")
	}
}

func TestCustomerRepo_Delete_CustomerRow(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	c := mustNewCustomer(t, "delete-customer@example.com")
	if err := repo.Create(ctx, &c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.Delete(ctx, c.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	got, err := repo.FindByID(ctx, c.ID)
	if err != nil || got != nil {
		t.Fatalf("FindByID after delete = %v, %v; want nil, nil", got, err)
	}
}

func TestCustomerRepo_Delete_AdminRoleRowKept(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	for _, role := range []customer.Role{customer.RoleAdmin, customer.RoleManager, customer.RoleEditor, customer.RoleSupport} {
		t.Run(string(role), func(t *testing.T) {
			c := mustNewCustomer(t, "delete-"+string(role)+"@example.com")
			c.Role = role
			if err := repo.Create(ctx, &c); err != nil {
				t.Fatalf("Create: %v", err)
			}
			err := repo.Delete(ctx, c.ID)
			if !apperror.Is(err, apperror.CodeValidation) {
				t.Fatalf("Delete err = %v, want validation", err)
			}
			if got := mustFindCustomer(t, repo, c.ID); got.Role != role {
				t.Errorf("role = %q, want %q", got.Role, role)
			}
		})
	}
}

func TestCustomerRepo_Delete_NotFound(t *testing.T) {
	repo, ctx := newCustomerRepoForTest(t)

	err := repo.Delete(ctx, id.New())
	if !apperror.Is(err, apperror.CodeNotFound) {
		t.Fatalf("Delete err = %v, want not_found", err)
	}
}
