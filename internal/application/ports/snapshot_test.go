package ports_test

import (
	"context"
	"testing"

	"github.com/akarso/shopanda/internal/application/ports"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/search"
	"github.com/akarso/shopanda/internal/infrastructure/manualpay"
	"github.com/akarso/shopanda/internal/infrastructure/stripepay"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type stubSearch struct{}

func (stubSearch) Name() string { return "stub" }
func (stubSearch) IndexProduct(context.Context, search.Product) error {
	return nil
}
func (stubSearch) RemoveProduct(context.Context, string) error { return nil }
func (stubSearch) IndexCategory(context.Context, search.Category) error {
	return nil
}
func (stubSearch) RemoveCategory(context.Context, string) error { return nil }
func (stubSearch) Search(context.Context, search.SearchQuery) (search.SearchResult, error) {
	return search.SearchResult{}, nil
}
func (stubSearch) Suggest(context.Context, search.SuggestQuery) ([]search.Suggestion, error) {
	return nil, nil
}

type stubTaxCalculator struct{}

func (stubTaxCalculator) Calculate(context.Context, *pricing.PricingContext) error {
	return nil
}

func TestBuildSnapshot_PluginTaxCalculator(t *testing.T) {
	app := &plugin.App{}
	app.RegisterTaxCalculator(stubTaxCalculator{})

	snap := ports.BuildSnapshot(app, testConfig())
	taxPort := indexPorts(snap.Ports)["tax"]
	if taxPort.Status != ports.StatusActive {
		t.Fatalf("tax status = %q, want active", taxPort.Status)
	}
	if taxPort.Source != "plugin" {
		t.Fatalf("tax source = %q", taxPort.Source)
	}
	if taxPort.Implementation != "ports_test.stubTaxCalculator" {
		t.Fatalf("tax implementation = %q", taxPort.Implementation)
	}
}

func testConfig() *config.Config {
	return &config.Config{
		Search: config.SearchConfig{Engine: "postgres"},
		Cache:  config.CacheConfig{Driver: "postgres"},
		Queue:  config.QueueConfig{Driver: "postgres"},
		Media:  config.MediaConfig{Storage: "local"},
	}
}

func TestBuildSnapshot_PlannedPorts(t *testing.T) {
	snap := ports.BuildSnapshot(&plugin.App{}, testConfig())
	byName := indexPorts(snap.Ports)

	addr := byName["address_validator"]
	if addr.Status != ports.StatusPlanned {
		t.Fatalf("address_validator status = %q, want planned", addr.Status)
	}
}

func TestBuildSnapshot_ShippingCoreDefault(t *testing.T) {
	snap := ports.BuildSnapshot(&plugin.App{}, testConfig())
	shippingPort := indexPorts(snap.Ports)["shipping_rate"]
	if shippingPort.Status != ports.StatusCoreDefault {
		t.Fatalf("shipping_rate status = %q, want core_default", shippingPort.Status)
	}
	if len(shippingPort.Providers) != 1 || shippingPort.Providers[0].Key != "flat_rate" {
		t.Fatalf("shipping providers = %+v", shippingPort.Providers)
	}
}

func TestBuildSnapshot_MailCoreDefault(t *testing.T) {
	cfg := testConfig()
	cfg.Mail.Driver = "smtp"
	snap := ports.BuildSnapshot(&plugin.App{}, cfg)
	mailPort := indexPorts(snap.Ports)["mail_sender"]
	if mailPort.Status != ports.StatusCoreDefault {
		t.Fatalf("mail_sender status = %q, want core_default", mailPort.Status)
	}
	if mailPort.Implementation != "smtp.Mailer" {
		t.Fatalf("mail implementation = %q", mailPort.Implementation)
	}
}

func TestBuildSnapshot_TaxCoreDefault(t *testing.T) {
	snap := ports.BuildSnapshot(&plugin.App{}, testConfig())
	taxPort := indexPorts(snap.Ports)["tax"]
	if taxPort.Status != ports.StatusCoreDefault {
		t.Fatalf("tax status = %q, want core_default", taxPort.Status)
	}
	if taxPort.Implementation != "pricing.RateTableCalculator" {
		t.Fatalf("tax implementation = %q", taxPort.Implementation)
	}
	if taxPort.RegisterAPI != "RegisterTaxCalculator" {
		t.Fatalf("tax register API = %q", taxPort.RegisterAPI)
	}
}

func TestBuildSnapshot_CoreDefaults(t *testing.T) {
	snap := ports.BuildSnapshot(&plugin.App{}, testConfig())
	byName := indexPorts(snap.Ports)

	search := byName["search"]
	if search.Status != ports.StatusCoreDefault {
		t.Fatalf("search status = %q, want core_default", search.Status)
	}
	if search.Driver != "postgres" {
		t.Fatalf("search driver = %q", search.Driver)
	}
	if search.Implementation != "postgres.SearchEngine" {
		t.Fatalf("search implementation = %q", search.Implementation)
	}

	media := byName["media"]
	if media.Implementation != "localfs.Storage" {
		t.Fatalf("media implementation = %q", media.Implementation)
	}

	paymentPort := byName["payment"]
	if paymentPort.Status != ports.StatusCoreDefault {
		t.Fatalf("payment status = %q", paymentPort.Status)
	}
	if len(paymentPort.Providers) != 1 || paymentPort.Providers[0].Key != "manual" {
		t.Fatalf("payment providers = %+v", paymentPort.Providers)
	}
}

func TestBuildSnapshot_PluginSearchProvider(t *testing.T) {
	app := &plugin.App{}
	app.RegisterSearchProvider(stubSearch{})

	cfg := testConfig()
	cfg.Search.Engine = "meilisearch"
	snap := ports.BuildSnapshot(app, cfg)

	search := indexPorts(snap.Ports)["search"]
	if search.Status != ports.StatusActive {
		t.Fatalf("search status = %q, want active", search.Status)
	}
	if search.Source != "plugin" {
		t.Fatalf("search source = %q", search.Source)
	}
	if search.Implementation != "ports_test.stubSearch" {
		t.Fatalf("search implementation = %q", search.Implementation)
	}
}

func TestBuildSnapshot_PaymentRegistry(t *testing.T) {
	app := &plugin.App{}
	if err := app.RegisterPaymentMethod(manualpay.NewProvider(), manualpay.Schema()); err != nil {
		t.Fatal(err)
	}
	stripe, err := stripepay.NewProvider("sk_test_example")
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RegisterPaymentMethod(stripe, stripepay.Schema(false, "")); err != nil {
		t.Fatal(err)
	}
	providers := indexPorts(ports.BuildSnapshot(app, testConfig()).Ports)["payment"].Providers
	if len(providers) != 2 || providers[0].Source != "core" || !providers[0].Enabled || providers[1].Key != "stripe" || providers[1].Enabled {
		t.Fatalf("unexpected checkout capabilities: %+v", providers)
	}
}

func TestBuildSnapshot_UnconfiguredRedisCache(t *testing.T) {
	cfg := testConfig()
	cfg.Cache.Driver = "redis"
	snap := ports.BuildSnapshot(&plugin.App{}, cfg)

	cache := indexPorts(snap.Ports)["cache"]
	if cache.Status != ports.StatusUnconfigured {
		t.Fatalf("cache status = %q, want unconfigured", cache.Status)
	}
	if cache.Driver != "redis" {
		t.Fatalf("cache driver = %q", cache.Driver)
	}
}

func TestBuildSnapshot_NilApp(t *testing.T) {
	snap := ports.BuildSnapshot(nil, testConfig())
	if len(snap.Ports) == 0 {
		t.Fatal("expected ports from catalog")
	}
	search := indexPorts(snap.Ports)["search"]
	if search.Status != ports.StatusCoreDefault {
		t.Fatalf("search status = %q with nil app", search.Status)
	}
}

func TestCatalog_IncludesShippedPorts(t *testing.T) {
	names := make(map[string]struct{})
	for _, entry := range ports.Catalog() {
		names[entry.Name] = struct{}{}
	}
	for _, want := range []string{"search", "cache", "queue", "payment", "media", "tax"} {
		if _, ok := names[want]; !ok {
			t.Fatalf("catalog missing %q", want)
		}
	}
}

func indexPorts(portsList []ports.ActivePort) map[string]ports.ActivePort {
	out := make(map[string]ports.ActivePort, len(portsList))
	for _, p := range portsList {
		out[p.Name] = p
	}
	return out
}
