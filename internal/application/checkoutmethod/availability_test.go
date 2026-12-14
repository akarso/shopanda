package checkoutmethod_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	app "github.com/akarso/shopanda/internal/application/checkoutmethod"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/domain/shipping"
	"github.com/akarso/shopanda/internal/domain/store"
	"github.com/akarso/shopanda/internal/infrastructure/flatrate"
	"github.com/akarso/shopanda/internal/infrastructure/freeshipping"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type settingsRepo struct {
	method.Repository
	rows []method.Settings
	err  error
}

func (r settingsRepo) ListForStore(context.Context, method.Kind, string) ([]method.Settings, error) {
	return r.rows, r.err
}

type zones struct{ err error }

func (r zones) ListZones(context.Context) ([]shipping.Zone, error) {
	return []shipping.Zone{{Active: true, Countries: []string{"PL", "DE", "GB"}}, {Countries: []string{"US"}}}, r.err
}

type provider shipping.ShippingMethod

func (p provider) Method() shipping.ShippingMethod { return shipping.ShippingMethod(p) }
func (provider) CalculateRate(context.Context, shipping.QuoteRequest) (shipping.ShippingRate, error) {
	return shipping.ShippingRate{}, nil
}

func ptr[T any](v T) *T { return &v }

func registry(t *testing.T, other ...shipping.ShippingMethod) *shipping.ProviderRegistry {
	t.Helper()
	r := shipping.NewProviderRegistry()
	if err := r.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	for _, code := range other {
		if err := r.Register(provider(code), method.Schema{DefaultEnabled: true, DefaultTitle: string(code), DefaultSortOrder: 10}); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestShipping_NoRowsUsesFlatRateDefault(t *testing.T) {
	ctx := context.Background()
	options, err := app.NewAvailability(registry(t), settingsRepo{}, zones{}).Shipping(ctx, app.Query{Country: "PL", Currency: "PLN"})
	if err != nil || len(options) != 1 || options[0].Code != shipping.MethodFlatRate {
		t.Fatalf("options=%+v, error=%v", options, err)
	}
	quote, err := options[0].Quote(ctx, shipping.QuoteRequest{CartID: "cart", Currency: "PLN", ItemCount: 1})
	if err != nil || quote.Cost.Amount() != 500 || quote.Label != "Flat Rate Shipping" {
		t.Fatalf("quote=%+v, error=%v", quote, err)
	}
}

func TestShipping_UsesStoreOverridesAndSortsByOrderThenCode(t *testing.T) {
	reg := registry(t, "dpd", "inpost", "fedex")
	rows := []method.Settings{
		{Code: "flat_rate", Enabled: ptr(false)},
		{Code: "flat_rate", StoreID: "pl", Enabled: ptr(true), Title: ptr("Kurier"), SortOrder: ptr(1), Fields: map[string]any{"amount": int64(1500)}},
		{Code: "flat_rate", StoreID: "de", Enabled: ptr(false), Title: ptr("Never shown")},
		{Code: "inpost", Enabled: ptr(false)},
		{Code: "removed", Enabled: ptr(true), SortOrder: ptr(0)},
	}
	a := app.NewAvailability(reg, settingsRepo{rows: rows}, zones{})
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	options, err := a.Shipping(ctx, app.QueryFromContext(ctx, "PL", "PLN", nil))
	if err != nil {
		t.Fatal(err)
	}
	var codes []shipping.ShippingMethod
	for _, option := range options {
		codes = append(codes, option.Code)
	}
	if !reflect.DeepEqual(codes, []shipping.ShippingMethod{"flat_rate", "dpd", "fedex"}) || options[0].Title != "Kurier" || options[0].Fields["amount"] != int64(1500) {
		t.Fatalf("unexpected store options: %+v", options)
	}
	global, err := a.Shipping(context.Background(), app.Query{Country: "PL"})
	if err != nil || len(global) != 2 || global[0].Code != "dpd" {
		t.Fatalf("unexpected global options: %+v, %v", global, err)
	}
}

func TestShipping_CountryRules(t *testing.T) {
	reg := registry(t)
	global := method.Settings{Code: "flat_rate", AllowedCountries: ptr([]string{"PL"})}
	all := method.Settings{Code: "flat_rate", StoreID: "pl", AllowedCountries: ptr([]string{})}
	a := app.NewAvailability(reg, settingsRepo{rows: []method.Settings{global, all}}, zones{})
	for _, tc := range []struct {
		name, country, storeID string
		available              bool
	}{
		{"trim and uppercase", " pl ", "", true},
		{"restricted", "DE", "", false},
		{"explicit all active zones", " uk ", "pl", true},
		{"inactive zone", "US", "pl", false},
		{"unknown country not filtered", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := a.Shipping(context.Background(), app.Query{Country: tc.country, StoreID: tc.storeID})
			if err != nil || (len(got) > 0) != tc.available {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
	if _, err := a.Shipping(context.Background(), app.Query{Country: "POL"}); !apperror.Is(err, apperror.CodeValidation) {
		t.Fatalf("expected invalid country error, got %v", err)
	}
}

func TestShipping_StoreTotalLimits(t *testing.T) {
	settings := method.Settings{Code: "flat_rate", StoreID: "pl", MinOrderTotal: ptr(int64(10000)), MaxOrderTotal: ptr(int64(15000))}
	a := app.NewAvailability(registry(t), settingsRepo{rows: []method.Settings{settings}}, nil)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	for _, tc := range []struct {
		amount    int64
		currency  string
		available bool
	}{
		{9999, "PLN", false}, {10000, "PLN", true}, {15000, "PLN", true}, {15001, "PLN", false}, {10000, "EUR", false},
	} {
		total := shared.MustNewMoney(tc.amount, tc.currency)
		got, err := a.Shipping(ctx, app.QueryFromContext(ctx, "", tc.currency, &total))
		if err != nil || (len(got) > 0) != tc.available {
			t.Errorf("%v: got %+v, %v", total, got, err)
		}
	}
	got, err := a.Shipping(ctx, app.QueryFromContext(ctx, "", "PLN", nil))
	if err != nil || len(got) != 1 {
		t.Fatalf("unknown subtotal must defer limit checks: %+v, %v", got, err)
	}
}

func TestShipping_PropagatesSettingsAndZoneErrors(t *testing.T) {
	failure := errors.New("data unavailable")
	for _, a := range []*app.Availability{
		app.NewAvailability(registry(t), settingsRepo{err: failure}, zones{}),
		app.NewAvailability(registry(t), settingsRepo{}, zones{err: failure}),
	} {
		if _, err := a.Shipping(context.Background(), app.Query{Country: "PL"}); !errors.Is(err, failure) {
			t.Fatalf("expected repository failure, got %v", err)
		}
	}
}

func TestShipping_MoneyOverridesRequireStoreCurrency(t *testing.T) {
	reg := registry(t)
	global := method.Settings{Code: "flat_rate", Title: ptr("Courier"), Fields: map[string]any{"amount": int64(1800)}}
	scoped := method.Settings{Code: "flat_rate", StoreID: "pl", Fields: map[string]any{"amount": int64(1500)}}
	a := app.NewAvailability(reg, settingsRepo{rows: []method.Settings{global, scoped}}, nil)
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	for _, tc := range []struct {
		ctx      context.Context
		currency string
		amount   int64
	}{
		{ctx, "PLN", 1500}, {ctx, "EUR", 500}, {context.Background(), "EUR", 500},
	} {
		q := app.QueryFromContext(tc.ctx, "PL", tc.currency, nil)
		options, err := a.Shipping(tc.ctx, q)
		if err != nil || len(options) != 1 || options[0].Fields["amount"] != tc.amount || options[0].Title != "Courier" {
			t.Fatalf("%s: wrong options: %+v, %v", tc.currency, options, err)
		}
	}
	if global.Fields["amount"] != int64(1800) || scoped.Fields["amount"] != int64(1500) {
		t.Fatal("filter modified stored settings")
	}
}

type countingZones struct{ calls int }

func (r *countingZones) ListZones(context.Context) ([]shipping.Zone, error) {
	r.calls++
	return []shipping.Zone{{Active: true, Countries: []string{"PL"}}}, nil
}

func TestShipping_UsesOneZoneReadPerRequest(t *testing.T) {
	zones := &countingZones{}
	ctx := app.WithZoneSnapshot(context.Background())
	if _, err := app.LoadZones(ctx, zones); err != nil {
		t.Fatal(err)
	}
	a := app.NewAvailability(registry(t), nil, zones)
	if _, err := a.Shipping(ctx, app.Query{Country: "PL"}); err != nil {
		t.Fatal(err)
	}
	if zones.calls != 1 {
		t.Fatalf("zone reads=%d, want one", zones.calls)
	}
}

func TestShipping_ReportsIgnoredGlobalMoneyOncePerRevision(t *testing.T) {
	var logs bytes.Buffer
	rows := []method.Settings{
		{Code: "flat_rate", Fields: map[string]any{"amount": int64(1500)}, Revision: 1},
		{Code: "flat_rate", StoreID: "pl", Fields: map[string]any{"amount": int64(1200)}},
	}
	availability := app.NewAvailability(registry(t), settingsRepo{rows: rows}, nil).WithLogger(logger.NewWithWriter(&logs, "warn"))
	for _, revision := range []int64{1, 1, 2, 2} {
		rows[0].Revision = revision
		storeOptions, err := availability.Shipping(context.Background(), app.Query{StoreID: "pl", StoreCurrency: "PLN", Currency: "PLN"})
		if err != nil || len(storeOptions) != 1 || storeOptions[0].Fields["amount"] != int64(1200) {
			t.Fatalf("valid store amount did not win: %+v, %v", storeOptions, err)
		}
		options, err := availability.Shipping(context.Background(), app.Query{Currency: "PLN"})
		if err != nil || len(options) != 1 || options[0].Fields["amount"] != int64(500) {
			t.Fatalf("global amount applied: %+v, %v", options, err)
		}
	}
	if got := strings.Count(logs.String(), "checkout_method.global_money_ignored"); got != 2 {
		t.Fatalf("got %d warnings: %s", got, logs.String())
	}
}

type captureProvider struct{ got *shipping.QuoteRequest }

func (captureProvider) Method() shipping.ShippingMethod { return "capture" }
func (c captureProvider) CalculateRate(_ context.Context, req shipping.QuoteRequest) (shipping.ShippingRate, error) {
	*c.got = req
	zero, _ := shared.NewMoney(0, req.Currency)
	return shipping.ShippingRate{Cost: zero}, nil
}

// Every caller (checkout, preview, rate endpoint) goes through Quote, so the
// destination and subtotal reach the provider the same way everywhere.
func TestQuote_FillsCountryAndSubtotalFromQuery(t *testing.T) {
	var got shipping.QuoteRequest
	reg := shipping.NewProviderRegistry()
	if err := reg.Register(captureProvider{&got}, method.Schema{DefaultEnabled: true, DefaultTitle: "c"}); err != nil {
		t.Fatal(err)
	}
	a := app.NewAvailability(reg, settingsRepo{}, zones{})
	total, _ := shared.NewMoney(9900, "PLN")
	opt := app.ShippingOption{Code: "capture", Provider: captureProvider{&got}}

	if _, err := a.Quote(context.Background(), app.Query{Country: " pl ", Currency: "PLN", Total: &total}, opt, shipping.QuoteRequest{Currency: "PLN"}); err != nil {
		t.Fatal(err)
	}
	if got.Country != "PL" || got.SubtotalMinor != 9900 || !got.SubtotalKnown {
		t.Fatalf("got %+v", got)
	}
	// No total (rate preview) or another currency: subtotal stays unknown (0).
	got = shipping.QuoteRequest{}
	_, _ = a.Quote(context.Background(), app.Query{Country: "DE", Currency: "PLN"}, opt, shipping.QuoteRequest{Currency: "PLN"})
	if got.Country != "DE" || got.SubtotalMinor != 0 || got.SubtotalKnown {
		t.Fatalf("no total: %+v", got)
	}
	_, _ = a.Quote(context.Background(), app.Query{Currency: "EUR", Total: &total}, opt, shipping.QuoteRequest{Currency: "EUR"})
	if got.SubtotalMinor != 0 || got.SubtotalKnown || got.Country != "" {
		t.Fatalf("currency mismatch must not leak subtotal: %+v", got)
	}
	// A real zero total is known; a caller-set country cannot bypass normalisation.
	zero, _ := shared.NewMoney(0, "PLN")
	_, _ = a.Quote(context.Background(), app.Query{Country: "pl1", Currency: "PLN", Total: &zero}, opt, shipping.QuoteRequest{Currency: "PLN", Country: "xx"})
	if !got.SubtotalKnown || got.SubtotalMinor != 0 || got.Country != "" {
		t.Fatalf("zero total: %+v", got)
	}
}

// Free shipping is "free above X" through the common min_order_total, and is off by
// default.
func TestShipping_FreeShippingAboveMinimum(t *testing.T) {
	r := registry(t)
	if err := r.Register(freeshipping.NewProvider(), freeshipping.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	codes := func(rows []method.Settings, amount int64) []string {
		a := app.NewAvailability(r, settingsRepo{rows: rows}, nil)
		total := shared.MustNewMoney(amount, "PLN")
		got, err := a.Shipping(ctx, app.QueryFromContext(ctx, "", "PLN", &total))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, o := range got {
			out = append(out, string(o.Code))
		}
		return out
	}
	if got := codes(nil, 50000); !reflect.DeepEqual(got, []string{"flat_rate"}) {
		t.Fatalf("free shipping must be off by default, got %v", got)
	}
	on := []method.Settings{{Code: "free_shipping", StoreID: "pl", Enabled: ptr(true), MinOrderTotal: ptr(int64(20000))}}
	if got := codes(on, 19999); !reflect.DeepEqual(got, []string{"flat_rate"}) {
		t.Fatalf("below the minimum: %v", got)
	}
	if got := codes(on, 20000); !reflect.DeepEqual(got, []string{"flat_rate", "free_shipping"}) {
		t.Fatalf("at the minimum: %v", got)
	}
}

func freeShippingRegistry(t *testing.T) *shipping.ProviderRegistry {
	t.Helper()
	r := registry(t)
	if err := r.Register(freeshipping.NewProvider(), freeshipping.Schema()); err != nil {
		t.Fatal(err)
	}
	return r
}

// Free shipping honours the common country and maximum rules like any method.
func TestShipping_FreeShippingCountryAndMaximum(t *testing.T) {
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	rows := []method.Settings{{Code: "free_shipping", StoreID: "pl", Enabled: ptr(true), AllowedCountries: ptr([]string{"PL"}), MaxOrderTotal: ptr(int64(30000))}}
	a := app.NewAvailability(freeShippingRegistry(t), settingsRepo{rows: rows}, zones{})
	has := func(country string, amount int64) bool {
		total := shared.MustNewMoney(amount, "PLN")
		q := app.QueryFromContext(ctx, country, "PLN", &total)
		got, err := a.Shipping(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range got {
			if o.Code == shipping.MethodFreeShipping {
				return true
			}
		}
		return false
	}
	if !has("PL", 30000) || has("PL", 30001) || has("DE", 100) {
		t.Fatal("free shipping must follow allowed countries and the maximum total")
	}
}

// With flat rate off and only free shipping on (minimum 200), a checkout that names no
// method fails below the minimum and gets free shipping at it: the schema default
// never makes free shipping the fallback.
func TestSelectShipping_OnlyFreeShippingEnabledFailsBelowMinimum(t *testing.T) {
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	rows := []method.Settings{
		{Code: "flat_rate", StoreID: "pl", Enabled: ptr(false)},
		{Code: "free_shipping", StoreID: "pl", Enabled: ptr(true), MinOrderTotal: ptr(int64(20000))},
	}
	a := app.NewAvailability(freeShippingRegistry(t), settingsRepo{rows: rows}, nil)
	choose := func(amount int64) (shipping.ShippingMethod, error) {
		total := shared.MustNewMoney(amount, "PLN")
		q := app.QueryFromContext(ctx, "", "PLN", &total)
		o, _, err := a.SelectShipping(ctx, q, "", shipping.QuoteRequest{CartID: "c", Currency: "PLN", ItemCount: 1})
		return o.Code, err
	}
	if _, err := choose(19999); !app.IsShippingSelectionError(err) {
		t.Fatalf("below the minimum: %v", err)
	}
	if code, err := choose(20000); err != nil || code != shipping.MethodFreeShipping {
		t.Fatalf("at the minimum: %q %v", code, err)
	}
}

// A quote that fails (here: per_item with no unit count) is dropped from the listing but
// not silently: a warning names the method, so "the option vanished" can be traced.
func TestQuote_FailureIsLoggedWithTheMethodCode(t *testing.T) {
	var logs bytes.Buffer
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	rows := []method.Settings{{Code: "flat_rate", StoreID: "pl", Fields: map[string]any{"amount": int64(100), "price_type": "per_item"}}}
	a := app.NewAvailability(registry(t), settingsRepo{rows: rows}, nil).WithLogger(logger.NewWithWriter(&logs, "warn"))
	q := app.QueryFromContext(ctx, "", "PLN", nil)
	options, err := a.Shipping(ctx, q)
	if err != nil || len(options) != 1 {
		t.Fatalf("options = %+v, %v", options, err)
	}
	if _, err := a.Quote(ctx, q, options[0], shipping.QuoteRequest{CartID: "c", Currency: "PLN"}); err == nil {
		t.Fatal("expected the quote to fail without an item count")
	}
	if out := logs.String(); !strings.Contains(out, "checkout_method.quote_failed") || !strings.Contains(out, "flat_rate") {
		t.Fatalf("log = %q", out)
	}
}

// noRateProvider is a method that never applies to the cart (PR-2011).
type noRateProvider struct{}

func (noRateProvider) Method() shipping.ShippingMethod { return shipping.MethodWeightBased }
func (noRateProvider) CalculateRate(context.Context, shipping.QuoteRequest) (shipping.ShippingRate, error) {
	return shipping.ShippingRate{}, shipping.ErrNoRate
}

func noRateOnlyRegistry(t *testing.T) *shipping.ProviderRegistry {
	t.Helper()
	r := shipping.NewProviderRegistry()
	if err := r.Register(flatrate.NewProvider(), flatrate.Schema(true)); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(noRateProvider{}, method.Schema{DefaultEnabled: true, DefaultTitle: "By weight", DefaultSortOrder: 30}); err != nil {
		t.Fatal(err)
	}
	return r
}

// A method without a rate for this cart is not offered, and it is not a warning.
func TestQuote_NoRateIsSilent(t *testing.T) {
	var logs bytes.Buffer
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	a := app.NewAvailability(noRateOnlyRegistry(t), settingsRepo{}, nil).WithLogger(logger.NewWithWriter(&logs, "warn"))
	q := app.QueryFromContext(ctx, "", "PLN", nil)
	options, err := a.Shipping(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range options {
		if o.Code != shipping.MethodWeightBased {
			continue
		}
		if _, err := a.Quote(ctx, q, o, shipping.QuoteRequest{CartID: "c", Currency: "PLN", ItemCount: 1}); !errors.Is(err, shipping.ErrNoRate) {
			t.Fatalf("err = %v, want ErrNoRate", err)
		}
	}
	if strings.Contains(logs.String(), "quote_failed") {
		t.Fatalf("ErrNoRate must not be logged as a failure: %q", logs.String())
	}
}

// With only a method that has no rate enabled, checkout gets a shopper-facing 422,
// not a system error; naming it explicitly is the same.
func TestSelectShipping_OnlyNoRateMethodIsSelectionError(t *testing.T) {
	ctx := store.WithStore(context.Background(), &store.Store{ID: "pl", Currency: "PLN"})
	rows := []method.Settings{{Code: "flat_rate", StoreID: "pl", Enabled: ptr(false)}}
	a := app.NewAvailability(noRateOnlyRegistry(t), settingsRepo{rows: rows}, nil)
	q := app.QueryFromContext(ctx, "", "PLN", nil)
	req := shipping.QuoteRequest{CartID: "c", Currency: "PLN", ItemCount: 1}
	for _, requested := range []string{"", "weight_based"} {
		if _, _, err := a.SelectShipping(ctx, q, requested, req); !app.IsShippingSelectionError(err) {
			t.Fatalf("requested %q: err = %v, want selection error", requested, err)
		}
	}
}
