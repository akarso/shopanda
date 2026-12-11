package mfa

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/akarso/shopanda/internal/domain/customer"
	mfadomain "github.com/akarso/shopanda/internal/domain/mfa"
	"github.com/akarso/shopanda/internal/domain/security"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/mfasec"
	"github.com/akarso/shopanda/internal/platform/password"
)

const pendingLoginTTL = 5 * time.Minute
const totpIssuer = "Shopanda Admin"
const maxLoginMFAFailures = 5

// lockedLoginMessage is the answer while an account is locked after too many
// wrong codes (HTTP 429), so the panel can keep the admin on the code step
// instead of sending them back to the password (PR-1995).
const lockedLoginMessage = "too many wrong codes, try again in a few minutes"

// loginAttemptGuard counts MFA code checks per account (a correct code clears
// the count, so what stays counted are wrong codes). It is shared by all
// requests of the process, so every access holds mu (F14 / PR-1932). An
// entry expires window after its first failure; expired entries are dropped
// on access and when a new account is recorded, so the map stays small.
type loginAttemptGuard struct {
	mu      sync.Mutex
	entries map[string]loginAttemptEntry
	window  time.Duration
	now     func() time.Time
}

type loginAttemptEntry struct {
	failures int
	first    time.Time
}

func newLoginAttemptGuard(window time.Duration) *loginAttemptGuard {
	return &loginAttemptGuard{
		entries: make(map[string]loginAttemptEntry),
		window:  window,
		now:     time.Now,
	}
}

func (g *loginAttemptGuard) locked(customerID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.liveEntryLocked(customerID, g.now())
	return ok && e.failures >= maxLoginMFAFailures
}

// reserve counts one code check for customerID before the code is checked,
// so parallel requests cannot all pass the limit (check and count are one
// step). It returns false when the account is already locked. A check that
// fails for a reason other than a wrong code is given back with release.
func (g *loginAttemptGuard) reserve(customerID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	e, ok := g.liveEntryLocked(customerID, now)
	if !ok {
		g.sweepLocked(now)
		e = loginAttemptEntry{first: now}
	}
	if e.failures >= maxLoginMFAFailures {
		return false
	}
	e.failures++
	g.entries[customerID] = e
	return true
}

// release gives back a reservation whose check did not finish.
func (g *loginAttemptGuard) release(customerID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	e, ok := g.liveEntryLocked(customerID, g.now())
	if !ok || e.failures == 0 {
		return
	}
	e.failures--
	g.entries[customerID] = e
}

func (g *loginAttemptGuard) reset(customerID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.entries, customerID)
}

func (g *loginAttemptGuard) liveEntryLocked(customerID string, now time.Time) (loginAttemptEntry, bool) {
	e, ok := g.entries[customerID]
	if !ok {
		return loginAttemptEntry{}, false
	}
	if !now.Before(e.first.Add(g.window)) {
		delete(g.entries, customerID)
		return loginAttemptEntry{}, false
	}
	return e, true
}

func (g *loginAttemptGuard) sweepLocked(now time.Time) {
	for id, e := range g.entries {
		if !now.Before(e.first.Add(g.window)) {
			delete(g.entries, id)
		}
	}
}

// Service manages admin TOTP enrollment and login verification.
type Service struct {
	repo          mfadomain.Repository
	customers     customer.CustomerRepository
	config        security.ConfigGetter
	jwtSecret     string
	deployEnabled bool
	loginAttempts *loginAttemptGuard
}

// NewService creates an MFA service.
func NewService(
	repo mfadomain.Repository,
	customers customer.CustomerRepository,
	config security.ConfigGetter,
	jwtSecret string,
	deployEnabled bool,
) *Service {
	if repo == nil {
		panic("mfa.NewService: nil repository")
	}
	if customers == nil {
		panic("mfa.NewService: nil customers repository")
	}
	if jwtSecret == "" {
		panic("mfa.NewService: empty jwt secret")
	}
	return &Service{
		repo:          repo,
		customers:     customers,
		config:        config,
		jwtSecret:     jwtSecret,
		deployEnabled: deployEnabled,
		loginAttempts: newLoginAttemptGuard(pendingLoginTTL),
	}
}

func (s *Service) ensureDeployed() error {
	if !s.deployEnabled {
		return apperror.Validation("admin mfa is disabled")
	}
	return nil
}

// Status describes MFA enrollment for the current user.
type Status struct {
	Enrolled       bool `json:"enrolled"`
	PolicyRequired bool `json:"policy_required"`
	DeployEnabled  bool `json:"deploy_enabled"`
}

// EnrollBeginResult holds enrollment setup data shown once.
type EnrollBeginResult struct {
	OTPAUTHURL string `json:"otpauth_url"`
	Secret     string `json:"secret"`
}

// EnrollConfirmResult returns recovery codes once after confirmation.
type EnrollConfirmResult struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

