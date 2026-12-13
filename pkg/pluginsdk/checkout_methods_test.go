package pluginsdk_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/extapi"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

func TestHost_RegisterShippingMethod_RoundTrip(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	var got extapi.ShippingQuoteRequest
	schema := extapi.MethodSchema{DefaultTitle: "Acme", Fields: []extapi.MethodField{
		{Key: "fee", Label: "Fee", Type: extapi.MethodFieldMoney, Scope: extapi.MethodScopeStore},
	}}
	err := h.RegisterShippingMethod("acme_ship", schema, func(_ context.Context, r extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		got = r
		return extapi.ShippingQuote{Ref: "r1", AmountMinor: 1234, Label: "Acme"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := app.ShippingRegistry()
	p, ok := reg.Get("acme_ship")
	if !ok {
		t.Fatal("provider missing")
	}
	if s, ok := reg.Schema("acme_ship"); !ok || s.DefaultTitle != "Acme" || len(s.Fields) != 1 {
		t.Fatalf("schema = %+v", s)
	}
	rate, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{CartID: "c1", Currency: "PLN", ItemCount: 3, Fields: map[string]any{"fee": int64(5)}})
	if err != nil {
		t.Fatal(err)
	}
	if rate.Cost.Amount() != 1234 || rate.Cost.Currency() != "PLN" || rate.ProviderRef != "r1" || rate.Label != "Acme" {
		t.Fatalf("rate = %+v", rate)
	}
	if got.CartID != "c1" || got.ItemCount != 3 || got.Currency != "PLN" || got.Fields["fee"] != int64(5) {
		t.Fatalf("request = %+v", got)
	}
}

func TestHost_RegisterShippingMethod_Errors(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	ok := func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		return extapi.ShippingQuote{}, nil
	}
	if err := h.RegisterShippingMethod("Bad Code", extapi.MethodSchema{}, ok); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("bad code = %v", err)
	}
	if err := h.RegisterShippingMethod("acme_ship", extapi.MethodSchema{}, nil); err == nil {
		t.Fatal("nil quote must fail")
	}
	if err := h.RegisterShippingMethod("acme_ship", extapi.MethodSchema{}, ok); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterShippingMethod("acme_ship", extapi.MethodSchema{}, ok); err == nil {
		t.Fatal("duplicate must fail")
	}
	secret := extapi.MethodSchema{Fields: []extapi.MethodField{{Key: "k", Type: extapi.MethodFieldString, Scope: extapi.MethodScopeStore, Secret: true}}}
	if err := h.RegisterShippingMethod("acme_two", secret, ok); err == nil {
		t.Fatal("invalid schema must fail")
	}
	// A failing quote and a negative amount are errors, not free shipping.
	bad := func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		return extapi.ShippingQuote{AmountMinor: -1}, nil
	}
	if err := h.RegisterShippingMethod("acme_neg", extapi.MethodSchema{}, bad); err != nil {
		t.Fatal(err)
	}
	p, _ := app.ShippingRegistry().Get("acme_neg")
	if _, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"}); err == nil {
		t.Fatal("negative amount must fail")
	}
	boom := errors.New("boom")
	if err := h.RegisterShippingMethod("acme_err", extapi.MethodSchema{}, func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		return extapi.ShippingQuote{}, boom
	}); err != nil {
		t.Fatal(err)
	}
	p, _ = app.ShippingRegistry().Get("acme_err")
	if _, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}

