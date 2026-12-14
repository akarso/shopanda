package checkoutmethod_test

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	app "github.com/akarso/shopanda/internal/application/checkoutmethod"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/payment"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/infrastructure/stripepay"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type testPaymentProvider payment.PaymentMethod

func (p testPaymentProvider) Method() payment.PaymentMethod { return payment.PaymentMethod(p) }
func (testPaymentProvider) Initiate(context.Context, *payment.Payment, map[string]any) (payment.ProviderResult, error) {
	return payment.ProviderResult{}, nil
}

func TestPaymentAvailability(t *testing.T) {
	reg := payment.NewProviderRegistry()
	for _, code := range []payment.PaymentMethod{"stripe", "wire", "manual"} {
		if err := reg.Register(testPaymentProvider(code), method.Schema{DefaultEnabled: true, DefaultSortOrder: 20}); err != nil {
			t.Fatal(err)
		}
	}
	a := app.NewAvailability(registry(t), settingsRepo{rows: []method.Settings{
		{Code: "stripe", Enabled: ptr(false)},
		{Code: "manual", StoreID: "pl", AllowedCountries: ptr([]string{"PL"}), MinOrderTotal: ptr(int64(100)), MaxOrderTotal: ptr(int64(200))},
	}}, nil).WithPayments(reg)
	for _, tc := range []struct {
		name, country, currency string
		amount                  int64
		want                    []payment.PaymentMethod
	}{
		{"sort tie by code with disabled Stripe", "PL", "PLN", 100, []payment.PaymentMethod{"manual", "wire"}},
		{"max inclusive", "PL", "PLN", 200, []payment.PaymentMethod{"manual", "wire"}},
		{"below minimum", "PL", "PLN", 99, []payment.PaymentMethod{"wire"}},
		{"above maximum", "PL", "PLN", 201, []payment.PaymentMethod{"wire"}},
		{"other country", "DE", "PLN", 100, []payment.PaymentMethod{"wire"}},
		{"other currency", "PL", "EUR", 100, []payment.PaymentMethod{"wire"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			total := shared.MustNewMoney(tc.amount, tc.currency)
			options, err := a.Payment(context.Background(), app.Query{StoreID: "pl", StoreCurrency: "PLN", Country: tc.country, Currency: tc.currency, Total: &total})
			var got []payment.PaymentMethod
			for _, option := range options {
				got = append(got, option.Code)
			}
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("methods=%v want=%v err=%v", got, tc.want, err)
			}
		})
	}
	if _, found, err := a.PaymentSettings(context.Background(), app.Query{}, "unknown"); found || err != nil {
		t.Fatalf("unknown method: found=%v err=%v", found, err)
	}
}

func TestAvailabilityManualInstructions(t *testing.T) {
	reg := payment.NewProviderRegistry()
	if err := reg.Register(testPaymentProvider(payment.MethodManual), method.Schema{
		DefaultEnabled: true,
		Fields:         []method.FieldSpec{{Key: "instructions", Type: method.FieldTypeText, Scope: method.FieldScopeStore, Default: "global text"}},
	}); err != nil {
		t.Fatal(err)
	}
	a := app.NewAvailability(registry(t), settingsRepo{rows: []method.Settings{
		{Code: "manual", StoreID: "pl", Fields: map[string]any{"instructions": "Pay to PL\n\nKeep the receipt"}, AllowedCountries: ptr([]string{"DE"}), MinOrderTotal: ptr(int64(99999))},
	}}, nil).WithPayments(reg)

	got, err := a.ManualInstructions(context.Background(), "pl")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Pay to PL", "Keep the receipt"}; !slices.Equal(got, want) {
		t.Fatalf("store text = %#v", got)
	}
	got, err = a.ManualInstructions(context.Background(), "de")
	if err != nil || !slices.Equal(got, []string{"global text"}) {
		t.Fatalf("default scope = %#v err=%v", got, err)
	}

	broken := app.NewAvailability(registry(t), settingsRepo{err: context.Canceled}, nil).WithPayments(reg)
	if _, err := broken.ManualInstructions(context.Background(), "pl"); err == nil {
		t.Fatal("expected settings error")
	}
}

func TestManualInstructions(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"", nil},
		{" \r\n\r\n ", nil},
		{" first \r\nsecond\r\n  \r\n third \r\n", []string{"first\nsecond", "third"}},
	} {
		if got := app.ManualInstructions(map[string]any{"instructions": tc.input}); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %q want %q", tc.input, got, tc.want)
		}
	}
}

func TestPaymentAvailabilityFiltersStripeWithMismatchedKey(t *testing.T) {
	ctx := context.Background()
	reg := payment.NewProviderRegistry()
	stripe, err := stripepay.NewProvider("sk_live_fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(stripe, stripepay.Schema(true, "pk_live_fixture")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		key   string
		count int
	}{{"pk_test_fixture", 0}, {"", 0}, {"pk_live_fixture", 1}} {
		a := app.NewAvailability(registry(t), settingsRepo{rows: []method.Settings{
			{Code: "stripe", Fields: map[string]any{"publishable_key": tc.key}},
		}}, nil).WithPayments(reg)
		options, err := a.Payment(ctx, app.Query{})
		if err != nil || len(options) != tc.count {
			t.Fatalf("key %q: options=%+v error=%v", tc.key, options, err)
		}
	}
}

type stripeSettingsLookup struct {
	method.Repository
	rows []method.Settings
}

func (r *stripeSettingsLookup) ListForStore(context.Context, method.Kind, string) ([]method.Settings, error) {
	return r.rows, nil
}

func TestPaymentAvailabilityWarnsAgainAfterKeyRecovers(t *testing.T) {
	reg := payment.NewProviderRegistry()
	stripe, err := stripepay.NewProvider("sk_live_fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.Register(stripe, stripepay.Schema(true, "pk_test_fixture")); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	repo := &stripeSettingsLookup{}
	a := app.NewAvailability(registry(t), repo, nil).WithPayments(reg).WithLogger(logger.NewWithWriter(&logs, "warn"))
	valid := []method.Settings{{Code: "stripe", Revision: 1, Fields: map[string]any{"publishable_key": "pk_live_fixture"}}}
	for _, rows := range [][]method.Settings{nil, nil, valid, nil, nil} {
		repo.rows = rows
		if _, err := a.Payment(context.Background(), app.Query{}); err != nil {
			t.Fatal(err)
		}
	}
	if count := strings.Count(logs.String(), "checkout_method.publishable_key_unavailable"); count != 2 {
		t.Fatalf("got %d warnings, want one per mismatch: %s", count, logs.String())
	}
}