// RequiredForLogin reports whether MFA must complete before issuing a JWT:
// for an admin while MFA is deployed, when the admin has enrolled TOTP or the
// admin MFA policy is on.
func (s *Service) RequiredForLogin(ctx context.Context, c *customer.Customer) (bool, error) {
	if c == nil || !customer.IsAdminRole(c.Role) {
		return false, nil
	}
	if !s.deployEnabled {
		return false, nil
	}
	// An enrolled admin is always challenged (D3, F13 / PR-1931); the policy
	// flag decides only whether an admin without TOTP must pass a challenge.
	state, err := s.repo.GetState(ctx, c.ID)
	if err != nil {
		return false, fmt.Errorf("mfa: required for login: %w", err)
	}
	if state.Enrolled() {
		return true, nil
	}
	return security.AdminMFARequired(ctx, s.config, "")
}

// IssuePendingLogin creates a short-lived token after password verification.
func (s *Service) IssuePendingLogin(c *customer.Customer) (string, time.Time, error) {
	token, expiresAt, err := mfasec.SignPendingLogin(s.jwtSecret, mfasec.PendingLoginClaims{
		CustomerID:      c.ID,
		TokenGeneration: c.TokenGeneration,
	}, pendingLoginTTL)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("mfa: pending login: %w", err)
	}
	return token, expiresAt, nil
}

// CompleteLogin validates MFA and returns the authenticated customer.
func (s *Service) CompleteLogin(ctx context.Context, pendingToken, code string) (*customer.Customer, error) {
	if err := s.ensureDeployed(); err != nil {
		return nil, err
	}
	code = strings.TrimSpace(code)
	if pendingToken == "" || code == "" {
		return nil, apperror.Validation("pending token and code are required")
	}
	claims, err := mfasec.VerifyPendingLogin(s.jwtSecret, pendingToken)
	if err != nil {
		return nil, apperror.Unauthorized("invalid or expired login challenge")
	}
	// Counted per account, so a new password login (new pending token) does
	// not reset the limit.
	if s.loginAttempts.locked(claims.CustomerID) {
		return nil, apperror.RateLimited(lockedLoginMessage)
	}
	c, err := s.customers.FindByID(ctx, claims.CustomerID)
	if err != nil {
		return nil, fmt.Errorf("mfa: find customer: %w", err)
	}
	if c == nil || c.Status != customer.StatusActive {
		return nil, apperror.Unauthorized("invalid or expired login challenge")
	}
	if c.TokenGeneration != claims.TokenGeneration {
		return nil, apperror.Unauthorized("invalid or expired login challenge")
	}
	if !customer.IsAdminRole(c.Role) {
		return nil, apperror.Unauthorized("invalid or expired login challenge")
	}
	if !s.loginAttempts.reserve(c.ID) {
		return nil, apperror.RateLimited(lockedLoginMessage)
	}
	if ok, err := s.validateCode(ctx, c.ID, code); err != nil {
		s.loginAttempts.release(c.ID)
		return nil, err
	} else if !ok {
		if s.loginAttempts.locked(c.ID) {
			return nil, apperror.RateLimited(lockedLoginMessage)
		}
		return nil, apperror.Unauthorized("invalid authentication code")
	}
	s.loginAttempts.reset(c.ID)
	return c, nil
}

// GetStatus returns enrollment and policy state for a customer.
func (s *Service) GetStatus(ctx context.Context, customerID string) (Status, error) {
	state, err := s.repo.GetState(ctx, customerID)
	if err != nil {
		return Status{}, fmt.Errorf("mfa: status: %w", err)
	}
	required, err := security.AdminMFARequired(ctx, s.config, "")
	if err != nil {
		return Status{}, err
	}
	return Status{
		Enrolled:       state.Enrolled(),
		PolicyRequired: required,
		DeployEnabled:  s.deployEnabled,
	}, nil
}

// BeginEnrollment starts TOTP setup for an admin user.
func (s *Service) BeginEnrollment(ctx context.Context, customerID string) (*EnrollBeginResult, error) {
	if err := s.ensureDeployed(); err != nil {
		return nil, err
	}
	c, err := s.loadAdmin(ctx, customerID)
	if err != nil {
		return nil, err
	}
	secret, err := mfasec.GenerateTOTPSecret()
	if err != nil {
		return nil, fmt.Errorf("mfa: generate secret: %w", err)
	}
	enc, err := mfasec.EncryptSecret(secret, s.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("mfa: encrypt secret: %w", err)
	}
	if err := s.repo.SavePendingSecret(ctx, customerID, enc); err != nil {
		return nil, fmt.Errorf("mfa: save pending secret: %w", err)
	}
	return &EnrollBeginResult{
		OTPAUTHURL: mfasec.OTPAuthURL(totpIssuer, c.Email, secret),
		Secret:     secret,
	}, nil
}

