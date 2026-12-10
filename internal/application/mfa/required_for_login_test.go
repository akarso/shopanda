package mfa_test

import (
	"context"
	"testing"

	mfaApp "github.com/akarso/shopanda/internal/application/mfa"
	"github.com/akarso/shopanda/internal/domain/customer"
	mfadomain "github.com/akarso/shopanda/internal/domain/mfa"
)

// F13 / PR-1931 (D3): an enrolled admin always gets the challenge while MFA
// is deployed; the policy flag only matters for admins without TOTP.
func TestService_RequiredForLogin_Matrix(t *testing.T) {
	cases := []struct {
		name     string
		role     customer.Role
		enrolled bool
		policy   bool
		deployed bool
		want     bool
	}{
		{"enrolled admin, policy off", customer.RoleAdmin, true, false, true, true},
		{"enrolled manager, policy off", customer.RoleManager, true, false, true, true},
		{"enrolled admin, policy on", customer.RoleAdmin, true, true, true, true},
		{"not enrolled, policy off", customer.RoleAdmin, false, false, true, false},
		{"not enrolled, policy on", customer.RoleAdmin, false, true, true, true},
		{"enrolled admin, mfa not deployed", customer.RoleAdmin, true, true, false, false},
		{"customer, policy on", customer.RoleCustomer, false, true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			admin := &customer.Customer{
				ID:              "u1",
				Email:           "admin@example.com",
				Role:            customer.RoleAdmin,
				Status:          customer.StatusActive,
				TokenGeneration: 1,
			}
			repo := &stubMFARepo{states: map[string]mfadomain.State{}}
			customers := &stubCustomerRepo{byID: map[string]*customer.Customer{"u1": admin}}
			config := &stubConfigRepo{values: map[string]interface{}{"security.admin_mfa_required": tc.policy}}
			if tc.enrolled {
				enroll(t, mfaApp.NewService(repo, customers, config, "test-secret", true), "u1")
			}
			svc := mfaApp.NewService(repo, customers, config, "test-secret", tc.deployed)

			subject := *admin
			subject.Role = tc.role
			got, err := svc.RequiredForLogin(context.Background(), &subject)
			if err != nil {
				t.Fatalf("RequiredForLogin: %v", err)
			}
			if got != tc.want {
				t.Fatalf("RequiredForLogin = %v, want %v", got, tc.want)
			}
		})
	}
}
