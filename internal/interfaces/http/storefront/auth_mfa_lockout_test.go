package storefront_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	appAuth "github.com/akarso/shopanda/internal/application/auth"
	mfaApp "github.com/akarso/shopanda/internal/application/mfa"
	"github.com/akarso/shopanda/internal/domain/customer"
	mfadomain "github.com/akarso/shopanda/internal/domain/mfa"
	storefront "github.com/akarso/shopanda/internal/interfaces/http/storefront"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/jwt/jwttest"
	"github.com/akarso/shopanda/internal/platform/mfasec"
)

// memMFARepo keeps MFA state in memory (TOTP only; no recovery codes).
type memMFARepo struct {
	states map[string]mfadomain.State
}

func (r *memMFARepo) GetState(_ context.Context, id string) (mfadomain.State, error) {
	return r.states[id], nil
}

func (r *memMFARepo) SavePendingSecret(_ context.Context, id, secretEnc string) error {
	st := r.states[id]
	st.SecretEnc = secretEnc
	r.states[id] = st
	return nil
}

func (r *memMFARepo) FinalizeEnrollment(_ context.Context, id string, at time.Time, _ []string) error {
	st := r.states[id]
	st.ConfirmedAt = &at
	r.states[id] = st
	return nil
}

func (r *memMFARepo) ClearEnrollment(_ context.Context, id string) error {
	delete(r.states, id)
	return nil
}

func (r *memMFARepo) ReplaceRecoveryCodes(context.Context, string, []string) error { return nil }

func (r *memMFARepo) ConsumeRecoveryCode(context.Context, string, string) (bool, error) {
	return false, nil
}

type noConfig struct{}

func (noConfig) Get(context.Context, string) (interface{}, error) { return nil, nil }

func postLoginMFA(t *testing.T, h *storefront.AuthHandler, pending, code string) (int, authEnvelope) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"pending_token": pending, "code": code})
	rec := httptest.NewRecorder()
	h.LoginMFA().ServeHTTP(rec, httptest.NewRequest("POST", "/auth/login/mfa", bytes.NewReader(body)))
	var env authEnvelope
	if err := json.NewDecoder(rec.Body).Decode(&env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return rec.Code, env
}

// PR-1995: after five wrong codes the MFA step answers 429 with its own
// message, even for a correct code, instead of "invalid or expired login
// challenge".
func TestAuthHandler_LoginMFA_LockoutReturns429(t *testing.T) {
	issuer, _ := jwt.NewIssuer(jwttest.TestSecret, time.Hour)
	repo := newAuthMockRepo()
	admin := &customer.Customer{
		ID: "a1", Email: "admin@example.com", Role: customer.RoleAdmin,
		Status: customer.StatusActive, TokenGeneration: 1,
	}
	_ = repo.Create(context.Background(), admin)
	svc := appAuth.NewService(repo, newAuthMockResetRepo(), issuer, event.NewBus(authTestLogger{}), authTestLogger{}, time.Hour)
	mfa := mfaApp.NewService(&memMFARepo{states: map[string]mfadomain.State{}}, repo, noConfig{}, jwttest.TestSecret, true)
	svc.SetMFAClient(mfa)
	h := storefront.NewAuthHandler(svc)

	begin, err := mfa.BeginEnrollment(context.Background(), admin.ID)
	if err != nil {
		t.Fatalf("BeginEnrollment: %v", err)
	}
	code := func() string {
		c, err := mfasec.GenerateTOTPCode(begin.Secret, time.Now())
		if err != nil {
			t.Fatalf("GenerateTOTPCode: %v", err)
		}
		return c
	}
	if _, err := mfa.ConfirmEnrollment(context.Background(), admin.ID, code()); err != nil {
		t.Fatalf("ConfirmEnrollment: %v", err)
	}
	pending, _, err := mfa.IssuePendingLogin(admin)
	if err != nil {
		t.Fatalf("IssuePendingLogin: %v", err)
	}

	for i := 0; i < 4; i++ {
		if status, _ := postLoginMFA(t, h, pending, "000000"); status != http.StatusUnauthorized {
			t.Fatalf("wrong code %d: status = %d, want 401", i+1, status)
		}
	}
	for _, c := range []string{"000000", code()} {
		status, env := postLoginMFA(t, h, pending, c)
		if status != http.StatusTooManyRequests {
			t.Fatalf("code %q while locked: status = %d, want 429", c, status)
		}
		if env.Error == nil || env.Error.Code != "rate_limited" ||
			env.Error.Message != "too many wrong codes, try again in a few minutes" {
			t.Fatalf("code %q while locked: error = %+v", c, env.Error)
		}
	}
}