// ConfirmEnrollment verifies the first TOTP code and issues recovery codes.
func (s *Service) ConfirmEnrollment(ctx context.Context, customerID, code string) (*EnrollConfirmResult, error) {
	if err := s.ensureDeployed(); err != nil {
		return nil, err
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, apperror.Validation("code is required")
	}
	if _, err := s.loadAdmin(ctx, customerID); err != nil {
		return nil, err
	}
	state, err := s.repo.GetState(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("mfa: confirm get state: %w", err)
	}
	if state.Enrolled() {
		return nil, apperror.Validation("mfa is already enrolled")
	}
	if state.SecretEnc == "" {
		return nil, apperror.Validation("enrollment has not started")
	}
	secret, err := mfasec.DecryptSecret(state.SecretEnc, s.jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("mfa: decrypt secret: %w", err)
	}
	if !mfasec.ValidateTOTP(code, secret) {
		return nil, apperror.Validation("invalid authentication code")
	}
	plaintext, hashes, err := mfadomain.NewRecoveryCodes(0)
	if err != nil {
		return nil, fmt.Errorf("mfa: recovery codes: %w", err)
	}
	now := time.Now().UTC()
	if err := s.repo.FinalizeEnrollment(ctx, customerID, now, hashes); err != nil {
		return nil, fmt.Errorf("mfa: finalize enrollment: %w", err)
	}
	return &EnrollConfirmResult{RecoveryCodes: plaintext}, nil
}

// Disable removes MFA after password confirmation and revokes sessions.
func (s *Service) Disable(ctx context.Context, customerID, currentPassword string) error {
	if err := s.ensureDeployed(); err != nil {
		return err
	}
	c, err := s.loadAdmin(ctx, customerID)
	if err != nil {
		return err
	}
	if err := verifyPassword(c, currentPassword); err != nil {
		return err
	}
	if err := s.customers.BumpTokenGeneration(ctx, customerID); err != nil {
		return fmt.Errorf("mfa: disable: %w", err)
	}
	if err := s.repo.ClearEnrollment(ctx, customerID); err != nil {
		return fmt.Errorf("mfa: disable: %w", err)
	}
	return nil
}

// RegenerateRecoveryCodes replaces recovery codes after password confirmation.
func (s *Service) RegenerateRecoveryCodes(ctx context.Context, customerID, currentPassword string) (*EnrollConfirmResult, error) {
	if err := s.ensureDeployed(); err != nil {
		return nil, err
	}
	c, err := s.loadAdmin(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if err := verifyPassword(c, currentPassword); err != nil {
		return nil, err
	}
	state, err := s.repo.GetState(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("mfa: regenerate get state: %w", err)
	}
	if !state.Enrolled() {
		return nil, apperror.Validation("mfa is not enrolled")
	}
	plaintext, hashes, err := mfadomain.NewRecoveryCodes(0)
	if err != nil {
		return nil, fmt.Errorf("mfa: recovery codes: %w", err)
	}
	if err := s.repo.ReplaceRecoveryCodes(ctx, customerID, hashes); err != nil {
		return nil, fmt.Errorf("mfa: save recovery codes: %w", err)
	}
	return &EnrollConfirmResult{RecoveryCodes: plaintext}, nil
}

func (s *Service) validateCode(ctx context.Context, customerID, code string) (bool, error) {
	state, err := s.repo.GetState(ctx, customerID)
	if err != nil {
		return false, fmt.Errorf("mfa: validate code state: %w", err)
	}
	if !state.Enrolled() {
		return false, nil
	}
	secret, err := mfasec.DecryptSecret(state.SecretEnc, s.jwtSecret)
	if err != nil {
		return false, fmt.Errorf("mfa: decrypt secret: %w", err)
	}
	if mfasec.ValidateTOTP(code, secret) {
		return true, nil
	}
	consumed, err := s.repo.ConsumeRecoveryCode(ctx, customerID, customer.HashToken(mfadomain.NormalizeRecoveryCode(code)))
	if err != nil {
		return false, fmt.Errorf("mfa: consume recovery code: %w", err)
	}
	return consumed, nil
}

func (s *Service) loadAdmin(ctx context.Context, customerID string) (*customer.Customer, error) {
	if customerID == "" {
		return nil, apperror.Validation("customer id is required")
	}
	c, err := s.customers.FindByID(ctx, customerID)
	if err != nil {
		return nil, fmt.Errorf("mfa: find customer: %w", err)
	}
	if c == nil || !customer.IsAdminRole(c.Role) {
		return nil, apperror.Forbidden("admin access required")
	}
	if c.Status != customer.StatusActive {
		return nil, apperror.Forbidden("account is disabled")
	}
	return c, nil
}

func verifyPassword(c *customer.Customer, raw string) error {
	if raw == "" {
		return apperror.Validation("password is required")
	}
	if err := password.Compare(c.PasswordHash, raw); err != nil {
		return apperror.Unauthorized("invalid password")
	}
	return nil
}
