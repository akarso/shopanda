package customer

import "context"

// CustomerRepository defines persistence operations for customers.
type CustomerRepository interface {
	// FindByID returns a customer by its ID.
	// Returns (nil, nil) when not found.
	FindByID(ctx context.Context, id string) (*Customer, error)

	// FindByEmail returns a customer by email address.
	// Returns (nil, nil) when not found.
	FindByEmail(ctx context.Context, email string) (*Customer, error)

	// Create persists a new customer.
	Create(ctx context.Context, c *Customer) error

	// UpdateProfile writes only first_name and last_name.
	// Returns apperror.NotFound when the customer does not exist.
	UpdateProfile(ctx context.Context, customerID, firstName, lastName string) error

	// SetPendingEmailNonce writes only the pending email-change nonce.
	// Returns apperror.NotFound when the customer does not exist.
	SetPendingEmailNonce(ctx context.Context, customerID, nonce string) error

	// ConfirmEmailChange sets email and email_verified_at and clears the
	// pending nonce, only while the stored nonce equals nonce (compare-and-set).
	// Returns apperror.NotFound when the customer is gone or the nonce no longer
	// matches, apperror.Conflict when the email is taken.
	ConfirmEmailChange(ctx context.Context, customerID, nonce, newEmail string) error

	// MarkEmailVerified sets email_verified_at only while it is null.
	// Already verified or missing customers are a no-op.
	MarkEmailVerified(ctx context.Context, customerID string) error

	// ListCustomers returns a paginated slice of customers ordered by email.
	ListCustomers(ctx context.Context, offset, limit int) ([]Customer, error)

	// BumpTokenGeneration atomically increments the customer's token generation.
	BumpTokenGeneration(ctx context.Context, customerID string) error

	// ChangePasswordAndBumpTokenGeneration atomically updates the password hash
	// and invalidates previously issued tokens by incrementing token generation.
	ChangePasswordAndBumpTokenGeneration(ctx context.Context, customerID, passwordHash string) error

	// Delete removes a customer by ID. Only accounts with role customer are
	// removed: an admin-role account returns AdminRoleDeleteRefused (validation)
	// and stays. Returns apperror.NotFound when the customer does not exist.
	Delete(ctx context.Context, id string) error
}
