package inventory

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

// ConfigKeyBackInStock is the shop switch for back-in-stock reminders
// (PR-1984). Missing or false means off.
const ConfigKeyBackInStock = "inventory.back_in_stock"

// BackInStockMode is a product's reminder choice: empty follows the shop,
// "off" turns the reminder off for the product.
type BackInStockMode string

const (
	BackInStockInherit BackInStockMode = ""
	BackInStockOff     BackInStockMode = "off"
)

// IsValid reports whether m is a known value.
func (m BackInStockMode) IsValid() bool {
	return m == BackInStockInherit || m == BackInStockOff
}

// BackInStockOffered reports whether a product offers the reminder: the
// shop switch is on and the product did not turn it off.
func BackInStockOffered(shopOn bool, own ProductStockSettings) bool {
	return shopOn && own.BackInStock != BackInStockOff
}

// SubscriptionStatus is the life of a back-in-stock subscription.
type SubscriptionStatus string

const (
	// SubscriptionPending waits for the guest to click the confirmation link.
	SubscriptionPending SubscriptionStatus = "pending"
	// SubscriptionConfirmed waits for stock.
	SubscriptionConfirmed SubscriptionStatus = "confirmed"
	// SubscriptionNotified got its email; it is done.
	SubscriptionNotified SubscriptionStatus = "notified"
	// SubscriptionUnsubscribed was cancelled by the shopper.
	SubscriptionUnsubscribed SubscriptionStatus = "unsubscribed"
)

// MaxConsentTextLen caps the stored consent wording.
const MaxConsentTextLen = 1000

// BackInStockSubscription asks for one email when a product is back.
type BackInStockSubscription struct {
	ID          string
	ProductID   string
	Email       string // lower case
	CustomerID  string // empty for a guest
	StoreID     string // store of the sign-up; empty = default store
	Language    string // primary language of the sign-up page; empty = store language
	Status      SubscriptionStatus
	ConsentText string // wording the guest agreed to
	CreatedAt   time.Time
	ConfirmedAt *time.Time
	NotifiedAt  *time.Time
}

// NormalizeSubscriptionEmail trims and lower-cases an address and checks
// it is one plain address.
func NormalizeSubscriptionEmail(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || len(s) > 254 {
		return "", fmt.Errorf("enter a valid email address")
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Address != s || addr.Name != "" {
		return "", fmt.Errorf("enter a valid email address")
	}
	return s, nil
}

// BackInStockWaiting counts a product's open subscriptions.
type BackInStockWaiting struct {
	Confirmed int // waiting for stock
	Pending   int // waiting for the guest's confirmation click
}

// BackInStockListFilter selects sign-ups for the staff list and export
// (PR-2114, PR-1918c2). Empty fields do not filter. Email, Customer and
// Product are case-insensitive substrings: of the address, of the linked
// account's full name, and of the product name or one of its SKUs.
type BackInStockListFilter struct {
	Status    SubscriptionStatus
	Email     string
	Customer  string
	Product   string
	ProductID string
	IDs       []string // only these sign-ups (export selected)
	Oldest    bool     // oldest first; the default is newest first
	Offset    int
	Limit     int
}

// BackInStockListRow is one sign-up with its product (and linked
// account's name), for staff.
type BackInStockListRow struct {
	BackInStockSubscription
	ProductName    string
	ProductSlug    string
	CustomerName   string
	UnsubscribedAt *time.Time
}

// BackInStockLister lists sign-ups, newest first unless the filter asks
// for oldest first; ties go by id in the same direction.
type BackInStockLister interface {
	ListBackInStock(ctx context.Context, f BackInStockListFilter) ([]BackInStockListRow, error)
}

// BackInStockGrid is the staff list: rows and the count the same filter
// matches (PR-1918c2).
type BackInStockGrid interface {
	BackInStockLister
	CountBackInStock(ctx context.Context, f BackInStockListFilter) (int, error)
}

// IsOpen reports whether a subscription still waits (pending or
// confirmed): only those can be unsubscribed.
func (s SubscriptionStatus) IsOpen() bool {
	return s == SubscriptionPending || s == SubscriptionConfirmed
}

// MaxBackInStockBatch is the most sign-ups one batch unsubscribe or
// export of a selection may name (PR-1918c2).
const MaxBackInStockBatch = 500

// BackInStockRowError names a sign-up a batch refused.
type BackInStockRowError struct {
	SignupID string
	Message  string
}

// BackInStockRefusedError is returned when one or more sign-ups cannot be
// used. Nothing was written.
type BackInStockRefusedError struct {
	Rows []BackInStockRowError
}

func (e *BackInStockRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 sign-up could not be unsubscribed; nothing was changed"
	}
	return fmt.Sprintf("%d sign-ups could not be unsubscribed; nothing was changed", len(e.Rows))
}

// BackInStockUnsubscriber unsubscribes many sign-ups in one transaction,
// all or nothing: unknown sign-ups and ones no longer open are refused
// with *BackInStockRefusedError.
type BackInStockUnsubscriber interface {
	UnsubscribeBackInStockBatch(ctx context.Context, ids []string, at time.Time) error
}

// BackInStockRepository stores back-in-stock subscriptions.
type BackInStockRepository interface {
	// CreateBackInStockSubscription inserts s. When the address already has
	// an open (pending or confirmed) subscription for the product, nothing
	// is inserted and that subscription is returned.
	CreateBackInStockSubscription(ctx context.Context, s BackInStockSubscription) (existing *BackInStockSubscription, err error)
	// FindBackInStockSubscription returns nil when id is unknown.
	FindBackInStockSubscription(ctx context.Context, id string) (*BackInStockSubscription, error)
	// ConfirmBackInStockSubscription moves pending → confirmed. False when
	// the subscription was not pending.
	ConfirmBackInStockSubscription(ctx context.Context, id string, at time.Time) (bool, error)
	// UnsubscribeBackInStock moves pending or confirmed → unsubscribed.
	UnsubscribeBackInStock(ctx context.Context, id string, at time.Time) (bool, error)
	// ClaimBackInStockReady marks up to limit confirmed subscriptions whose
	// product has stock again as notified and returns them. productID ""
	// means any product. Concurrent claims never return the same row.
	ClaimBackInStockReady(ctx context.Context, productID string, limit int, at time.Time) ([]BackInStockSubscription, error)
	// ReleaseBackInStockClaim moves notified → confirmed after the email
	// could not be queued.
	ReleaseBackInStockClaim(ctx context.Context, id string) error
	// CountBackInStockWaiting counts the product's open subscriptions.
	CountBackInStockWaiting(ctx context.Context, productID string) (BackInStockWaiting, error)
	// CountBackInStockSince counts subscriptions created for email since t
	// (sign-up rate limit).
	CountBackInStockSince(ctx context.Context, email string, since time.Time) (int, error)
}