func TestHost_RegisterPaymentMethod_RoundTrip(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	var got extapi.PaymentRequest
	err := h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{DefaultTitle: "Acme pay"}, func(_ context.Context, r extapi.PaymentRequest) (extapi.PaymentResult, error) {
		got = r
		return extapi.PaymentResult{Ref: "p1", Pending: true, ClientSecret: "sec"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pr, ok := app.PaymentRegistry().Get("acme_pay")
	if !ok {
		t.Fatal("provider missing")
	}
	amount, _ := shared.NewMoney(2500, "PLN")
	pay, err := payment.NewPayment("pay1", "ord1", "acme_pay", amount)
	if err != nil {
		t.Fatal(err)
	}
	res, err := pr.Initiate(context.Background(), &pay, map[string]any{"x": "y"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProviderRef != "p1" || !res.Pending || res.Success || res.ClientSecret != "sec" {
		t.Fatalf("result = %+v", res)
	}
	if got.PaymentID != "pay1" || got.OrderID != "ord1" || got.AmountMinor != 2500 || got.Currency != "PLN" || got.Fields["x"] != "y" {
		t.Fatalf("request = %+v", got)
	}
}

func TestHost_RegisterPaymentMethod_Errors(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	both := func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{Approved: true, Pending: true}, nil
	}
	if err := h.RegisterPaymentMethod("x", extapi.MethodSchema{}, both); err == nil {
		t.Fatal("short code must fail")
	}
	if err := h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{}, nil); err == nil {
		t.Fatal("nil initiate must fail")
	}
	if err := h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{}, both); err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{}, both); err == nil {
		t.Fatal("duplicate must fail")
	}
	pr, _ := app.PaymentRegistry().Get("acme_pay")
	amount, _ := shared.NewMoney(100, "PLN")
	pay, _ := payment.NewPayment("p", "o", "acme_pay", amount)
	if _, err := pr.Initiate(context.Background(), &pay, nil); err == nil {
		t.Fatal("approved+pending must fail")
	}
}

func TestShippingBridge_GuardsAndContext(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	var req extapi.ShippingQuoteRequest
	var hasDeadline bool
	reg := func(code string, f extapi.ShippingQuoteFunc) shipping.Provider {
		t.Helper()
		if err := h.RegisterShippingMethod(code, extapi.MethodSchema{}, f); err != nil {
			t.Fatal(err)
		}
		p, _ := app.ShippingRegistry().Get(shipping.ShippingMethod(code))
		return p
	}
	ctx := context.Background()
	q := shipping.QuoteRequest{Currency: "PLN", Country: "PL", SubtotalMinor: 9900, SubtotalKnown: true, WeightGrams: 1250, WeightKnown: true}

	ok := reg("acme_ok", func(c context.Context, r extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		_, hasDeadline = c.Deadline()
		req = r
		return extapi.ShippingQuote{}, nil
	})
	if _, err := ok.CalculateRate(ctx, q); err != nil {
		t.Fatal(err)
	}
	if req.Country != "PL" || req.SubtotalMinor != 9900 || !req.SubtotalKnown || req.WeightGrams != 1250 || !req.WeightKnown || !hasDeadline {
		t.Fatalf("req=%+v deadline=%v", req, hasDeadline)
	}

	panicky := reg("acme_panic", func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		var m map[string]int
		m["x"] = 1
		return extapi.ShippingQuote{}, nil
	})
	if _, err := panicky.CalculateRate(ctx, q); err == nil || !strings.Contains(err.Error(), "callback failed") {
		t.Fatalf("panic = %v", err)
	}

	big := reg("acme_big", func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		return extapi.ShippingQuote{AmountMinor: math.MaxInt64}, nil
	})
	if _, err := big.CalculateRate(ctx, q); err == nil {
		t.Fatal("overflow amount must fail")
	}
}

func TestPaymentBridge_ResultRules(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	amount, _ := shared.NewMoney(100, "PLN")
	pay, _ := payment.NewPayment("p", "o", "acme_pay", amount)
	run := func(code string, f extapi.PaymentInitiateFunc) error {
		t.Helper()
		if err := h.RegisterPaymentMethod(code, extapi.MethodSchema{}, f); err != nil {
			t.Fatal(err)
		}
		p, _ := app.PaymentRegistry().Get(payment.PaymentMethod(code))
		_, err := p.Initiate(context.Background(), &pay, nil)
		return err
	}
	if err := run("acme_noref", func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{Pending: true}, nil
	}); err == nil {
		t.Fatal("pending without ref must fail")
	}
	if err := run("acme_secret", func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{Approved: true, ClientSecret: "s"}, nil
	}); err == nil {
		t.Fatal("approved with client secret must fail")
	}
	if err := run("acme_panic", func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		panic("boom")
	}); err == nil || !strings.Contains(err.Error(), "callback failed") {
		t.Fatalf("panic = %v", err)
	}
	if err := run("acme_decline", func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{}, nil
	}); err != nil {
		t.Fatalf("decline is not an error: %v", err)
	}
}

