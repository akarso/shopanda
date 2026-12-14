package main

import "testing"

// PR-1924 (F26): Stripe enabled without a webhook secret fails at startup.
func TestStripeWebhookSecret(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == "SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET" {
				return v
			}
			return ""
		}
	}
	if _, err := stripeWebhookSecret(true, env("")); err == nil {
		t.Fatal("enabled without secret: want startup error")
	}
	if got, err := stripeWebhookSecret(true, env("whsec_1")); err != nil || got != "whsec_1" {
		t.Fatalf("enabled with secret = %q, %v; want whsec_1, nil", got, err)
	}
	if got, err := stripeWebhookSecret(false, env("whsec_1")); err != nil || got != "whsec_1" {
		t.Fatalf("disabled = %q, %v; want whsec_1, nil", got, err)
	}
}
