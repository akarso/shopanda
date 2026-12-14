package pluginsdk

import (
	"context"
	"fmt"
	"maps"
	"runtime/debug"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/pkg/extapi"
)

// adaptMethodSchema converts the public schema into the core schema. Validation
// happens when the core registry registers it.
func adaptMethodSchema(s extapi.MethodSchema) checkoutmethod.Schema {
	out := checkoutmethod.Schema{
		DefaultTitle:     s.DefaultTitle,
		DefaultSortOrder: s.DefaultSortOrder,
		DefaultEnabled:   s.DefaultEnabled,
		Fields:           make([]checkoutmethod.FieldSpec, 0, len(s.Fields)),
	}
	for _, f := range s.Fields {
		out.Fields = append(out.Fields, checkoutmethod.FieldSpec{
			Key:         f.Key,
			Label:       f.Label,
			Description: f.Description,
			Type:        checkoutmethod.FieldType(f.Type),
			Options:     append([]string(nil), f.Options...),
			Scope:       checkoutmethod.FieldScope(f.Scope),
			Default:     f.Default,
			Secret:      f.Secret,
			EnvVar:      f.EnvVar,
		})
	}
	return out
}

// methodCallTimeout bounds one plugin quote or initiate call.
var methodCallTimeout = 10 * time.Second

// maxInFlightCalls bounds concurrent plugin callbacks per method, so a hung
// provider cannot pile up goroutines (a timed-out callback keeps its slot until it returns).
// Sized for a healthy 1-3 s carrier API under sale load; fixed for now (not configurable).
const maxInFlightCalls = 100

// methodGuard bounds and protects the callbacks of one registered method.
type methodGuard struct {
	log  logger.Logger // may be nil
	slot chan struct{}
}

func newMethodGuard(log logger.Logger) *methodGuard {
	return &methodGuard{log: log, slot: make(chan struct{}, maxInFlightCalls)}
}

func (g *methodGuard) errorEvent(ctx context.Context, event string, err error, fields map[string]interface{}) {
	if g.log != nil {
		logger.WithContext(g.log, ctx).Error(event, err, fields)
	}
}

func (g *methodGuard) warn(ctx context.Context, event string, fields map[string]interface{}) {
	if g.log != nil {
		logger.WithContext(g.log, ctx).Warn(event, fields)
	}
}

// callGuarded runs fn in its own goroutine with a timeout and an in-flight cap.
// A panic becomes a generic error (its type and stack go to the log, never into
// the error), and the caller stops waiting at the deadline even if fn ignores its
// context; fn is then left to finish on its own and keeps its slot until it returns.
// A callback that never returns holds its slot until the process restarts.
func callGuarded[T any](g *methodGuard, ctx context.Context, what string, fields map[string]interface{}, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	select {
	case g.slot <- struct{}{}:
	default:
		g.warn(ctx, "plugin_method.busy", merge(fields, map[string]interface{}{"callback": what}))
		return zero, fmt.Errorf("%s: unavailable, too many calls in progress", what)
	}
	ctx, cancel := context.WithTimeout(ctx, methodCallTimeout)
	defer cancel()
	type result struct {
		val T
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-g.slot }()
		defer func() {
			if r := recover(); r != nil {
				err := fmt.Errorf("%s: plugin callback failed (see server log)", what)
				g.errorEvent(ctx, "plugin_method.panic", err, merge(fields, map[string]interface{}{
					"callback": what, "panic_type": fmt.Sprintf("%T", r), "stack": truncateStack(debug.Stack()),
				}))
				done <- result{err: err}
			}
		}()
		v, err := fn(ctx)
		done <- result{val: v, err: err}
	}()
	select {
	case r := <-done:
		return r.val, r.err
	case <-ctx.Done():
		// A result that is already ready wins over the timeout (select picks at random).
		select {
		case r := <-done:
			return r.val, r.err
		default:
		}
		// Loud and distinct: the provider may still complete the call (see PaymentRequest.PaymentID).
		err := fmt.Errorf("%s: %w", what, ctx.Err())
		g.errorEvent(ctx, "plugin_method.timeout", err, merge(fields, map[string]interface{}{"callback": what}))
		return zero, err
	}
}

