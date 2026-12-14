package mfa_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mfaApp "github.com/akarso/shopanda/internal/application/mfa"
	"github.com/akarso/shopanda/internal/domain/customer"
	mfadomain "github.com/akarso/shopanda/internal/domain/mfa"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/mfasec"
)

// enrolledAdmin returns a service with one enrolled admin "u1" and its TOTP secret.
func enrolledAdmin(t *testing.T) (*mfaApp.Service, *customer.Customer, string) {
	t.Helper()
	admin := &customer.Customer{
		ID:              "u1",
		Email:           "admin@example.com",
		Role:            customer.RoleAdmin,
		Status:          customer.StatusActive,
		TokenGeneration: 1,
	}
	repo := &stubMFARepo{states: map[string]mfadomain.State{}}
	customers := &stubCustomerRepo{byID: map[string]*customer.Customer{"u1": admin}}
	svc := mfaApp.NewService(repo, customers, &stubConfigRepo{}, "test-secret", true)
	return svc, admin, enroll(t, svc, "u1")
}

// enroll completes TOTP enrollment for customerID and returns the secret.
func enroll(t *testing.T, svc *mfaApp.Service, customerID string) string {
	t.Helper()
	begin, err := svc.BeginEnrollment(context.Background(), customerID)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	code, err := mfasec.GenerateTOTPCode(begin.Secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateTOTPCode: %v", err)
	}
	if _, err := svc.ConfirmEnrollment(context.Background(), customerID, code); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}
	return begin.Secret
}

func pendingFor(t *testing.T, svc *mfaApp.Service, c *customer.Customer) string {
	t.Helper()
	pending, _, err := svc.IssuePendingLogin(c)
	if err != nil {
		t.Fatalf("IssuePendingLogin: %v", err)
	}
	return pending
}

func validCode(t *testing.T, secret string) string {
	t.Helper()
	code, err := mfasec.GenerateTOTPCode(secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateTOTPCode: %v", err)
	}
	return code
}

// F14: concurrent wrong codes must not race on the guard (run with -race).
func TestService_CompleteLogin_ConcurrentFailuresDoNotRace(t *testing.T) {
	svc, admin, _ := enrolledAdmin(t)
	tokens := []string{pendingFor(t, svc, admin), pendingFor(t, svc, admin)}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				_, _ = svc.CompleteLogin(context.Background(), tokens[i%2], "000000")
			}
		}(i)
	}
	wg.Wait()
}

// F14: a new password login (new pending token) must not reset the limit.
func TestService_CompleteLogin_LockoutSurvivesNewPendingToken(t *testing.T) {
	svc, admin, secret := enrolledAdmin(t)
	first := pendingFor(t, svc, admin)
	for i := 0; i < 5; i++ {
		_, _ = svc.CompleteLogin(context.Background(), first, "000000")
	}

	// Tokens issued in the same second are identical; wait for a new one.
	second := pendingFor(t, svc, admin)
	for second == first {
		time.Sleep(50 * time.Millisecond)
		second = pendingFor(t, svc, admin)
	}
	if _, err := svc.CompleteLogin(context.Background(), second, validCode(t, secret)); err == nil {
		t.Fatal("expected the account to stay locked with a new pending token")
	}
}

func TestService_CompleteLogin_LockoutExpires(t *testing.T) {
	svc, admin, secret := enrolledAdmin(t)
	now := time.Now()
	mfaApp.SetClockForTest(svc, func() time.Time { return now })

	pending := pendingFor(t, svc, admin)
	for i := 0; i < 5; i++ {
		_, _ = svc.CompleteLogin(context.Background(), pending, "000000")
	}
	if _, err := svc.CompleteLogin(context.Background(), pending, validCode(t, secret)); err == nil {
		t.Fatal("expected lockout inside the window")
	}

	now = now.Add(5*time.Minute + time.Second)
	pending = pendingFor(t, svc, admin)
	if _, err := svc.CompleteLogin(context.Background(), pending, validCode(t, secret)); err != nil {
		t.Fatalf("expected login after the window, got %v", err)
	}
}

func TestService_CompleteLogin_SuccessClearsFailures(t *testing.T) {
	svc, admin, secret := enrolledAdmin(t)
	pending := pendingFor(t, svc, admin)
	for i := 0; i < 4; i++ {
		_, _ = svc.CompleteLogin(context.Background(), pending, "000000")
	}
	if _, err := svc.CompleteLogin(context.Background(), pending, validCode(t, secret)); err != nil {
		t.Fatalf("CompleteLogin: %v", err)
	}
	for i := 0; i < 4; i++ {
		_, _ = svc.CompleteLogin(context.Background(), pending, "000000")
	}
	if _, err := svc.CompleteLogin(context.Background(), pending, validCode(t, secret)); err != nil {
		t.Fatalf("expected success after a cleared count, got %v", err)
	}
}

// slowStateRepo delays GetState so concurrent CompleteLogin calls overlap
// while their codes are being checked, and counts the checks.
type slowStateRepo struct {
	*stubMFARepo
	checks atomic.Int32
	armed  atomic.Bool
}

func (s *slowStateRepo) GetState(ctx context.Context, customerID string) (mfadomain.State, error) {
	if s.armed.Load() {
		s.checks.Add(1)
		time.Sleep(5 * time.Millisecond)
	}
	return s.stubMFARepo.GetState(ctx, customerID)
}

// F14 review: parallel wrong codes must not get more than the limit of
// checks (the lock check and the failure count must be one step).
func TestService_CompleteLogin_ParallelCodesCappedAtLimit(t *testing.T) {
	admin := &customer.Customer{
		ID:              "u1",
		Email:           "admin@example.com",
		Role:            customer.RoleAdmin,
		Status:          customer.StatusActive,
		TokenGeneration: 1,
	}
	repo := &slowStateRepo{stubMFARepo: &stubMFARepo{states: map[string]mfadomain.State{}}}
	customers := &stubCustomerRepo{byID: map[string]*customer.Customer{"u1": admin}}
	svc := mfaApp.NewService(repo, customers, &stubConfigRepo{}, "test-secret", true)
	enroll(t, svc, "u1")
	pending := pendingFor(t, svc, admin)

	repo.armed.Store(true)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = svc.CompleteLogin(context.Background(), pending, "000000")
		}()
	}
	wg.Wait()
	if got := repo.checks.Load(); got > 5 {
		t.Fatalf("wrong codes checked = %d, want at most 5", got)
	}
}

// PR-1995: a locked account gets its own answer (429), also for a correct
// code, so the panel can keep the admin on the code step.
func TestService_CompleteLogin_LockoutIsRateLimited(t *testing.T) {
	svc, admin, secret := enrolledAdmin(t)
	pending := pendingFor(t, svc, admin)
	for i := 0; i < 4; i++ {
		_, err := svc.CompleteLogin(context.Background(), pending, "000000")
		if !apperror.Is(err, apperror.CodeUnauthorized) {
			t.Fatalf("wrong code %d: err = %v, want unauthorized", i+1, err)
		}
	}
	_, err := svc.CompleteLogin(context.Background(), pending, "000000")
	if !apperror.Is(err, apperror.CodeRateLimited) {
		t.Fatalf("fifth wrong code: err = %v, want rate_limited", err)
	}
	_, err = svc.CompleteLogin(context.Background(), pending, validCode(t, secret))
	if !apperror.Is(err, apperror.CodeRateLimited) {
		t.Fatalf("correct code while locked: err = %v, want rate_limited", err)
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Message != "too many wrong codes, try again in a few minutes" {
		t.Fatalf("message = %v", err)
	}
}
