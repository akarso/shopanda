package pluginsdk

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/akarso/shopanda/pkg/extapi"
)

// Logger is the structured logging surface available to plugins via Host.
type Logger interface {
	Info(event string, ctx map[string]interface{})
	Warn(event string, ctx map[string]interface{})
	Error(event string, err error, ctx map[string]interface{})
}

// HookAPI registers hook handlers without importing internal/application/hooks.
type HookAPI interface {
	Register(hook extapi.HookPoint, priority int, handler extapi.HookHandler) error
}

// Host is the public Init surface for product plugins (Track E).
// Implementations live in core; plugins depend only on pkg/pluginsdk + pkg/extapi.
type Host interface {
	Context() context.Context
	Logger() Logger

	RegisterPricingStep(step any, position ...string)
	RegisterCheckoutStep(step any, position ...string)
	RegisterCompositionStep(pipeline string, step any)

	// RegisterTaxCalculator replaces the core tax calculation port.
	RegisterTaxCalculator(calc extapi.TaxCalculator)
	// RegisterTaxIdentifierType adds a tax/company ID type to the in-process
	// catalog (PR-1201). Duplicate codes fail closed.
	RegisterTaxIdentifierType(t extapi.TaxIdentifierType) error
	// RegisterShippingMethod adds a shipping method with its admin-editable settings
	// (Phase 20). The code must match [a-z][a-z0-9_]{1,31} and be unused, including by
	// core methods. Register during Init and return the error. quote runs for each
	// checkout quote; see extapi.ShippingQuoteFunc.
	RegisterShippingMethod(code string, schema extapi.MethodSchema, quote extapi.ShippingQuoteFunc) error
	// RegisterPaymentMethod adds a payment method with its admin-editable settings.
	// Same code rules as RegisterShippingMethod. initiate starts a payment; the result
	// approves, stays pending or declines (see extapi.PaymentResult).
	RegisterPaymentMethod(code string, schema extapi.MethodSchema, initiate extapi.PaymentInitiateFunc) error
	// RegisterMailSender replaces the core mail delivery port.
	RegisterMailSender(sender extapi.MailSender)

	RegisterPublicRoute(pattern string, handler http.Handler, opts ...PublicRouteOption) error
	RegisterAdminRoute(pattern string, permission string, handler http.Handler) error
	RegisterPermission(permission string, roles ...string) error

	// RegisterConfig registers admin-editable settings for this plugin.
	RegisterConfig(def extapi.ConfigDefinition) error

	// Slots returns storefront slot renderer registration scoped to registrant.
	Slots(registrant string) SlotsAPI

	Hooks(registrant string) HookAPI

	// RegisterField registers an extension field owned by the current Init plugin
	// when called during Init (loader assigns owner); use ExtensionsFor semantics
	// via RegisterFieldFor when registering outside Init.
	RegisterField(def extapi.FieldDef) error
	RegisterFieldFor(owner string, def extapi.FieldDef) error

	// PluginWriteContext marks ctx as a trusted write for pluginName + field codes.
	// Prefer this in recovered paths (async handlers). Trust is stripped at bus
	// Publish, pricing Pipeline.Execute, checkout Workflow.Execute, jobs Worker,
	// and for cart hooks/pricing (retained only for extension upsert).
	PluginWriteContext(ctx context.Context, pluginName string, fieldCodes ...string) (context.Context, error)
	// WithPluginWrite is PluginWriteContext that panics on error (Init / sync On).
	WithPluginWrite(ctx context.Context, pluginName string, fieldCodes ...string) context.Context

	// Require records that this plugin depends on a composition-root capability.
	// The root must bind matching ports before AssertNeedsMet succeeds.
	Require(cap Capability)

	Cart() (CartPort, bool)
	Catalog() (CatalogPort, bool)
	// CatalogSeed returns the catalog seed/write port when CapCatalogSeed is
	// declared and bound. Distinct from read-only Catalog().
	CatalogSeed() (CatalogSeedPort, bool)
	Orders() (OrderPort, bool)
	Customers() (CustomerPort, bool)
	// Jobs returns the jobs read/requeue port when CapJobs is declared and
	// bound (Postgres Reader+Queue). Broker queues leave CapJobs unbound.
	Jobs() (JobsPort, bool)
	// Payments returns the port to settle payments of the payment methods this plugin
	// registered, when CapPayments is declared and bound. Serve binds it; worker and
	// plugin CLIs do not (Host.Payments is then (nil, false)).
	Payments() (PaymentsPort, bool)
	// Media returns the bound media storage port when CapMedia is declared
	// and BindMediaStorage has run (serve/worker/scheduler/…).
	Media() (MediaPort, bool)

	// IntegrationOrderStatusUpdater, IntegrationShipmentStatusUpdater, and
	// IntegrationStockSyncer return the composition-root-bound integration
	// write ports for inbound/outbound integration plugins (nil when unbound).
	IntegrationOrderStatusUpdater() extapi.IntegrationOrderStatusUpdater
	IntegrationShipmentStatusUpdater() extapi.IntegrationShipmentStatusUpdater
	IntegrationStockSyncer() extapi.IntegrationStockSyncer

	// ConfigValue reads a dot-notation config value (e.g. "plugins.acme.enabled")
	// from this app's loaded config, or "" when unset. ConfigBool/Int/Int64
	// parse the same value, returning the zero value on a missing/invalid entry.
	// Scoped hosts (AsHostFor / Adapt) only see plugins.<slug>.*; use
	// PlatformConfig for allowlisted core driver switches (e.g. queue.driver).
	ConfigValue(key string) string
	ConfigBool(key string) bool
	ConfigInt(key string) int
	ConfigInt64(key string) int64

	// PlatformConfig reads an allowlisted non-secret core setting (e.g.
	// "queue.driver", "search.engine"). Unknown or non-allowlisted keys
	// return "". Does not open plugins.<other>.* or secrets (database.*,
	// broker URLs). See config.PlatformConfigAllowlist.
	PlatformConfig(key string) string

	// BootstrapDB returns the composition-root database handle, if configured
	// (e.g. for a Migrator plugin's integration-test helpers).
	BootstrapDB() (*sql.DB, bool)

	// OnQueueBound registers a wrap applied after queue resolve and before
	// BindQueue (claim fence). wrap receives and must return the queue
	// instance (jobs.Queue). Nil wrap is ignored.
	OnQueueBound(wrap func(queue any) any)
	// OnRequeued registers a callback run under the reclaim lock before
	// status flips to pending (attempt is the claim being released).
	// Non-nil error or panic aborts Requeue — including WithRequeueTerminal.
	// Not called for Admin.Retry (attempts reset, no fence TX).
	OnRequeued(fn func(ctx context.Context, jobID string, attempt int) error)
}

// SlotsAPI registers storefront slot renderers without importing
// internal/application/slots.
type SlotsAPI interface {
	RegisterRenderer(anchor extapi.SlotAnchor, placement extapi.Placement, priority int, renderer extapi.SlotRenderer) error
}

// Plugin is the public plugin contract: Init receives Host, not *internal plugin.App.
type Plugin interface {
	Name() string
	Init(Host) error
}
