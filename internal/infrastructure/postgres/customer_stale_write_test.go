package postgres_test

import (
	"context"
	"database/sql"
	"io"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/application/auth"
	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/jwt/jwttest"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// staleReadCustomerRepo runs a concurrent write right after the service's
// first FindByID, so the service continues with a stale customer. This makes
// the read-modify-write race deterministic.
type staleReadCustomerRepo struct {
	customer.CustomerRepository
	afterFind func()
}

func (r *staleReadCustomerRepo) FindByID(ctx context.Context, customerID string) (*customer.Customer, error) {
	c, err := r.CustomerRepository.FindByID(ctx, customerID)
	if f := r.afterFind; f != nil {
		r.afterFind = nil
		f()
	}
	return c, err
}

type staleWriteFixture struct {
	db     *sql.DB
	repo   *postgres.CustomerRepo
	resets *postgres.ResetTokenRepo
	stale  *staleReadCustomerRepo
	svc    *auth.Service
}

func newStaleWriteFixture(t *testing.T) *staleWriteFixture {
	t.Helper()
	db := testDB(t)
	ensureMigrations(t, db)
	repo, err := postgres.NewCustomerRepo(db)
	if err != nil {
		t.Fatalf("NewCustomerRepo: %v", err)
	}
	resets, err := postgres.NewResetTokenRepo(db)
	if err != nil {
		t.Fatalf("NewResetTokenRepo: %v", err)
	}
	issuer, err := jwt.NewIssuer(jwttest.TestSecret, time.Hour)
	if err != nil {
		t.Fatalf("NewIssuer: %v", err)
	}
	log := logger.NewWithWriter(io.Discard, "error")
	stale := &staleReadCustomerRepo{CustomerRepository: repo}
	svc := auth.NewService(stale, resets, issuer, event.NewBus(log), log, time.Hour)
	return &staleWriteFixture{db: db, repo: repo, resets: resets, stale: stale, svc: svc}
}

// seed inserts an active customer with a known password hash and registers cleanup.
func (f *staleWriteFixture) seed(t *testing.T, mutate func(c *customer.Customer)) customer.Customer {
	t.Helper()
	c := mustNewCustomer(t, "stale-"+id.New()+"@example.com")
	c.PasswordHash = "hash-original"
	if mutate != nil {
		mutate(&c)
	}
	if err := f.repo.Create(context.Background(), &c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	t.Cleanup(func() { cleanupResetTokenRows(f.db, c.ID) })
	return c
}

func (f *staleWriteFixture) reload(t *testing.T, customerID string) *customer.Customer {
	t.Helper()
	got, err := f.repo.FindByID(context.Background(), customerID)
	if err != nil {
		t.Fatalf("FindByID: %v", err)
	}
	if got == nil {
		t.Fatal("customer missing")
	}
	return got
}

// changePassword simulates a concurrent password change (or reset) that
// also revokes sessions.
func (f *staleWriteFixture) changePassword(t *testing.T, customerID, hash string) func() {
	return func() {
		if err := f.repo.ChangePasswordAndBumpTokenGeneration(context.Background(), customerID, hash); err != nil {
			t.Fatalf("concurrent ChangePasswordAndBumpTokenGeneration: %v", err)
		}
	}
}

// disableAndPromote simulates a concurrent admin edit: role change, disable,
// session revoke.
func (f *staleWriteFixture) disableAndPromote(t *testing.T, customerID string) func() {
	return func() {
		ctx := context.Background()
		fresh, err := f.repo.FindByID(ctx, customerID)
		if err != nil || fresh == nil {
			t.Fatalf("concurrent FindByID: %v", err)
		}
		priorRole, priorStatus := fresh.Role, fresh.Status
		fresh.Role = customer.RoleManager
		fresh.Status = customer.StatusDisabled
		if err := f.repo.UpdateAdminUser(ctx, fresh, priorRole, priorStatus, true); err != nil {
			t.Fatalf("concurrent UpdateAdminUser: %v", err)
		}
	}
}

func assertSecurityState(t *testing.T, got *customer.Customer, hash string, gen int64, role customer.Role, status customer.Status) {
	t.Helper()
	if got.PasswordHash != hash {
		t.Errorf("PasswordHash = %q, want %q (concurrent write undone)", got.PasswordHash, hash)
	}
	if got.TokenGeneration != gen {
		t.Errorf("TokenGeneration = %d, want %d (concurrent write undone)", got.TokenGeneration, gen)
	}
	if got.Role != role {
		t.Errorf("Role = %q, want %q (concurrent write undone)", got.Role, role)
	}
	if got.Status != status {
		t.Errorf("Status = %q, want %q (concurrent write undone)", got.Status, status)
	}
}

func TestStaleWrite_UpdateProfile_KeepsConcurrentPasswordChange(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, nil)
	f.stale.afterFind = f.changePassword(t, c.ID, "hash-new")

	if _, err := f.svc.UpdateProfile(context.Background(), auth.UpdateProfileInput{
		CustomerID: c.ID, FirstName: "Ann", LastName: "Lee",
	}); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	got := f.reload(t, c.ID)
	if got.FirstName != "Ann" || got.LastName != "Lee" {
		t.Errorf("name = %q %q, want Ann Lee", got.FirstName, got.LastName)
	}
	assertSecurityState(t, got, "hash-new", 1, customer.RoleCustomer, customer.StatusActive)
}

func TestStaleWrite_UpdateProfile_KeepsConcurrentDisableAndRoleChange(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, nil)
	f.stale.afterFind = f.disableAndPromote(t, c.ID)

	if _, err := f.svc.UpdateProfile(context.Background(), auth.UpdateProfileInput{
		CustomerID: c.ID, FirstName: "Ann", LastName: "Lee",
	}); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}

	got := f.reload(t, c.ID)
	if got.FirstName != "Ann" || got.LastName != "Lee" {
		t.Errorf("name = %q %q, want Ann Lee", got.FirstName, got.LastName)
	}
	assertSecurityState(t, got, "hash-original", 1, customer.RoleManager, customer.StatusDisabled)
}

