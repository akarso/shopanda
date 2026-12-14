package adminuser

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/password"
)

// SetPasswordByEmail sets an admin user's password from the server CLI (no
// signed-in actor) and ends every existing session of that account.
func (s *Service) SetPasswordByEmail(ctx context.Context, email, newPassword string) error {
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	c, err := s.loadAdminUserByEmail(ctx, email)
	if err != nil {
		return err
	}
	hash, err := password.Hash(newPassword)
	if err != nil {
		return fmt.Errorf("adminuser: hash password: %w", err)
	}
	if err := s.users.ChangePasswordAndBumpTokenGeneration(ctx, c.ID, hash); err != nil {
		return fmt.Errorf("adminuser: set password: %w", err)
	}
	return nil
}

// DisableByEmail disables an admin user from the server CLI and ends its
// sessions. The last active admin cannot be disabled. An already disabled
// account is returned unchanged.
func (s *Service) DisableByEmail(ctx context.Context, email string) (*customer.Customer, error) {
	c, err := s.loadAdminUserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	if c.Status == customer.StatusDisabled {
		return c, nil
	}
	priorRole, priorStatus := c.Role, c.Status
	if err := c.Disable(); err != nil {
		return nil, apperror.Validation(err.Error())
	}
	if err := s.users.UpdateAdminUser(ctx, c, priorRole, priorStatus, true); err != nil {
		return nil, fmt.Errorf("adminuser: disable: %w", err)
	}
	return c, nil
}

func (s *Service) loadAdminUserByEmail(ctx context.Context, raw string) (*customer.Customer, error) {
	email, err := normalizeEmail(raw)
	if err != nil {
		return nil, err
	}
	c, err := s.users.FindByEmail(ctx, email)
	if err != nil {
		return nil, fmt.Errorf("adminuser: find email: %w", err)
	}
	if c == nil || !customer.IsAdminRole(c.Role) {
		return nil, apperror.NotFound("admin user not found")
	}
	return c, nil
}
