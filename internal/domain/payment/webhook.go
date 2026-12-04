package payment

import "errors"

// ErrSignatureMissing indicates the request had no signature header.
var ErrSignatureMissing = errors.New("payment: webhook signature missing")

// ErrSignatureInvalid indicates the signature did not match.
var ErrSignatureInvalid = errors.New("payment: webhook signature invalid")

// ErrWebhookNotConfigured indicates the provider has no webhook secret, so
// its webhooks cannot be verified and are refused.
var ErrWebhookNotConfigured = errors.New("payment: webhook secret not configured for provider")

// WebhookVerifier verifies the authenticity of an incoming webhook request.
type WebhookVerifier interface {
	// Verify checks that signature is valid for the given raw body and provider.
	// Returns ErrWebhookNotConfigured when the provider has no secret (and is
	// not explicitly allowed unsigned), ErrSignatureMissing when signature is
	// empty, ErrSignatureInvalid when verification fails, or nil when the
	// signature is valid.
	Verify(provider string, signature string, body []byte) error
}