func TestStaleWrite_RequestEmailChange_KeepsConcurrentPasswordChange(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, nil)
	f.stale.afterFind = f.changePassword(t, c.ID, "hash-new")

	if err := f.svc.RequestEmailChange(context.Background(), auth.RequestEmailChangeInput{
		CustomerID: c.ID,
		NewEmail:   "new-" + id.New() + "@example.com",
		Nonce:      "nonce-1",
		VerifyURL:  "https://shop.test/verify",
	}); err != nil {
		t.Fatalf("RequestEmailChange: %v", err)
	}

	got := f.reload(t, c.ID)
	if got.PendingEmailNonce != "nonce-1" {
		t.Errorf("PendingEmailNonce = %q, want nonce-1", got.PendingEmailNonce)
	}
	assertSecurityState(t, got, "hash-new", 1, customer.RoleCustomer, customer.StatusActive)
}

func TestStaleWrite_ConfirmEmailChange_KeepsConcurrentPasswordChange(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, func(c *customer.Customer) { c.PendingEmailNonce = "nonce-1" })
	f.stale.afterFind = f.changePassword(t, c.ID, "hash-new")
	newEmail := "new-" + id.New() + "@example.com"

	if _, err := f.svc.ConfirmEmailChange(context.Background(), auth.ConfirmEmailChangeInput{
		CustomerID: c.ID, NewEmail: newEmail, Nonce: "nonce-1",
	}); err != nil {
		t.Fatalf("ConfirmEmailChange: %v", err)
	}

	got := f.reload(t, c.ID)
	if got.Email != newEmail {
		t.Errorf("Email = %q, want %q", got.Email, newEmail)
	}
	if got.PendingEmailNonce != "" {
		t.Errorf("PendingEmailNonce = %q, want cleared", got.PendingEmailNonce)
	}
	if got.EmailVerifiedAt == nil {
		t.Error("EmailVerifiedAt = nil, want set")
	}
	assertSecurityState(t, got, "hash-new", 1, customer.RoleCustomer, customer.StatusActive)
}

