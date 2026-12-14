package main

import "fmt"

// stripeWebhookSecret returns the Stripe webhook signing secret from
// SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET. Stripe enabled without it is a
// startup error: without the Stripe route, unsigned events would have no
// verified handler (PR-1924, F26). A configured signing secret enables
// webhook handling independently of checkout.
func stripeWebhookSecret(enabled bool, getenv func(string) string) (string, error) {
	secret := getenv("SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET")
	if enabled && secret == "" {
		return "", fmt.Errorf("payment.stripe.enabled requires SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET (Stripe webhook signing secret)")
	}
	return secret, nil
}
