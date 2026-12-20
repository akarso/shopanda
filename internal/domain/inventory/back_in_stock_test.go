package inventory

import "testing"

// PR-1918c2.
func TestSubscriptionStatus_IsOpen(t *testing.T) {
	for s, want := range map[SubscriptionStatus]bool{
		SubscriptionPending: true, SubscriptionConfirmed: true, SubscriptionNotified: false, SubscriptionUnsubscribed: false, "": false,
	} {
		if s.IsOpen() != want {
			t.Errorf("%q: IsOpen = %v", s, !want)
		}
	}
	one := &BackInStockRefusedError{Rows: make([]BackInStockRowError, 1)}
	two := &BackInStockRefusedError{Rows: make([]BackInStockRowError, 2)}
	if one.Error() != "1 sign-up could not be unsubscribed; nothing was changed" || two.Error() != "2 sign-ups could not be unsubscribed; nothing was changed" {
		t.Errorf("%q / %q", one.Error(), two.Error())
	}
}