func TestStaleWrite_ConfirmEmailChange_SameNonceTwice_SecondRefused(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, func(c *customer.Customer) { c.PendingEmailNonce = "nonce-1" })
	in := auth.ConfirmEmailChangeInput{CustomerID: c.ID, NewEmail: "new-" + id.New() + "@example.com", Nonce: "nonce-1"}

	// Both requests read the pending nonce before either writes: the inner one
	// completes first, the outer one continues with the stale nonce.
	var innerErr error
	f.stale.afterFind = func() {
		_, innerErr = f.svc.ConfirmEmailChange(context.Background(), in)
	}

	_, outerErr := f.svc.ConfirmEmailChange(context.Background(), in)
	if innerErr != nil {
		t.Fatalf("first ConfirmEmailChange: %v", innerErr)
	}
	if !apperror.Is(outerErr, apperror.CodeUnauthorized) {
		t.Fatalf("second ConfirmEmailChange with the same nonce: err = %v, want unauthorized", outerErr)
	}
}

func TestStaleWrite_ConfirmEmailChange_SupersededNonceRefused(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, func(c *customer.Customer) { c.PendingEmailNonce = "nonce-1" })
	// A newer change request supersedes nonce-1 between read and write.
	f.stale.afterFind = func() {
		if _, err := f.db.Exec(`UPDATE customers SET pending_email_nonce = 'nonce-2' WHERE id = $1`, c.ID); err != nil {
			t.Fatalf("supersede nonce: %v", err)
		}
	}

	_, err := f.svc.ConfirmEmailChange(context.Background(), auth.ConfirmEmailChangeInput{
		CustomerID: c.ID, NewEmail: "new-" + id.New() + "@example.com", Nonce: "nonce-1",
	})
	if !apperror.Is(err, apperror.CodeUnauthorized) {
		t.Fatalf("err = %v, want unauthorized", err)
	}
	got := f.reload(t, c.ID)
	if got.Email != c.Email {
		t.Errorf("Email = %q, want unchanged %q", got.Email, c.Email)
	}
	if got.PendingEmailNonce != "nonce-2" {
		t.Errorf("PendingEmailNonce = %q, want nonce-2", got.PendingEmailNonce)
	}
}

func TestStaleWrite_MarkEmailVerified_KeepsConcurrentPasswordReset(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, nil)
	f.stale.afterFind = f.changePassword(t, c.ID, "hash-new")

	if err := f.svc.MarkEmailVerified(context.Background(), c.ID); err != nil {
		t.Fatalf("MarkEmailVerified: %v", err)
	}

	got := f.reload(t, c.ID)
	if got.EmailVerifiedAt == nil {
		t.Error("EmailVerifiedAt = nil, want set")
	}
	assertSecurityState(t, got, "hash-new", 1, customer.RoleCustomer, customer.StatusActive)
}

func TestStaleWrite_ConfirmPasswordReset_KeepsConcurrentDisableAndRoleChange(t *testing.T) {
	f := newStaleWriteFixture(t)
	c := f.seed(t, nil)
	tok, plaintext, err := customer.NewPasswordResetToken(id.New(), c.ID, time.Hour)
	if err != nil {
		t.Fatalf("NewPasswordResetToken: %v", err)
	}
	if err := f.resets.Create(context.Background(), &tok); err != nil {
		t.Fatalf("create reset token: %v", err)
	}
	f.stale.afterFind = f.disableAndPromote(t, c.ID)

	if err := f.svc.ConfirmPasswordReset(context.Background(), auth.ConfirmPasswordResetInput{
		Token: plaintext, NewPassword: "new-password-123",
	}); err != nil {
		t.Fatalf("ConfirmPasswordReset: %v", err)
	}

	got := f.reload(t, c.ID)
	if got.PasswordHash == "hash-original" {
		t.Error("password hash unchanged, want new hash")
	}
	// Admin revoke (1) + reset revoke (1).
	assertSecurityState(t, got, got.PasswordHash, 2, customer.RoleManager, customer.StatusDisabled)

	used, err := f.resets.FindByTokenHash(context.Background(), tok.TokenHash)
	if err != nil || used == nil || !used.IsUsed() {
		t.Fatalf("reset token not marked used: %+v, %v", used, err)
	}
}