func TestHost_SecretFieldIsAcceptedAndNotPublic(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	schema := extapi.MethodSchema{Fields: []extapi.MethodField{
		{Key: "api_key", Label: "API key", Type: extapi.MethodFieldString, Scope: extapi.MethodScopeGlobal, Secret: true, EnvVar: "ACME_API_KEY"},
	}}
	if err := h.RegisterPaymentMethod("acme_pay", schema, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		return extapi.PaymentResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	s, _ := app.PaymentRegistry().Schema("acme_pay")
	f, _ := s.Field("api_key")
	if !f.Secret || f.EnvVar != "ACME_API_KEY" {
		t.Fatalf("field = %+v", f)
	}
}

func TestBridge_TimeoutWhenCallbackIgnoresContext(t *testing.T) {
	defer pluginsdk.SetMethodCallTimeoutForTest(50 * time.Millisecond)()
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	release := make(chan struct{})
	defer close(release)
	if err := h.RegisterShippingMethod("acme_slow", extapi.MethodSchema{}, func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		<-release // blocking call that never looks at ctx
		return extapi.ShippingQuote{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	p, _ := app.ShippingRegistry().Get("acme_slow")
	start := time.Now()
	_, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
}

func TestShippingBridge_RejectsLongRefAndLabel(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	long := strings.Repeat("x", extapi.MaxMethodRefLen+1)
	for code, q := range map[string]extapi.ShippingQuote{
		"acme_ref":   {Ref: long},
		"acme_label": {Label: strings.Repeat("é", extapi.MaxMethodLabelLen+1)},
	} {
		q := q
		if err := h.RegisterShippingMethod(code, extapi.MethodSchema{}, func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) { return q, nil }); err != nil {
			t.Fatal(err)
		}
		p, _ := app.ShippingRegistry().Get(shipping.ShippingMethod(code))
		if _, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"}); err == nil {
			t.Fatalf("%s must fail", code)
		}
	}
}

type captureLog struct {
	mu     sync.Mutex
	events []string
	fields []map[string]interface{}
}

func (l *captureLog) rec(e string, f map[string]interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, e)
	l.fields = append(l.fields, f)
}
func (l *captureLog) Info(e string, f map[string]interface{})           { l.rec(e, f) }
func (l *captureLog) Warn(e string, f map[string]interface{})           { l.rec(e, f) }
func (l *captureLog) Error(e string, _ error, f map[string]interface{}) { l.rec(e, f) }

func TestPaymentBridge_TimeoutIsLoggedWithPaymentID(t *testing.T) {
	defer pluginsdk.SetMethodCallTimeoutForTest(30 * time.Millisecond)()
	log := &captureLog{}
	app := &plugin.App{Logger: log}
	h := pluginsdk.AsHostFor(app, "acme")
	release := make(chan struct{})
	defer close(release)
	_ = h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
		<-release
		return extapi.PaymentResult{}, nil
	})
	p, _ := app.PaymentRegistry().Get("acme_pay")
	amount, _ := shared.NewMoney(100, "PLN")
	pay, _ := payment.NewPayment("pay-42", "o", "acme_pay", amount)
	if _, err := p.Initiate(context.Background(), &pay, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	if len(log.events) != 1 || log.events[0] != "plugin_method.timeout" || log.fields[0]["payment_id"] != "pay-42" {
		t.Fatalf("log = %v %v", log.events, log.fields)
	}
}

func TestBridge_PanicErrorHasNoDetailsAndLogHasStack(t *testing.T) {
	log := &captureLog{}
	app := &plugin.App{Logger: log}
	h := pluginsdk.AsHostFor(app, "acme")
	_ = h.RegisterShippingMethod("acme_panic", extapi.MethodSchema{}, func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		panic("secret-token-123")
	})
	p, _ := app.ShippingRegistry().Get("acme_panic")
	_, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"})
	if err == nil || strings.Contains(err.Error(), "secret-token-123") || strings.Contains(err.Error(), "goroutine") {
		t.Fatalf("err = %v", err)
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	st, _ := log.fields[0]["stack"].(string)
	if log.events[0] != "plugin_method.panic" || !strings.Contains(st, "goroutine") {
		t.Fatalf("log = %v", log.events)
	}
	if log.fields[0]["panic_type"] != "string" {
		t.Fatalf("fields = %v", log.fields[0])
	}
}

