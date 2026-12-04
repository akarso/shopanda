package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"

	"github.com/akarso/shopanda/internal/domain/payment"
)

// Compile-time check.
var _ payment.WebhookVerifier = (*HMACVerifier)(nil)

// HMACVerifier verifies webhook signatures using HMAC-SHA256 with
// per-provider secrets. A provider without a configured secret is refused
// (payment.ErrWebhookNotConfigured), except "manual" when AllowUnsignedManual
// is set (PR-1924, F26).
type HMACVerifier struct {
	secrets             map[string]string // provider → secret
	allowUnsignedManual bool
}

// Option configures an HMACVerifier.
type Option func(*HMACVerifier)

// AllowUnsignedManual accepts unsigned "manual" webhooks when no secret is
// configured for "manual". Off by default; a configured secret still wins.
func AllowUnsignedManual() Option {
	return func(v *HMACVerifier) { v.allowUnsignedManual = true }
}

// NewHMACVerifier creates an HMACVerifier from a provider→secret map.
func NewHMACVerifier(secrets map[string]string, opts ...Option) *HMACVerifier {
	cp := make(map[string]string, len(secrets))
	for k, v := range secrets {
		cp[k] = v
	}
	v := &HMACVerifier{secrets: cp}
	for _, opt := range opts {
		opt(v)
	}
	return v
}

// Verify checks the HMAC-SHA256 signature for a given provider.
// Expected format of signature: hex-encoded HMAC-SHA256 digest.
func (v *HMACVerifier) Verify(provider string, signature string, body []byte) error {
	secret := v.secrets[provider]
	if secret == "" {
		if v.allowUnsignedManual && provider == string(payment.MethodManual) {
			return nil
		}
		return payment.ErrWebhookNotConfigured
	}

	if signature == "" {
		return payment.ErrSignatureMissing
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(signature), []byte(expected)) {
		return payment.ErrSignatureInvalid
	}

	return nil
}
