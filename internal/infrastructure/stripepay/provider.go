package stripepay

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
)

const defaultBaseURL = "https://api.stripe.com"

// maxResponseSize is the maximum bytes read from a Stripe API response (1 MiB).
const maxResponseSize = 1 << 20

// Compile-time check that Provider implements payment.Provider.
var _ payment.Provider = (*Provider)(nil)

var _ payment.PublishableKeyModeChecker = (*Provider)(nil)

// Provider implements payment.Provider using the Stripe PaymentIntents API.
// It creates a PaymentIntent and returns a client secret for frontend
// confirmation via Stripe.js.
type Provider struct {
	secretKey string
	baseURL   string
	client    *http.Client
}

// Option configures a Provider.
type Option func(*Provider)

// WithBaseURL overrides the Stripe API base URL (for testing).
func WithBaseURL(u string) Option {
	return func(p *Provider) { p.baseURL = u }
}

// NewProvider creates a Stripe payment provider.
// Returns an error if secretKey is empty.
func NewProvider(secretKey string, opts ...Option) (*Provider, error) {
	if secretKey == "" {
		return nil, fmt.Errorf("stripepay: secret key must not be empty")
	}
	p := &Provider{
		secretKey: secretKey,
		baseURL:   defaultBaseURL,
		client:    &http.Client{Timeout: 30 * time.Second},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

// PublishableKeyMatchesMode compares the key modes without exposing the API key.
func (p *Provider) PublishableKeyMatchesMode(key string) bool {
	for _, mode := range []string{"test_", "live_"} {
		if strings.HasPrefix(p.secretKey, "sk_"+mode) || strings.HasPrefix(p.secretKey, "rk_"+mode) {
			return strings.HasPrefix(key, "pk_"+mode)
		}
	}
	return false
}

// Method returns payment.MethodStripe.
func (p *Provider) Method() payment.PaymentMethod {
	return payment.MethodStripe
}

// paymentIntentResponse is the subset of Stripe's PaymentIntent object
// that we need for initiating a payment.
type paymentIntentResponse struct {
	ID           string `json:"id"`
	ClientSecret string `json:"client_secret"`
	Status       string `json:"status"`
}

// stripeErrorResponse represents a Stripe API error envelope.
type stripeErrorResponse struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// Initiate creates a Stripe PaymentIntent for the given payment.
// The payment stays pending; the frontend uses the returned ClientSecret
// with Stripe.js to confirm the payment. A webhook later completes or
// fails the payment.
func (p *Provider) Initiate(ctx context.Context, py *payment.Payment, _ map[string]any) (payment.ProviderResult, error) {
	if py == nil {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: payment must not be nil")
	}

	form := url.Values{}
	form.Set("amount", strconv.FormatInt(py.Amount.Amount(), 10))
	form.Set("currency", strings.ToLower(py.Amount.Currency()))
	form.Set("metadata[order_id]", py.OrderID)
	form.Set("metadata[payment_id]", py.ID)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		p.baseURL+"/v1/payment_intents", strings.NewReader(form.Encode()))
	if err != nil {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.secretKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", py.ID)

	resp, err := p.client.Do(req)
	if err != nil {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var se stripeErrorResponse
		_ = json.Unmarshal(body, &se)
		if se.Error.Message != "" {
			return payment.ProviderResult{}, fmt.Errorf("stripepay: API error %d: %s", resp.StatusCode, se.Error.Message)
		}
		return payment.ProviderResult{}, fmt.Errorf("stripepay: API error %d", resp.StatusCode)
	}

	if len(body) == maxResponseSize {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: response exceeded %d bytes", maxResponseSize)
	}

	var pi paymentIntentResponse
	if err := json.Unmarshal(body, &pi); err != nil {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: parse response: %w", err)
	}

	if pi.ID == "" || pi.ClientSecret == "" {
		return payment.ProviderResult{}, fmt.Errorf("stripepay: missing id or client_secret in response")
	}

	return payment.ProviderResult{
		ProviderRef:  pi.ID,
		Pending:      true,
		ClientSecret: pi.ClientSecret,
	}, nil
}

// refundResponse is the subset of Stripe's Refund object we need.
type refundResponse struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// Refund creates a Stripe refund against a PaymentIntent. The idempotency
// key is refund:<payment_intent>:<reference>, so a retry of one refund is
// deduplicated by Stripe while two refunds of the same amount are not.
func (p *Provider) Refund(ctx context.Context, providerRef string, amount int64, currency, reference string) (payment.RefundResult, error) {
	if providerRef == "" {
		return payment.RefundResult{}, fmt.Errorf("stripepay: provider ref must not be empty")
	}
	if reference == "" {
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund reference must not be empty")
	}
	if amount <= 0 {
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund amount must be > 0")
	}

	form := url.Values{}
	form.Set("payment_intent", providerRef)
	form.Set("amount", strconv.FormatInt(amount, 10))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		p.baseURL+"/v1/refunds", strings.NewReader(form.Encode()))
	if err != nil {
		return payment.RefundResult{}, fmt.Errorf("stripepay: build refund request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+p.secretKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Idempotency-Key", "refund:"+providerRef+":"+reference)

	resp, err := p.client.Do(req)
	if err != nil {
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return payment.RefundResult{}, fmt.Errorf("stripepay: read refund response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		var se stripeErrorResponse
		_ = json.Unmarshal(body, &se)
		if se.Error.Message != "" {
			return payment.RefundResult{}, fmt.Errorf("stripepay: refund API error %d: %s", resp.StatusCode, se.Error.Message)
		}
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund API error %d", resp.StatusCode)
	}

	if len(body) == maxResponseSize {
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund response exceeded %d bytes", maxResponseSize)
	}

	var ref refundResponse
	if err := json.Unmarshal(body, &ref); err != nil {
		return payment.RefundResult{}, fmt.Errorf("stripepay: parse refund response: %w", err)
	}

	if ref.ID == "" {
		return payment.RefundResult{}, fmt.Errorf("stripepay: missing id in refund response")
	}

	switch ref.Status {
	case "succeeded":
		return payment.RefundResult{ProviderRef: ref.ID}, nil
	case "pending", "requires_action":
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund %s is %s; reconcile via charge.refunded webhook", ref.ID, ref.Status)
	default:
		return payment.RefundResult{}, fmt.Errorf("stripepay: refund %s has unexpected status %q", ref.ID, ref.Status)
	}
}

func Schema(enabled bool, publishableKey string) checkoutmethod.Schema {
	return checkoutmethod.Schema{DefaultTitle: "Stripe", DefaultSortOrder: 20, DefaultEnabled: enabled,
		Fields: []checkoutmethod.FieldSpec{
			{Key: "publishable_key", Label: "Publishable key", Type: checkoutmethod.FieldTypeString, Scope: checkoutmethod.FieldScopeGlobal, Default: publishableKey},
			{Key: "secret_key", Type: checkoutmethod.FieldTypeString, Scope: checkoutmethod.FieldScopeGlobal, Secret: true, EnvVar: "SHOPANDA_PAYMENT_STRIPE_SECRET_KEY"},
			{Key: "webhook_secret", Type: checkoutmethod.FieldTypeString, Scope: checkoutmethod.FieldScopeGlobal, Secret: true, EnvVar: "SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET"},
		}}
}