func TestBridge_InFlightCap(t *testing.T) {
	defer pluginsdk.SetMethodCallTimeoutForTest(20 * time.Millisecond)()
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	release := make(chan struct{})
	defer close(release)
	_ = h.RegisterShippingMethod("acme_hung", extapi.MethodSchema{}, func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		<-release
		return extapi.ShippingQuote{}, nil
	})
	p, _ := app.ShippingRegistry().Get("acme_hung")
	for i := 0; i < 100; i++ { // each times out but keeps its slot
		if _, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	start := time.Now()
	_, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"})
	if err == nil || errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 15*time.Millisecond {
		t.Fatalf("101st call must fail at once: %v after %v", err, time.Since(start))
	}
}

func TestBridge_LateResultDoesNotLeakIntoNextCall(t *testing.T) {
	defer pluginsdk.SetMethodCallTimeoutForTest(30 * time.Millisecond)()
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	var calls int32
	release := make(chan struct{})
	_ = h.RegisterShippingMethod("acme_late", extapi.MethodSchema{}, func(context.Context, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			<-release
			return extapi.ShippingQuote{AmountMinor: 111}, nil // finishes after its caller gave up
		}
		return extapi.ShippingQuote{AmountMinor: 222}, nil
	})
	p, _ := app.ShippingRegistry().Get("acme_late")
	if _, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first = %v", err)
	}
	close(release)
	time.Sleep(20 * time.Millisecond)
	rate, err := p.CalculateRate(context.Background(), shipping.QuoteRequest{Currency: "PLN"})
	if err != nil || rate.Cost.Amount() != 222 {
		t.Fatalf("second = %+v, %v", rate, err)
	}
}

func TestBridge_TextLimitsAndControlCharacters(t *testing.T) {
	app := &plugin.App{}
	h := pluginsdk.AsHostFor(app, "acme")
	amount, _ := shared.NewMoney(100, "PLN")
	for name, ref := range map[string]string{"long": strings.Repeat("é", extapi.MaxMethodRefLen+1), "nul": "a\x00b"} {
		code := "acme_" + name
		_ = h.RegisterPaymentMethod(code, extapi.MethodSchema{}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
			return extapi.PaymentResult{Approved: true, Ref: ref}, nil
		})
		p, _ := app.PaymentRegistry().Get(payment.PaymentMethod(code))
		pay, _ := payment.NewPayment("p", "o", payment.PaymentMethod(code), amount)
		if _, err := p.Initiate(context.Background(), &pay, nil); err == nil {
			t.Fatalf("%s ref must fail", name)
		}
	}
}

// The shallow copy of settings is safe only while every field type is a scalar.
func TestMethodFieldTypes_AreScalar(t *testing.T) {
	for _, ft := range []extapi.MethodFieldType{extapi.MethodFieldString, extapi.MethodFieldText, extapi.MethodFieldInt, extapi.MethodFieldMoney, extapi.MethodFieldBool, extapi.MethodFieldSelect} {
		app := &plugin.App{}
		h := pluginsdk.AsHostFor(app, "acme")
		f := extapi.MethodField{Key: "field_k", Type: ft, Scope: extapi.MethodScopeStore, Options: []string{"a"}}
		if err := h.RegisterPaymentMethod("acme_pay", extapi.MethodSchema{Fields: []extapi.MethodField{f}}, func(context.Context, extapi.PaymentRequest) (extapi.PaymentResult, error) {
			return extapi.PaymentResult{}, nil
		}); err != nil {
			t.Fatalf("%s: %v", ft, err)
		}
	}
}

func TestTruncateStack_KeepsValidUTF8(t *testing.T) {
	for pad := 0; pad < 4; pad++ { // move the 3-byte character across the 4096 boundary
		b := []byte(strings.Repeat("a", 4093+pad) + strings.Repeat("€", 5))
		out := pluginsdk.TruncateStackForTest(b)
		if !utf8.ValidString(out) || !strings.HasSuffix(out, "...(truncated)") {
			t.Fatalf("pad %d: invalid or untruncated output", pad)
		}
	}
	if got := pluginsdk.TruncateStackForTest([]byte("short")); got != "short" {
		t.Fatalf("got %q", got)
	}
}