func merge(a, b map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// plainText reports whether s is within max characters and has no control characters.
func plainText(s string, max int) bool {
	if utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validMethodCode(kind, code string) error {
	if !checkoutmethod.ValidCode(code) {
		return fmt.Errorf("pluginsdk: invalid %s method code %q (lowercase letters, digits and underscore, 2-32 characters, starting with a letter)", kind, code)
	}
	return nil
}

// shippingMethodBridge adapts a plugin quote function to a core shipping.Provider.
type shippingMethodBridge struct {
	method shipping.ShippingMethod
	quote  extapi.ShippingQuoteFunc
	guard  *methodGuard
}

func (b *shippingMethodBridge) Method() shipping.ShippingMethod { return b.method }

func (b *shippingMethodBridge) CalculateRate(ctx context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	q, err := callGuarded(b.guard, ctx, "shipping method "+string(b.method), map[string]interface{}{"method": string(b.method), "cart_id": req.CartID}, func(ctx context.Context) (extapi.ShippingQuote, error) {
		return b.quote(ctx, extapi.ShippingQuoteRequest{
			CartID:        req.CartID,
			Currency:      req.Currency,
			ItemCount:     req.ItemCount,
			Country:       req.Country,
			SubtotalMinor: req.SubtotalMinor,
			SubtotalKnown: req.SubtotalKnown,
			WeightGrams:   req.WeightGrams,
			WeightKnown:   req.WeightKnown,
			// Settings are scalars (schema-validated), so a shallow copy isolates them.
			Fields: maps.Clone(req.Fields),
		})
	})
	if err != nil {
		return shipping.ShippingRate{}, fmt.Errorf("shipping method %q: %w", b.method, err)
	}
	if q.AmountMinor < 0 || q.AmountMinor > extapi.MaxShippingAmountMinor {
		return shipping.ShippingRate{}, fmt.Errorf("shipping method %q: amount %d out of range", b.method, q.AmountMinor)
	}
	if !plainText(q.Ref, extapi.MaxMethodRefLen) || !plainText(q.Label, extapi.MaxMethodLabelLen) {
		return shipping.ShippingRate{}, fmt.Errorf("shipping method %q: invalid ref or label (too long or control characters)", b.method)
	}
	cost, err := shared.NewMoney(q.AmountMinor, req.Currency)
	if err != nil {
		return shipping.ShippingRate{}, fmt.Errorf("shipping method %q: %w", b.method, err)
	}
	return shipping.ShippingRate{ProviderRef: q.Ref, Cost: cost, Label: q.Label}, nil
}

// paymentMethodBridge adapts a plugin initiate function to a core payment.Provider.
type paymentMethodBridge struct {
	method   payment.PaymentMethod
	initiate extapi.PaymentInitiateFunc
	guard    *methodGuard
}

func (b *paymentMethodBridge) Method() payment.PaymentMethod { return b.method }

func (b *paymentMethodBridge) Initiate(ctx context.Context, p *payment.Payment, fields map[string]any) (payment.ProviderResult, error) {
	if p == nil {
		return payment.ProviderResult{}, fmt.Errorf("payment method %q: payment is required", b.method)
	}
	res, err := callGuarded(b.guard, ctx, "payment method "+string(b.method), map[string]interface{}{"method": string(b.method), "payment_id": p.ID, "order_id": p.OrderID}, func(ctx context.Context) (extapi.PaymentResult, error) {
		return b.initiate(ctx, extapi.PaymentRequest{
			PaymentID:   p.ID,
			OrderID:     p.OrderID,
			AmountMinor: p.Amount.Amount(),
			Currency:    p.Amount.Currency(),
			Fields:      maps.Clone(fields),
		})
	})
	if err != nil {
		return payment.ProviderResult{}, fmt.Errorf("payment method %q: %w", b.method, err)
	}
	if res.Approved && res.Pending {
		return payment.ProviderResult{}, fmt.Errorf("payment method %q: result cannot be both approved and pending", b.method)
	}
	if !plainText(res.Ref, extapi.MaxMethodRefLen) {
		return payment.ProviderResult{}, fmt.Errorf("payment method %q: invalid ref (too long or control characters)", b.method)
	}
	if res.Pending && res.Ref == "" {
		return payment.ProviderResult{}, fmt.Errorf("payment method %q: pending result needs a ref", b.method)
	}
	if res.Approved && res.ClientSecret != "" {
		return payment.ProviderResult{}, fmt.Errorf("payment method %q: client secret is only for pending results", b.method)
	}
	return payment.ProviderResult{
		ProviderRef:  res.Ref,
		Success:      res.Approved,
		Pending:      res.Pending,
		ClientSecret: res.ClientSecret,
	}, nil
}

// maxPanicStackBytes caps the stack in the panic log so a panic loop cannot flood it.
const maxPanicStackBytes = 4096

func truncateStack(b []byte) string {
	if len(b) <= maxPanicStackBytes {
		return string(b)
	}
	cut := maxPanicStackBytes
	for cut > 0 && !utf8.RuneStart(b[cut]) { // never end on a broken multibyte character
		cut--
	}
	return string(b[:cut]) + "...(truncated)"
}

func truncateText(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "..."
}
