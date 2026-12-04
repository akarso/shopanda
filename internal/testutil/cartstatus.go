package testutil

import "github.com/akarso/shopanda/internal/domain/cart"

// CloseCartForCheckout mirrors the postgres CloseForCheckout compare-and-set
// for in-memory test repos: c (the stored cart, may be nil) moves from active
// to checked_out when its version equals expectedVersion; the version bumps.
func CloseCartForCheckout(c *cart.Cart, expectedVersion int) (int, error) {
	if c == nil || c.Version != expectedVersion || !c.IsActive() {
		return 0, cart.ErrCheckoutStatusConflict
	}
	if err := c.Checkout(); err != nil {
		return 0, err
	}
	c.Version++
	return c.Version, nil
}

// ReopenCartAfterCheckout mirrors the postgres ReopenAfterCheckout
// compare-and-set for in-memory test repos.
func ReopenCartAfterCheckout(c *cart.Cart, expectedVersion int) (int, error) {
	if c == nil || c.Version != expectedVersion || c.Status() != cart.CartStatusCheckedOut {
		return 0, cart.ErrCheckoutStatusConflict
	}
	if err := c.SetStatusFromDB(cart.CartStatusActive); err != nil {
		return 0, err
	}
	c.Version++
	return c.Version, nil
}
