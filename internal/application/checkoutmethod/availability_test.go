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
