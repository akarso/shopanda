# Developer Extension Guide

This guide is for engineers extending Shopanda itself.

It documents the extension points that exist in the current codebase, including where the platform is already plugin-friendly and where extension is still a code-level integration task.

**Building a separate product site** (own git remote, track Shopanda as `upstream`, optional CI)? Start with [PRODUCT_SITES.md](PRODUCT_SITES.md) and `bash scripts/product-init.sh --slug …`. This guide remains the deep tutorial for extension points inside a Shopanda tree.

For deployment and operational setup, see [Deployment Guide](DEPLOYMENT.md). For merchant-facing operations, see [Merchant Guide](MERCHANT.md).

Deciding *which* extension mechanism fits your task (events vs hooks vs pricing pipeline vs checkout workflow vs composition steps, plus the full registry catalog)? Start with [Extension Points](EXTENSION_POINTS.md) — this guide is the tutorial walkthrough once you've picked one.

## Table of Contents

- [Architecture Overview](#architecture-overview)
- [Three-Tier Extension Model](#three-tier-extension-model)
- [Enable Core Plugins](#enable-core-plugins)
- [Building a product site](PRODUCT_SITES.md)
- [Create an External Plugin](#create-an-external-plugin)
- [Add a Payment Provider](#add-a-payment-provider)
- [Add a Shipping Provider](#add-a-shipping-provider)
- [Add a Storage Backend](#add-a-storage-backend)
- [Add Custom Pipeline Steps](#add-custom-pipeline-steps)
- [Add Custom Event Listeners](#add-custom-event-listeners)
- [Extension Points](EXTENSION_POINTS.md)
- [Multi-Plugin Composition](PLUGIN_COMPOSITION.md)
- [Theme Slots & Inheritance](THEME_SLOTS.md)
- [Add Custom CLI Commands](#add-custom-cli-commands)
- [Use the API Reference](#use-the-api-reference)
- [Headless storefront](#headless-storefront)
- [Jobs admin API](#jobs-admin-api)
- [Cache admin API](#cache-admin-api)
- [Full-page cache](#full-page-cache)
- [Admin UI styling](#admin-ui-styling)
- [Integrator Platform](INTEGRATOR_PLATFORM.md)
- [Roadmap and Future Work](#roadmap-and-future-work)
- [Continuous Integration](#continuous-integration)
- [Supply chain (Dependabot + govulncheck)](#supply-chain-dependabot--govulncheck)
- [Practical Advice](#practical-advice)

## Architecture Overview

Shopanda follows a hexagonal structure.

```text
interfaces -> application -> domain
               |
               v
         infrastructure
```

Use that dependency direction when you add new behavior:

- `domain` defines core models, policies, and ports
- `application` orchestrates use cases and workflows
- `infrastructure` implements ports such as storage, payment, search, and mail
- `interfaces` adapts HTTP, admin, storefront, and other external entrypoints

When extending the system:

- add interfaces at boundaries, not everywhere
- keep business rules out of HTTP handlers and storage adapters
- prefer composition, events, pipelines, and workflows over direct core overrides

## Three-Tier Extension Model

Shopanda has three extension tiers. All use the same `plugin.Plugin` interface; the difference is packaging and enablement.

| Tier | What it is | Where it lives | How it is enabled |
| --- | --- | --- | --- |
| **Core** | Always-on commerce engine and default Postgres adapters | `internal/domain`, `internal/application`, `internal/infrastructure/postgres` | No config switch — runs on every deployment |
| **Core plugin** | Optional backends shipped in this repository | `plugins/core/*` | Driver switches in config (`search.engine`, `cache.driver`, `queue.driver`, `storage.driver`, `payment.stripe.enabled`) |
| **External plugin** | Author-owned behavior extensions | Your module or `plugins/example/` | Compile-time registration: products → `cmd/api/register_products.go`; upstream demos → `register_plugins.go` |

```text
Core (always on)
  └── Core plugins (config-gated, plugins/core/)
        └── External plugins (compile-time register)
```

**Core plugins** replace infrastructure ports (search engine, cache store, job queue, media storage, payment providers). Only one backend is active per resource slot — for example, `queue.driver` is `postgres`, `redis`, `rabbitmq`, `kafka`, or `sqs`, never more than one.

**External plugins** extend behavior through well-defined hooks: pricing, checkout, and composition pipeline steps; sync/async event listeners; admin permissions. They should not reimplement infrastructure adapters — use a core plugin or contribute one under `plugins/core/`.

**What still requires compile-time wiring:**

- Registering any plugin (core from `plugins/core/register.go`; upstream demos from `register_plugins.go`; product plugins from `register_products.go`)
- Adding payment/shipping providers that are not yet packaged as core plugins
- Adding HTTP webhook routes for new payment providers
- Adding CLI subcommands — core commands in `cmd/api/main.go`; plugin commands via `RegisterCommand` in `Init`

**Deferred (not implemented):** dynamic `.so` loading, plugin marketplace, hot reload. See [PLUGINS.md](../../PLUGINS.md#deferred-capabilities).

Plugin-defined settings can be registered via `RegisterConfig` and edited on the admin Integrations page (`group=plugins` API). Plugin enable/disable remains compile-time + config file.

See also: [PLUGINS.md](../../PLUGINS.md) · [plugins/example/README.md](../../plugins/example/README.md)

## Enable Core Plugins

Core plugins register through `plugins/core/register.go`, called from `registerPlugins()` in `cmd/api/register_plugins.go`. You do not import individual core plugins in your own code — change config and restart.

### Driver switches

| Resource | Config key | Default | Alternatives |
| --- | --- | --- | --- |
| Search | `search.engine` | `postgres` | `meilisearch` |
| Cache | `cache.driver` | `postgres` | `redis` |
| Queue | `queue.driver` | `postgres` | `redis`, `rabbitmq`, `kafka`, `sqs` |
| GraphQL API | `plugins.graphql.enabled` | off | public read-only catalog at `POST /api/v1/graphql` (PR-1082: type, visibility modes, bundle/grouped children, ProductConnection listing meta; same axis gates as storefront REST when enforce is on — not admin allowlists) |
| Storage | `storage.driver` | `local` | `s3` |
| Stripe payments | `payment.stripe.enabled` | `false` | set `true` + Stripe env vars |

Example (`configs/config.example.yaml`):

```yaml
search:
  engine: meilisearch
  meilisearch:
    host: "http://localhost:7700"
    index: products

cache:
  driver: redis
  redis:
    url: "redis://localhost:6379/0"

queue:
  driver: rabbitmq
  rabbitmq:
    url: "amqp://guest:guest@localhost:5672/"

storage:
  driver: s3
  s3:
    bucket: my-bucket
    region: eu-west-1

payment:
  stripe:
    enabled: true
```

Environment overlays use the `SHOPANDA_` prefix (e.g. `SHOPANDA_SEARCH_ENGINE=meilisearch`, `SHOPANDA_QUEUE_DRIVER=redis`).

### Cache invalidation: prefix vs tags

`cache.Cache` (Postgres UNLOGGED table or Redis) supports two invalidation styles. Pick based on how the keys were written, not which backend is configured — both implement the same port.

| When | Method | Example |
| --- | --- | --- |
| Related keys share a prefix **by construction** | `DeleteByPrefix` | Product cache: every store/language/currency variant lives under `product:<id>:`. The existing `InvalidationSubscriber` keeps using this. |
| Related keys do **not** share a prefix — they happen to mention the same entity | `SetWithTags` + `DeleteByTag` | A full-page cache entry for a home page, a CMS page, and a PLP that all rendered CMS block #7. Prefix cannot express that set. |

Rules:

- Write with `SetWithTags` only when some later `DeleteByTag` needs to find the key. Tags are additive across re-saves of the same key (`SetWithTags(k, v1, "A")` then `SetWithTags(k, v2, "B")` leaves the key reachable via both tags).
- `SetWithTags(ctx, key, value, ttl, tags...)` takes a context (unlike `Set`) so a caller can bound the write, including when UniqueTags leaves no tags. Empty/whitespace tags are dropped; duplicates are stored once (`cache.UniqueTags`). Tags are case-sensitive opaque strings (`"CMS:7"` ≠ `"cms:7"`).
- `DeleteByTag(ctx, tag)` trims the same way (`cache.NormalizeTag`); empty/whitespace-only is a no-op. It returns the **snapshot size** (how many keys were associated with the tag, including members whose value is already gone). A missing tag is a no-op (count 0). Concurrent `SetWithTags` for the same tag that commit after the snapshot keep their association — a follow-up `DeleteByTag` still finds them.
- A later plain `Set` of a tagged key does **not** drop tag membership (over-invalidation, not staleness). `Delete` drops tag membership on both backends (Postgres `cache_tags` rows; Redis a per-key `__keytags:` reverse set). Redis TTL-evicted members are pruned by `DeleteExpired` (`cache.cleanup`).
- Do not switch the product-cache subscriber onto tags without a reason — prefix already matches that key layout. Track D (full-page cache) is the first in-tree consumer that needs tags.

### When it's safe to use the L1 (in-process) cache

`internal/infrastructure/localcache` (PR-1040) is a bounded, TTL+LRU cache that lives in the process's own memory, in front of the `cache.Cache` backend ("L2"). It is **not** a `cache.Cache` implementation and never will be — that would make it too easy to put invalidation-sensitive data in a tier that only propagates invalidation on a best-effort, same-process basis.

| Property | L1 (`localcache.Store[T]`) | L2 (`cache.Cache`) |
| --- | --- | --- |
| Storage | This process's own memory | Shared Postgres/Redis |
| Visible to | This process only | Every process/replica |
| Invalidation reach | Same process only (see below) | Every replica (it's the same shared store) |
| Use for | A handful of coarse-grained, rarely-changing values | Anything else |

**Allowlist — the only things that may use L1 today**, each already wired this way:

- The RBAC permission catalog (`adminrole.Service.Catalog()`) — safe because the underlying `rbac.Registry` is frozen after plugin `Init()` and never mutates again for the life of the process; the cache here is a formalization of that existing immutability, not a new staleness risk.
- The storefront category tree (`storefront.StorefrontHandler.cachedCategories`) — was already an ad-hoc single-entry TTL cache before PR-1040; this just moved it onto the shared `localcache.Store` implementation.

**Denylist — a code-review checklist, not a suggestion.** Before adding a new L1 use site, its own comment must justify it against every one of these:

- Nothing gated by per-request RBAC context (a permission decision for user A must never be served to user B from L1).
- Nothing whose underlying tag/value changes more than a few times a minute.
- Nothing containing customer/session/cart data — that's full-page-cache/fragment territory (Track D), never L1.
- A TTL of seconds, not minutes, regardless of how rarely the data actually changes — uniform policy across every L1 use site, so nobody has to remember which one is the exception.

**Invalidation propagation — and its real limit.** Neither allowlisted use site above goes through `cache.Cache`'s own tag/prefix mechanism at all, so each wires its `Store` directly to whatever domain event already fires on the actual mutation (e.g. `catalog.EventCategoryCreated/Updated/Deleted`) via `localcache.InvalidateOnEvent`, synchronous within this process. `internal/platform/event.Bus` is a plain in-process pub/sub — no Redis pub/sub, no network I/O, and every server process (`serve`, `worker`, and each scaled-out replica of either) constructs its own independent `*event.Bus` — so this **does NOT reach other replicas**:

- For data that actually mutates while the process runs (the category tree), the Store's own TTL is the real, only bound on cross-replica staleness.
- The permission catalog is the exception: `rbac.Registry` is frozen after plugin `Init()` and never mutates again, so the ONLY way its L1 entry can go stale is a new plugin version shipping a new/changed permission — and an old, un-restarted replica's TTL just keeps re-populating the SAME stale, pre-upgrade registry snapshot forever; waiting out the TTL there does not converge to the new value. Deployment/restart, not the TTL, is the actual bound for that case.

(A generic `cache.Cache`-level broadcast — a `Store` subscribing directly to any `DeleteByTag`/`DeleteByPrefix` on the shared L2 backend, rather than to the specific domain event that caused it — was considered and deliberately not built: neither current L1 consumer needs it, and this repo does not pre-build for a hypothetical future consumer. Add it if and when an actual L1-over-L2 use site needs it.)

### HTTP rate-limit backends

`rate_limit.driver` swaps the HTTP limiter backend without changing middleware:

| Driver | Implementation | Shared across instances? |
| --- | --- | --- |
| `memory` (default) | `ratelimit.Limiter` token bucket | No — each process has its own buckets |
| `redis` | Redis ZSET sliding window (`TIME` + Lua; Redis 5+) | Yes — window `burst/rate` seconds (µs scores), capacity burst |

Both satisfy `ratelimit.Allow` (`Allow(ctx, key) Decision`) / `ratelimit.Factory`. Serve always opens a dedicated Redis client (200ms I/O, retries disabled, pool `min(10*GOMAXPROCS, 64)`) from `rate_limit.redis.url`, else `cache.redis.url` (single-node only). Keys use `<prefix>-rl:` (`rate_limit.redis.key_prefix`, else `cache.redis.key_prefix`, else `shopanda`). When `cache.driver=redis`, the cache prefix must be non-empty. Redis errors follow `on_error` (`open`/`closed`/`local`) after ≥20 requests at ≥50% errors in 2s, or ≥5 all-error requests within those 2s, with a single-probe half-open (failed probes re-arm the 5s hold). An already-cancelled request sets `Decision.Canceled`; middleware writes 499 (no 429) so metrics record 4xx. Redis I/O uses `WithoutCancel`. The memory driver ignores `ctx`. `/readyz` is always in-process. `/healthz` is unmetered. Limiter fail-open at boot does not cover `cache.driver=redis` (`ConnectURL` still PINGs).

`ClientIP` joins every `X-Forwarded-For` line, walks from the right, accepts `ip:port` / `[v6]:port`, and stops at the first invalid hop. `trusted_proxies` must include CDN/edge ranges — this also keys auth lockout. There is no auth `per_route` in `defaults()`.

Adding `RateLimitBackendError(limiter, reason string)` to `metrics.Recorder` is a breaking change for any out-of-repo recorder implementation (none in this repository). `reason` is `error`, `circuit_open`, or `pool_timeout`. `limiter` is `default` or `route:<path_prefix>` (not the CR1 `per_route` umbrella).

### Startup behavior

- Core plugins register only when their driver switch matches.
- Failed plugin `Init` does not crash the process — the plugin is marked failed and skipped; check logs for `plugin.init.summary`.
- After `InitAll`, `main.go` resolves providers from `plugin.App` (search engine, job queue, cache, storage, payment registry).

Manual pay is always registered as a core plugin. Stripe registers additionally when enabled.

## Create an External Plugin

Core plugins (`plugins/core/*`) implement the core-internal contract (`internal/platform/plugin.Plugin`,
`Init(app *plugin.App) error`) directly, because they *are* the driver adapters the public SDK wraps.

**Every other plugin — external authors and the commercial B2B module — implements the public SDK
contract instead (PR-1541–1552):**

```go
// pkg/pluginsdk
type Plugin interface {
    Name() string
    Init(h Host) error
}
```

Product (non-core) plugins depend **only** on `pkg/pluginsdk` + `pkg/extapi` (plus stdlib/external
modules and their own sibling packages) — never `internal/*`. `plugins/plugin_imports_test.go`'s
`TestImportBoundary` enforces this at build time; `plugins/core/*` is the sole exemption.

`pluginsdk.Host` (passed to `Init`) exposes:

- `Logger()`, `Context()`
- `RegisterPricingStep`, `RegisterCheckoutStep`, `RegisterCompositionStep` (accept `extapi.*Step`
  implementations)
- `RegisterShippingMethod`, `RegisterPaymentMethod` — add a checkout method with admin-editable settings (`extapi.MethodSchema`); the quote/initiate callback receives resolved settings in `Fields`; money is minor units; payment `Approved` and `Pending` are exclusive; async settling arrives in PR-2009. See `plugins/extref`. A shipping quote also gets the cart weight: `WeightGrams` with `WeightKnown` (PR-1992). Lines with "this item has weight" off (and virtual/downloadable products) are skipped; `WeightKnown` is false when a counted line has no weight or there is no cart (rate preview), so never price an unknown weight as zero
- `RegisterTaxCalculator`, `RegisterMailSender` — replace the matching core port
- `RegisterTaxIdentifierType` — extend the store tax/company ID catalog (PR-1201; duplicate codes fail closed; registry freezes after `InitAll`). For every EU store pass `Countries: extapi.EUMemberCountries()` (`Region` is grouping only)
- `RegisterPublicRoute`, `RegisterAdminRoute`, `RegisterPermission`
- `RegisterConfig` — admin-editable settings (string/int/bool) for this plugin
- `Slots(registrant)`, `Hooks(registrant)` — storefront slots and hook registration
- `RegisterField` / `RegisterFieldFor` — extension fields
- `Payments()` — settle payments of the methods this plugin registered (`MarkPaid` / `MarkFailed` / `Get`; serve only, needs `CapPayments`; see PLUGINS.md)
- `Cart()`, `Catalog()`, `CatalogSeed()`, `Orders()`, `Customers()`, `Jobs()`, `Media()`,
  `BootstrapDB()` — ports bound by the composition root (`(port, bool)`; declare with
  `Require(cap)`). **Bind then assert:** serve binds CapCart (and CapJobs/CapMedia via
  `setupWorker` / media resolve) before `assertServeNeedsMet`. Worker, scheduler,
  search-reindex, jobs CLI, and schedule CLI call `resolveAndBindJobQueue` +
  `resolveAndBindMediaStorage` **before** `assertWorkerNeedsMet`. CapJobs needs a
  Reader-backed queue (Postgres); broker queues leave it unbound. Cache /
  extension-field / discovery CLIs use `assertWorkerLiteNeedsMet` (skip CapJobs +
  CapMedia — they never bind those ports). Ports are usable after bind (handlers /
  job workers), not during `Init` on production roots that assert before late bind
  of CapCart on serve — CapJobs/CapMedia on worker-like roots are bound before assert
  so `Host.Jobs()` / `Host.Media()` work once Init has finished and the root has
  bound. `CapCart` is serve-only; `CapCatalogSeed` is CLI-seed-only (bind when
  the plugin declared it and the command Needs seed or has empty Needs —
  command-level CapCatalogSeed without `RequiresDB` fails closed; plugin-level
  Need alone does not block sibling non-DB commands). See
  `cmd/api/plugin_boot.go` and EXTENSION_POINTS pitfalls.
- `ConfigValue` / `ConfigBool` / `ConfigInt` / `ConfigInt64` — read this plugin's own
  `plugins.<slug>.*` config (scoped Hosts cannot see core keys or other plugins)
- `PlatformConfig` — allowlisted non-secret core driver switches (`queue.driver`,
  `search.engine`, `cache.driver`, `media.storage`). Use `pluginsdk.RequireQueueDriver`
  in `Init` when the plugin only supports a subset of queue backends
- `BootstrapDB()` — the composition-root `*sql.DB`, for `pluginsdk.Migrator` plugins

See [`docs/guides/PLUGIN_COMPOSITION.md`](PLUGIN_COMPOSITION.md) for the full extension-point
catalog and [`plugins/b2b/`](../../plugins/b2b/) for a plugin that owns local repository interfaces
and Postgres adapters while still staying inside the `pkg/*` import boundary.

Minimal example:

```go
package myplugin

import (
    "context"

    "github.com/akarso/shopanda/pkg/extapi"
    "github.com/akarso/shopanda/pkg/pluginsdk"
)

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "my-plugin" }

func (p *Plugin) Init(h pluginsdk.Host) error {
    h.RegisterPricingStep(priceStep{})
    h.RegisterCompositionStep("pdp", productStep{})

    return h.Hooks(p.Name()).Register(extapi.HookCartAddItemBefore, 0, func(hc *extapi.HookContext) error {
        h.Logger().Info("myplugin.cart.add_item.before", nil)
        return nil
    })
}

type priceStep struct{}

func (priceStep) Name() string { return "my_plugin_price" }
func (priceStep) Apply(ctx context.Context, pctx extapi.PricingContext) error {
    return nil
}

type productStep struct{}

func (productStep) Name() string { return "my_plugin_pdp" }
func (productStep) Apply(ctx context.Context, pctx extapi.ProductCompositionContext) error {
    return nil
}
```

### Register the plugin at startup

Product plugins are registered in `cmd/api/register_products.go`; upstream demos / reference plugins stay in `register_plugins.go` (not discovered at runtime).
`pluginsdk.Adapt` bridges the public `Host`-based plugin into the core registry (and wires
`Migration()` automatically when the plugin implements `pluginsdk.Migrator`):

```go
func registerPlugins(registry *plugin.Registry, cfg *config.Config) {
    core.Register(registry, cfg)
    if cfg.Plugins.Example.Enabled {
        registry.Register(pluginsdk.Adapt(example.New()))
    }
    // registry.Register(pluginsdk.Adapt(acme.New()))  // your plugin
}
```

`main.go` creates the registry, calls `registerPlugins`, builds `plugin.App`, binds the service
ports `Host` exposes (`bindProductPorts`; seed CLIs also `bindCatalogSeedPort`), runs
`registry.InitAll(pluginApp)`, then process-kind assert helpers in `cmd/api/plugin_boot.go`:
serve calls `assertServeNeedsMet` after `BindCartPort`; worker / scheduler / search-reindex /
jobs / schedule CLI bind CapJobs+CapMedia then `assertWorkerNeedsMet`; cache /
extension-field / discovery use `assertWorkerLiteNeedsMet` (see EXTENSION_POINTS).

Reference implementations: [`plugins/example/`](../../plugins/example/) — pricing step,
`order.created` listener, admin permission, CLI command; [`plugins/extref/`](../../plugins/extref/)
— minimal SDK-only reference plugin + test harness (`pkg/pluginsdk/harness.AdaptInit`).
For Postgres plugin tests use `harness.OpenIsolated` (skips without `SHOPANDA_TEST_DSN`;
pins `search_path`, applies core/plugin migrations, drops schema on cleanup) and pass
`Options.DB` into `AdaptInit` when `Host.BootstrapDB()` is needed.
Do not import `internal/platform/plugin` from product plugins — see the symbol map in
[PLUGINS.md](../../PLUGINS.md#dropping-internalplatformplugin-host--adapt) (`Host` + `Adapt`,
`SyncJobs`, `Migrator`, `InjectRequestID` / `RequestIDFromContext`).

Current behavior to keep in mind:

- duplicate plugin names panic at registration time
- nil plugins panic at registration time
- plugin `Init` errors do not crash the app; the plugin is marked failed and skipped
- panics inside `Init` are recovered and reported as failed plugin initialization

## Add a Payment Provider

The payment port is `internal/domain/payment.Provider`:

```go
type Provider interface {
    Method() payment.PaymentMethod
    Initiate(ctx context.Context, p *payment.Payment) (payment.ProviderResult, error)
}
```

If your provider supports refunds, also implement:

```go
type Refunder interface {
    Refund(ctx context.Context, providerRef string, amount int64, currency, reference string) (payment.RefundResult, error)
}
```

`reference` names the refund: the return id for a return refund, `full:<payment id>` for the admin full refund. A retry of one refund passes the same reference; a different refund of the same amount passes a different one. If your API has idempotency keys, derive the key from it (Stripe uses `refund:<payment_intent>:<reference>`), never from the amount. Providers without keys may ignore it.

The built-in Stripe adapter is a useful reference because it implements both initiation and refunds. In production deployments, Stripe is packaged as a **core plugin** (`plugins/core/stripe`) and enabled via `payment.stripe.enabled`.

### Provider skeleton

```go
type Provider struct {
    apiKey string
}

func NewProvider(apiKey string) (*Provider, error) {
    if apiKey == "" {
        return nil, fmt.Errorf("myprovider: api key must not be empty")
    }
    return &Provider{apiKey: apiKey}, nil
}

func (p *Provider) Method() payment.PaymentMethod {
    return payment.PaymentMethod("my_provider")
}

func (p *Provider) Initiate(ctx context.Context, py *payment.Payment) (payment.ProviderResult, error) {
    return payment.ProviderResult{
        ProviderRef: "external-ref",
        Pending:     true,
    }, nil
}
```

### Wire the provider

Payment providers ship as **core plugins** under `plugins/core/` (manual pay always on; Stripe when enabled). The active provider is selected at checkout from the payment registry populated during plugin init.

Adding a **new** payment provider that is not yet a core plugin still requires:

1. implementing the adapter (see skeleton below)
2. registering it — either as a new core plugin in `plugins/core/`, a product plugin in `register_products.go`, or an upstream demo in `register_plugins.go`
3. optionally exposing refund support via `payment.Refunder`
4. adding any provider-specific webhook handler in `cmd/api/wire_services.go` and route in `cmd/api/wire_routes.go`

### Handle webhooks

Providers with asynchronous confirmation should expose an HTTP webhook adapter. Stripe is the reference pattern:

- exact route: `/api/v1/payments/webhook/stripe` (Stripe enabled without `SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET` is a startup error)
- generic route exists for provider-based webhook handling: `/api/v1/payments/webhook/{provider}`. It verifies `X-Webhook-Signature` (HMAC-SHA256) with `webhooks.secrets.<provider>`; a provider without a secret is refused (401) unless it is `manual` and `webhooks.allow_unsigned_manual` is on. It never handles `stripe` (404).

If your provider needs webhooks, implement the HTTP adapter under `internal/interfaces/http` and wire the handler in `cmd/api/wire_services.go` / the route in `cmd/api/wire_routes.go`.

### Test a payment provider

Use adapter-level tests that isolate the external API boundary.

Recommended pattern:

- use `httptest.Server` for outbound HTTP providers
- assert request method, headers, body, and idempotency keys
- test both transport errors and business-level failures
- keep domain/application behavior separate from provider transport tests

### Integrate configuration

Provider-specific settings are currently part of application config, not a generic plugin config registry. For a new provider, extend:

- `internal/platform/config/config.go`
- `.env.example`
- `configs/config.example.yaml`

## Add a Shipping Provider

The shipping port is `internal/domain/shipping.Provider`:

```go
type Provider interface {
    Method() shipping.ShippingMethod
    CalculateRate(ctx context.Context, orderID string, currency string, itemCount int) (shipping.ShippingRate, error)
}
```

The built-in flat-rate provider is the simplest reference implementation.

The core checkout workflow runs `check_payment_method` after `recalculate_pricing` and before `quote_shipping` and `reserve_inventory`. The alias `payment_method` is available for plugin step positions. Pricing steps that affect eligibility must run before the payment check.

Since PR-1913 checkout quotes the rate in `quote_shipping`, before the order exists, so `orderID` is the **cart id** at checkout (the storefront shipping page already quoted with the cart id). `Cost` is the shipping charge in the checkout currency: net with exclusive pricing, VAT included when pricing meta `tax_mode` is inclusive (PR-1913f; checkout then stores cost − VAT as the order's net shipping). Return the configured amount either way. Checkout adds VAT at the order's main rate (the rate of the lines with the highest net value, ties → higher rate), charges both on the order, and records the shipment at the same cost after the order is created. A negative cost or a currency mismatch fails checkout.

### Shipping provider skeleton

```go
type Provider struct{}

func (p *Provider) Method() shipping.ShippingMethod {
    return shipping.ShippingMethod("my_shipping")
}

func (p *Provider) CalculateRate(ctx context.Context, orderID string, currency string, itemCount int) (shipping.ShippingRate, error) {
    return shipping.ShippingRate{
        ProviderRef: "quote:" + orderID,
        Cost:        shared.MustNewMoney(900, currency),
        Label:       "My Shipping",
    }, nil
}
```

### Zone integration note

Shopanda’s weight-based and zone-aware logic currently exists as domain/application code rather than a second shipping-provider interface. If your provider needs zone-aware quoting, an adapter can call the zone calculator internally before returning a `shipping.ShippingRate`.

### Wire the provider

Current shipping integration is explicit:

- checkout workflow wiring selects a provider when building checkout steps
- storefront SSR checkout accepts a list of providers for rate display
- shipping-zone admin APIs manage configuration state, not provider registration

That means a new provider usually needs both adapter code and `main.go` wiring.

### Shipment status (fulfillment)

Checkout creates a **pending** shipment when shipping is required. To mark it shipped/delivered/cancelled (and publish `shipment.shipped` / `delivered` / `cancelled`):

- Admin: `GET`/`PUT /api/v1/admin/orders/{orderId}/shipment` (`orders.read` / `orders.write`)
- Plugins: `app.IntegrationShipmentStatusUpdater()` (`extapi.IntegrationShipmentStatusUpdater`) — see `plugins/integrationdemo` `shipment-status` route (PR-1400)

`MarkShipped` requires a non-empty tracking number and a fulfillable order (not `cancelled`/`failed`). Already-shipped retries with the same tracking are idempotent when `provider_ref` is omitted and republish `shipment.shipped` so a lost email can heal (notification dedupes by shipment id). A different tracking (or conflicting non-empty `provider_ref`) is rejected. Publish failures after persist are logged and do not fail the caller.

## Add a Storage Backend

The media storage port is `internal/domain/media.Storage`:

```go
type Storage interface {
    Name() string
    Save(path string, file io.Reader) error
    Delete(path string) error
    URL(path string) string
}
```

For **private** blobs (download grants, customer uploads, plugin artwork), prefer `media.SignedURLStorage` (`Head` + `SignedURL`) and never return permanent `URL()` to clients. Local and S3 core backends both implement it. Use `media.AsSignedURLStorage`, key prefixes `private/downloads/` / `private/blobs/` (`media.IsPrivatePath`), and `app.BoundMediaStorage()` after the composition root binds (same pattern as `BindQueue` / `BoundQueue` for jobs — no Register fallback). Local signed GETs are served at `GET /api/v1/media/local-signed/{token}` (HMAC; composition root registers `*localfs.Storage` only). The same registration mounts `GET {media.local.base_url}/{key}` when that base is root-relative (default `/media`) and answers 404 for `private/downloads/` and `private/blobs/`. An absolute base URL is left to that host. `SignURLOptions.Disposition` selects attachment (default, grants) or inline (previews). Private local paths use `0700`/`0600` modes. Prefer `media.local.base_path` outside any static web root (`./var/media` default; `install.sh` matches) and never FileServer it. A private `Save` may `chmod` the media root and ancestors to `0700`. `media.local.sign_secret` / `SHOPANDA_MEDIA_LOCAL_SIGN_SECRET` is **required** (≥32 bytes) when `media.storage=local` outside `SHOPANDA_DEV_MODE`; HA local deploys must share one secret across replicas. BindMedia runs on the same processes as BindQueue (serve, worker, scheduler, schedule-trigger, search-reindex) — not every CLI bootstrap.

The built-in local filesystem backend and the S3-compatible backend are good references. Both are **core plugins** (`plugins/core/storagelocal`, `plugins/core/storages3`) selected by `media.storage`.

### Storage backend skeleton

```go
type Storage struct {
    baseURL string
}

func (s *Storage) Name() string { return "my-storage" }

func (s *Storage) Save(path string, file io.Reader) error {
    return nil
}

func (s *Storage) Delete(path string) error {
    return nil
}

func (s *Storage) URL(path string) string {
    return strings.TrimRight(s.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
}
```

### Upload flow integration

Storage adapters are used by the media service and HTTP media handlers. A new backend must preserve the same contract:

- `Save` writes a stream to a stable storage-relative path
- `Delete` removes the previously saved object
- `URL` returns the public URL seen by clients and storefront/admin UIs

### Configuration integration

Storage selection is config-driven via `storage.driver`. Core plugins register the active backend during startup. Follow the local and S3 core plugin patterns when adding another storage backend.

## Add Custom Pipeline Steps

Shopanda has three relevant extension pipelines today. Unsure which one (or whether you actually want a hook instead)? [Extension Points](EXTENSION_POINTS.md) has the decision tree and contrasts all three against hooks and composition steps.

### Pricing pipeline

Contract:

```go
type PricingStep interface {
    Name() string
    Apply(ctx context.Context, pctx *pricing.PricingContext) error
}
```

Register through the plugin app:

```go
app.RegisterPricingStep(myPricingStep{})
```

Core order (`cmd/api/wire_services.go`): `base` → `catalog_promotions` → `cart_promotions` → `cart_discount_split` → `tax` → `finalize`. Plugin steps go where their position says (`before:` / `after:` / `replace:` a core step; default `after:base`), so they run before the final totals are locked in.

`cart_discount_split` (PR-1910) gives each line its share of the cart-level discounts (`CartDiscount`); `tax` then taxes each line's `NetTotal()`. A plugin that adds a cart-level discount should run at `after:cart_promotions` so the discount is split and taxed correctly.

`create_order` (PR-1917) copies each line's discount onto the order: `Total − NetTotal()` (its discount adjustments plus `CartDiscount`) becomes `order.Item.DiscountAmount`; an exploded bundle line's discount is split over its component lines by value (`pricing.SplitByWeight`, largest remainder). `order.Item.UnitPrice` stays the gross shelf price, `Item.LineTotal()` is the line net, `Order.TotalAmount` is the goods net total and `Order.Subtotal()` the gross one. Readers of `TotalAmount` / `total_amount` (payable, store-credit cap, OSS base, admin revenue stats) therefore see net amounts.

**Tax-inclusive lines (PR-1913b):** when a line's tax adjustments are `Included` (pricing ran with `tax_mode` inclusive), `create_order` sets `order.Item.TaxIncluded`. `UnitPrice` and `DiscountAmount` keep the shelf amounts; `LineTotal` (the line net, summed into `Order.TotalAmount`) is gross − discount − `TaxAmount`, and `PaidTotal` is net + VAT in both modes. So `GrandTotal`, `PayableAmount`, `StoreCreditLimit`, return refunds and the OSS base need no mode check. A line mixing included and added tax is refused. Invoice lines carry the same VAT as `invoice.Item.IncludedTaxAmount` (net Net column, net subtotal). Cart and checkout set `tax_mode` from `tax.PricesIncludeTax` (store `store::<id>::tax.included`, then shop-wide, then **true**; nil config = exclusive) through `WithTaxConfig` on the cart service and the checkout service (PR-1913g). Order views use `Order.DisplaySummary` / `Item.DisplayLineTotal`: with `TaxIncluded`, Subtotal and Shipping are shelf amounts and Tax is the VAT inside Total; order JSON adds `tax_included` and keeps its amount fields as before; the `order_confirmed` email gets `.Data.TaxIncluded`. **Product page tax (PR-1913d):** `pricing.ShelfTaxResolver.ForProduct(ctx, product, storeID, country)` returns the rate (class from `catalog.TaxClassCode`, standard replaced by the store default class, store row before global), whether entered prices include tax and `tax.DisplaySettings` (`tax.display_tax_rate` on when unset, `tax.display_net_price`, `tax.display_tax_amount` off). `tax.Shelf(amount, rateBps, included)` splits an amount into gross, net and VAT with checkout rounding. The SSR storefront (`WithShelfTax`) uses the store's country, converts the buy box, Omnibus block and JSON-LD to gross for a net-entry store, and fills `TaxDetails`; the JSON product API keeps entered prices. A plugin tax calculator's own rates are not reflected. Product cards (listing, search, recommendations) use `ForProducts` (one settings read, one rate read per class) for the gross price and `TaxRateText` (PR-1913h). Product, listing and search pages carry `fpc:tax-display`, purged when `tax.IsShelfSettingKey` is saved and after a tax rate save or delete (`TaxRateAdminHandler.WithAfterWrite`). Cart and checkout (PR-1913i): `checkout.Service.PreviewCheckoutPricing` returns `TaxIncluded`, `LineRates` (variant → bps), `TaxByRate` (`pricing.TaxByRate`) and `DiscountsTotal`; the storefront's `withCartTax` turns lines gross and fills the summary breakdown for the store country (cart, mini cart) or the address country (checkout steps rendered through `renderCheckout` / `renderCheckoutStatus`). The summary keeps its entered subtotal for shipping and payment limits.

Since PR-1926 `create_order` also stores each line's VAT on `order.Item.TaxAmount`: the sum of the pricing line's `AdjustmentTax` amounts (exploded bundle lines share the parent VAT by net value, `pricing.SplitByWeight`; merged lines add up). Tax adjustments on the pricing context itself (not on a line) stay only in the order tax total. A tax step that wants its VAT refunded with returned goods must put it on the line. Return refunds use the line VAT (`returns.Item.RefundTaxAmount`) and, on a full order return, the shipping (`Return.ShippingRefund`, `ShippingTaxRefund`); `Return.TotalAmount()` is the whole refund. Since PR-1929 `returns.Service.Refund` splits it like the payment (`returns.SplitRefund`, cumulative half-up rounding over the order's refunded returns): the card part goes to the `payment.Refunder`, the store credit part to `storecredit.Service.Restore` (wired with `WithStoreCredit`; key `return-refund:<return id>`), and the split is stored on the return (`Return.CardRefund`, `StoreCreditRefund`).

Fee adjustments (`AdjustmentFee`, cart-level or line-level) are charged since PR-1927: `create_order` stores the pricing `FeesTotal` as `Order.FeeAmount` (`fee_amount` in order JSON). Payable = goods net + shipping + fees + tax − store credit; store credit may cover fees. Core tax does not tax fees (the tax base is the line `NetTotal()`, which ignores fees); a plugin that needs VAT on its fee adds its own `AdjustmentTax`, which lands in the order tax total. The order keeps one fee total, not each fee code; the invoice shows it as one "Fees" line. A negative fee total fails checkout: lower prices with `AdjustmentDiscount`. Fees are not refunded by returns.

### Composition pipelines

Contract:

```go
type Step[T any] interface {
    Name() string
    Apply(ctx *T) error
}
```

Available pipeline names:

- `pdp` for product detail composition
- `plp` for product listing composition

Register with:

```go
app.RegisterCompositionStep("pdp", myPDP{})
app.RegisterCompositionStep("plp", myPLP{})
```

Current order in `main.go` is core SEO/composition steps first, plugin steps after.

### Checkout workflow steps

Contract:

```go
type Step interface {
    Name() string
    Execute(ctx context.Context, cctx *checkout.Context) error
}
```

Register with:

```go
app.RegisterCheckoutStep(myCheckoutStep{})
```

Current order in `main.go` is core checkout steps first, then plugin checkout steps appended to the workflow.

### Type-safety note

Plugin step registration methods accept `any`, but `main.go` later type-asserts them into concrete step interfaces. Invalid types are logged as `plugin.step.invalid_type` and skipped.

## Add Custom Event Listeners

Shopanda uses an in-process event bus with synchronous and asynchronous registration. Events are for reacting to something that already happened — for same-request sequencing, use one of the pipelines above or a hook instead (see [Extension Points](EXTENSION_POINTS.md#pick-a-mechanism)).

```go
type Handler func(ctx context.Context, evt event.Event) error
```

Registration methods:

```go
app.Bus.On("catalog.product.created", handler)
app.Bus.OnAsync("catalog.product.created", handler)
```

Semantics:

- `On` runs handlers synchronously in registration order
- sync handler errors abort the current publish operation
- `OnAsync` runs handlers in separate goroutines after sync handlers succeed
- async handlers receive the **bus shutdown context**, not the `Publish` request context (request cancel does not abort them)
- on process shutdown, that context stays live for a **grace window** (~9s of the 10s drain) so in-flight work can finish; then it is cancelled
- async handlers should return promptly when `ctx` is cancelled (stragglers after grace — do not block process exit)
- after shutdown begins, `Publish` still runs sync handlers but does not start new async work
- async handler errors are logged and do not propagate back to the caller

### Representative event names

Examples already shipped in the codebase:

- catalog: `catalog.product.created`, `catalog.product.updated`, `catalog.variant.created`, `catalog.variant.updated`
- orders: `order.created` (checkout after save **and** cart→order extension snapshot; at-least-once after commit — handlers must be idempotent), `order.paid` (payment settle / admin paid), `order.failed` (checkout unpaid compensation / `payment.failed` when pending→failed). `order.confirmed` and `order.cancelled` are defined for webhooks but not published yet; admin/integration `ApplyStatus` still only publishes `order.paid`
- payments: `payment.created`, `payment.completed`, `payment.failed`, `payment.refunded`
- media: `asset.uploaded`, `asset.deleted`
- customers: `customer.created`, `customer.deleted`, `customer.password_reset.requested`
- invoices: `invoice.created`, `credit_note.created`
- checkout workflow: `checkout.step.started`, `checkout.step.completed`, `checkout.failed`, `checkout.completed`

For the current full set, inspect `internal/domain/**/events.go` and `internal/application/checkout/workflow.go`.

### Search indexing depends on these events (PR-1036, PR-1080)

The search index updates itself automatically when a product, its price, its stock, or its category assignment changes — but only because the core admin handlers publish `catalog.EventProductUpdated`/`catalog.EventProductCreated`, `pricing.EventPriceUpserted`, and `inventory.EventStockUpdated` after every successful write, and `internal/application/search.IndexUpdateSubscriber` listens for them.

**PR-1080 additions:** bundle component add/remove and downloadable file attach/replace/remove publish `catalog.EventProductUpdated` (Publish-then-`PublishAsync` fallback, same as category assignment). Sync Publish requires a non-empty slug — a failed product read (or downloadable `SetProducts` unset) is async-only so `rewrite.Subscriber` cannot save `/`. `IndexUpdateSubscriber.WithBundleParents` fans product/stock/price/**variant** events out to parent bundles (`BundleParentLookup.ListBundleIDsByComponentID`) so leaf deactivate/archive/type change and second-variant create flip kit `HasPrice`/`QuantityPositive`. FPC and product-cache subscribers use the same lookup. Bulk `import:stock` / ERP `StockSyncService` expand touched IDs through `ListBundleIDsByComponentIDs` (chunks of 100) before `Trigger`, on a timeout separate from enqueue; 10,000+ touched IDs skip expansion and full-scan. Do **not** reindex on `download.grant.*` or assignment create/revoke — grants are post-purchase; index-time Resolve uses an empty assignment context. CSV `import:bundle-components` deletes each updated kit's full-page product tag and product-cache prefix before the database connection closes, then one listing shell (Phase 12 PR-1097). A cache that cannot be opened, a kit-page delete error, or the deadline (10s plus 100ms per kit, capped at 5 minutes) fails the command after the rows are written. `cache_purged` counts kit pages already deleted. A listing-shell miss is a warning with `cache_status=purged`. `cache_status` is `purged`, `skipped`, `timed_out`, or `failed`. It still does not batch-trigger search. `import:downloadable-files` does not batch-trigger yet (use `search:reindex`; accepted gap from PR-1080, out of scope for PR-1081). Price CSV relies on per-row `EventPriceUpserted` + subscriber fan-out (no separate parent batch).


If a plugin (or any other code path) mutates that data outside those save paths — writing directly to the database, or through a bulk import that doesn't go through the same handlers — it must keep the index fresh in one of two supported ways:

1. **Per-write events** — after each successful write, publish the same event with the same payload shape. `IndexUpdateSubscriber` debounces and enqueues a scoped reindex.
2. **Batched reindex** — collect the affected product IDs during the run and, after the batch has committed, call `ReindexService.Trigger` once with `ScopeProducts{IDs: ...}` (the pattern `import:stock` and ERP `StockSyncService.UpsertBySKU` use). Do not publish one event per row on a bulk path; that fans out one job/run per product.

If neither happens, changes won't reach the search index until the next manual/scheduled `search:reindex`.

`inventory.StockUpdatedData` carries optional `OnHand` (resulting absolute) and `Delta` (signed change); producers set whichever they already have, and must not stuff a delta into `OnHand` or an absolute into `Delta`. The search subscriber reads `ProductID` (and parent bundle IDs when fan-out is wired).

**Stock meaning (PR-1950, D4):** `stock.quantity` is the sellable quantity; a reservation lowers it and a release adds it back. A number set by the admin or by `StockSyncService.UpsertBySKU` (warehouse sync, `extapi.StockLevelUpdate.Quantity`) is **units not yet sold**: the Postgres `StockRepo.SetStocksNetOfHolds` (`inventory.HeldStockWriter`, on a repo bound to the caller's transaction) locks the stock rows, reads the active holds (expired or not) and stores `max(0, entered − held)`. Admin `OnHand` in `inventory.stock.updated` is the stored sellable quantity. CSV `import:stock`, the demo catalog seed and `CatalogSeedPort.SetStock` / `Import` (when the port has a db) write the same way (PR-1954). CSV `export:stock` writes `stock.quantity` plus held units (`inventory.HeldStockReader`, the admin list's definition), so an export imported back leaves stock unchanged.

### Example listener

```go
app.Bus.OnAsync(order.EventOrderPaid, func(ctx context.Context, evt event.Event) error {
    data, ok := evt.Data.(order.OrderStatusChangedData)
    if !ok {
        return fmt.Errorf("unexpected event payload type %T", evt.Data)
    }

    app.Logger.Info("myplugin.order.paid", map[string]interface{}{
        "order_id": data.OrderID,
    })
    return nil
})
```

## Add Custom CLI Commands

Core commands are defined in `cmd/api/main.go`. Core plugins (`plugins/core/*`) register additional
commands during `Init` via `*plugin.App` + `internal/platform/cli.Command` directly. External
plugins use `pluginsdk.SDK.CLI()` instead, which wraps the same registry without importing
`internal/platform/cli`:

```go
func (p *Plugin) Init(h pluginsdk.Host) error {
    sdk := pluginsdk.NewHost(h, p.Name())
    sdk.CLI().RegisterCommand(pluginsdk.CLICommand{
        Name:        "acme:sync",
        Description: "Sync vendor catalog",
        Run: func(ctx pluginsdk.CLIContext, args []string) error {
            // ctx.Ctx, ctx.Logger available
            return nil
        },
    })
    return nil
}
```

Commands use the `domain:action` naming convention (e.g. `example:ping`). Names must be unique across all plugins. Registered commands appear in `app help` and dispatch through the plugin CLI registry. See [`plugins/example/cli.go`](../../plugins/example/cli.go) for a full reference.

For core-owned operational commands, add a `case` in the subcommand switch and a `runXxx` helper in `main.go` (unchanged pattern from earlier phases).

A command that needs a secret must not take it from a flag or an environment variable. Follow `admin:create` / `admin:set-password` (`cmd/api/admin_cli.go`, PR-1969): prompt twice without echo when stdin is a terminal, otherwise read one line with `--password-stdin`. Local admin login for development: `app admin:create --email you@example.com` (or `SHOPANDA_SEED_ADMIN_PASSWORD` with `seed`).

See `plugins/example/cli.go` for a minimal working command.

## Use the API Reference

The live API docs are served from the application itself:

- Swagger-style UI: `/docs`
- OpenAPI spec: `/docs/openapi.yaml`
- repository source: `openapi.yaml`

### Test authenticated endpoints

Use the auth API to obtain a bearer token:

```bash
curl -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"change-me-now"}'
```

Then send it to protected endpoints:

```bash
curl http://localhost:8080/api/v1/admin/orders \
  -H 'Authorization: Bearer <token>'
```

### Admin UI note

The embedded admin SPA stores its JWT in browser local storage and sends it as a bearer token on API requests. Extension work against admin APIs should continue to use the same bearer-token model rather than inventing a separate admin auth flow.

## Headless storefront

A custom frontend (vanilla, Next.js, or anything else) is a REST client. Shopanda does not ship a React/Zustand storefront.

See [Headless storefront](HEADLESS.md) and the [`examples/headless-vanilla`](../../examples/headless-vanilla) primer.

Practical rules:

- `frontend.enabled: false` (or `mode: headless`) — API only
- Product/category GET (and nested `/variants`, `/reviews`) accept **id or slug**
- Storefront product/category JSON keeps Go names by default; `?fields=snake` or `X-Shopanda-Field-Names: snake` opt in
- Price and on-hand availability are siblings of the catalog entity: `meta.offers` on product and category lists, `meta.offer` on product detail, `offers` / `offer` on public variant reads. Search hits do not include them. `amount` is minor units. See [HEADLESS.md](HEADLESS.md#price-and-availability).
- Set `http.cors.allowed_origins` only if the browser talks to the API cross-origin; prefer a same-origin proxy. `*` is anonymous (no credentials). `allow_credentials` needs an explicit origin list.
- Ignore `/fragments/*` (SSR full-page-cache holes)
- Same-origin configurator + SSR checkout: `POST/PUT/DELETE /storefront/cart/items` (CSRF header), not `/api/v1/carts`. See [HEADLESS.md](HEADLESS.md#same-origin-storefront-js-hybrid).

## Jobs admin API

`GET /api/v1/admin/jobs` (filter by `type`/`status`, paginated) and `GET /api/v1/admin/jobs/{id}` (full detail, including payload and `last_error`) give operators visibility into the background job queue without a direct SQL connection — gated by `jobs.read`. There is no admin UI for this yet (planned as a follow-up); use the API directly or `curl`.

`POST /api/v1/admin/jobs/{id}/retry` and `POST /api/v1/admin/jobs/{id}/cancel` — gated by `jobs.write` — apply the one correction each state supports:

- **Retry** only works on a `failed` job: sets `run_at` to now so the worker picks it up again, with the job's full number of tries. `attempts` keeps counting (it never goes down), and the shown limit grows by the job's tries (e.g. `3/3` → `3/6`). Any other status returns `409 conflict`.
- **Cancel** only works on a `pending` job: flips it to the terminal `cancelled` status so it's never dequeued. There is no in-flight cancellation — a `processing` job cannot be cancelled, and the `409` response explains this explicitly rather than returning a generic conflict message.

Both endpoints are Postgres-queue-only, the same limitation as the read endpoints above: a broker-backed queue driver (Redis, RabbitMQ, etc.) has no queryable/updatable job table, so `serve` fails startup with a clear error if the configured queue driver doesn't support this rather than silently omitting the routes.

## Cache admin API

`GET /api/v1/admin/cache/stats` — gated by `cache.read` — returns approximate L2 occupancy (Postgres `COUNT(*)` of `cache`/`cache_tags` with a 1.5s cap, then `pg_class.reltuples` with `l2.approximate: true`; Redis `DBSIZE` + `INFO memory`) plus this process's L1 stores (RBAC catalog, storefront category nav) with hit/miss counters. L2 hit/miss is not tracked here (see PR-1042 out of scope / PR-1047). The admin UI is **Operations → Cache** (`/admin/operations/cache`); `curl` and `app cache:stats` remain available. Successful HTTP stats are not audit-logged (polled); failures are.

The Cache screen (like Jobs/Search) gates nav and form modes with the SPA's compiled `adminRoleDefinitions()`, not DB-effective permissions. A role granted `cache.*` only in `role_permissions` still has no Cache UI; an admin whose DB grants were revoked still sees it and is rejected at the API. That is a panel-wide limitation until `/auth/me` returns the effective permission list.

Confirm-UX for the GUI lives in `internal/interfaces/http/admin/cache_admin_ui_test.js` and is invoked from `TestCacheAdminUI_Node`. That requires Node 22 on `PATH` (same major as the CI unit job). See [Continuous Integration](#continuous-integration).

`GET /api/v1/admin/cache/catalog` (`cache.read`, PR-1906c) returns `cacheapp.ClearCatalog()`: the tag families and key prefixes the core writes, each fixed (`value`) or built from an id (`prefix` + id + `suffix`, with a `picker` the clear form shows). A new tag constructor in `internal/application/cache` must be added there: `TestClearCatalogTags` scans the package for `func …Tag(` and fails otherwise. The form's builder (`cache_clear_chooser.js`) is checked against the Go builds in `TestCacheClearChooser_Node`.

`POST /api/v1/admin/cache/clear` — body exactly one of `{"prefix":"..."}` / `{"tag":"..."}` / `{"key":"..."}` / `{"all": true}`. Empty/whitespace selectors are omitted. Targeted clears require `cache.write`; `all` requires the distinct `cache.clear_all` permission. Prefix is literal (Redis glob characters are escaped). Redis `all` scan-and-deletes under the store prefix, never `FLUSHDB`, and refuses an empty prefix; `deleted` is value keys only. SCAN is best-effort (not a snapshot). Every clear is audit-logged. CLI: `app cache:clear --prefix=<p> | --tag=<t> | --key=<k> | --all` — the CLI has **no RBAC** (ops trust boundary, same as jobs CLI).

`POST /api/v1/admin/cache/purge-url` — `{"path":"/products/…"}` (PR-1046). Requires `cache.purge_url` (also backfilled in migration `080` — compiled `role_permissions.go` alone is not enough after `InitEffectivePermissions`). Deletes concrete FPC keys for that path (+ filtered query, including `attr_*` present in the URL) across every store's store/language/currency × guest/authenticated — not a wildcard scan and not every listing variant of bare `/products`. Prefer `{"tag":"product:…"}` to clear a whole PLP surface. `deleted` is existing-key removals only. CLI: `app cache:purge-url <path>`.

A custom `Cache` implementation must implement `Stats` and `FlushAll` in addition to the PR-1039 tag methods.

`GET /api/v1/admin/cache/keys?prefix=…` and `GET /api/v1/admin/cache/count?tag=…|prefix=…` (`cache.write`, PR-1906c2) back the clear form's key search and entry count. They use three **optional** ports in `internal/domain/cache`, found by type assertion on the configured backend:

- `KeyLister.ListKeys(ctx, prefix, limit) (keys, more, err)` — unexpired value keys starting with the literal prefix, in byte order, at most `limit`; `more` when there may be more. The store's own index entries are not listed. The service asks for 50 and refuses a prefix under 3 or over 512 characters.
- `TagCounter.CountTag(ctx, tag) (n, approximate, err)` — `approximate` when `n` may include expired entries.
- `PrefixCounter.CountPrefix(ctx, prefix, limit) (n, err)` — capped at `limit` (10000); `n == limit` reads as "that many or more".

Postgres implements all three (through `idx_cache_key_pattern`, migration 162); Redis implements `KeyLister` (SCAN with a 1 s limit) and `TagCounter` (`SCARD`, approximate). A backend without a port answers `supported: false` (keys) or `known: false` (count), and the form falls back to typed values. A count that takes over 1.5 s is unknown. Both endpoints audit-log failures only.

## Full-page cache

The storefront (when `frontend.enabled`) can store fully rendered HTML in `cache.Cache` after `html/template` execution (PR-1044). This is **opt-in per route template**, not opt-out per path.

**Allowlist** (anything else is never stored): `/` (home), `/products`, `/products/{slug}`, `/categories`, `/categories/{slug}`, `/search`, `/pages/{slug}`. Defined in `internal/application/cache` (`Allowlisted`). Adding a new storefront route does **not** cache it until that template is added to the allowlist.

**Denylist** (independent second check): `/cart`, `/checkout`, `/account`, `/admin`, `/fragments`, `/storefront`, `/api`, `/setup`. A template on the allowlist still will not cache if the request path matches a denylist prefix (`Cacheable` requires both). Guest `GET /cart` is also `Cache-Control: no-store` (PR-1973). The full-page denylist alone left that response `public, max-age=300`, so the browser reused an earlier cart until a reload.

**Reviewer checklist before allowlisting a route:**

- No **filled** CSRF token in the cached body. Cacheable layouts set `Layout.UseFragments` (and clear `Layout.CSRFToken`) so themes can switch to `{{fragment "csrf"}}` / `{{fragment "greeting"}}`. Store is refused if the request token appears or a filled `csrf_token` input is present. Merchandising copy that mentions “csrf_token” is fine. Logout forms may remain in the shell with an empty token field.
- No session, cart contents, customer ID, or display name in the body. Use fragments (`cart-count`, `mini-cart`, `greeting`, …). Authenticated chrome may differ from guest (`auth_state` is in the vary key) but must stay generic ("Account", not "Alice") until the greeting fragment swaps in. Store is refused if the HTML contains the current customer ID or display name (case-insensitive for the name).
- Do not enable FPC on a storefront that SSR-bakes B2B/group prices or other customer-scoped composition into the page — two authenticated customers share one entry. Keep those bits in fragments.
- Vary key is `{store, language, currency, auth_state}` plus path + **filtered** query (`q`, `page`, `per_page`, `sort`, `view`, `category`, `price_min`, `price_max`, `range_min_<code>` / `range_max_<code>` for number attributes in the active set, and only `attr_*` codes in the active layered-nav / advanced-search set). Home/PDP/CMS drop query entirely. Tracking params and unknown `attr_*` are dropped. Repeated values keep the **original first** value (`page=2&page=1` keys and renders as page 2 — matching `url.Values.Get`). **Handlers under FPC see this scrubbed `RawQuery`** — a future PDP/CMS query that changes HTML (`?variant=`, preview flags) needs an explicit FilterQuery hook, not an ad-hoc `r.URL.Query()` read. If the attr allowlist cannot be loaded, FPC **BYPASS**es (does not treat “no attrs” as authoritative, which would HIT an unfiltered shell while the URL still shows filters). The loaded attr set is stashed on the request so the listing handler does not fetch it twice on MISS. HIT still reads the allowlist once to build the key (process-level cache is a PR-1046/perf follow-up).
- Tag every cached entry (`SetWithTags`) with the product/category/CMS/page IDs it rendered so tag invalidation can purge precisely. Include **every category ID in the layout tree** (nav / breadcrumbs / subcategory links), not only the viewed category — otherwise `/categories` can omit tags for empty categories shown in chrome. PDPs also tag assigned category IDs via `ListCategoryIDsByProduct` (skipped when FPC is off / no tag bag; a repo that does not implement it logs `storefront.fpc.pdp_category_tags_unavailable` once).
- Best-effort 200s with missing content (content-block or category-nav load failure) still render for shoppers but are **not stored** (`SkipStore` → `BYPASS`).
- When CSP nonces are enabled, HIT responses **rotate** the stored nonce in both HTML and `Content-Security-Policy` so a shared entry never replays a reusable nonce.
- Authenticated FPC responses keep `Cache-Control: no-store` (Phase 10 middleware). Only guest hits/misses set `public, max-age=<remaining TTL>`.

**Invalidation (PR-1046):** `FPCInvalidationSubscriber` listens async for product create/update, price upsert, stock update, category create/update/delete, and CMS page create/update/delete, then `DeleteByTag` on `product:` / `category:` / `page:`. Content-block-only edits have no event yet — use purge-url or clear by tag. Concurrent misses for the same key are coalesced in-process (`MissCoalescer`, ~2s wait then render-anyway); cross-instance locking is not built.

**Config:** `cache.full_page.enabled` defaults **false** (omitting the YAML block keeps that default). With PR-1045 fragments in the default theme, opt in safely via `cache.full_page.enabled: true` / `SHOPANDA_CACHE_FULL_PAGE_ENABLED=true`. Custom themes must use `{{fragment "csrf"}}` (and greeting/cart helpers as needed) or keep personalized bits off allowlisted routes. `ttl` (default `5m`), optional `route_ttl` map, `expose_header` (or `SHOPANDA_DEV_MODE`) for `X-Shopanda-Cache`. When disabled, allowlisted pages render normally (live cart label, display name, CSRF in logout).

## Admin UI styling

The admin SPA (`internal/interfaces/http/admin/dist/`, embedded with `go:embed`) is plain HTML, CSS, and vanilla JS. Phase 16 settled its structure:

- **No CDN.** Pico v2 is vendored as `dist/vendor/pico.min.css` (MIT, license beside it); the page and block body editor uses Squire 2.4.11, vendored as `dist/vendor/squire.js` (MIT, `squire-LICENSE.txt`) and loaded only when one of those forms opens; versions and checksums are in `dist/vendor/README.md` (PR-1960c). `rich_text_editor.js` is the toolbar and gives Squire a paste cleaner that mirrors the CMS allow-list, so DOMPurify is not needed; the server cleans again on save. Icons are a Lucide sprite in `dist/icons.svg` (ISC, `icons-LICENSE.txt`). The admin makes no third-party requests.
- **Tokens first.** `admin.css` starts with scales on `:root` (`--space-*`, `--font-size-*`, `--radius-*`, shell geometry `--admin-header-height`, `--admin-sidebar-width`, `--admin-rail-width`) and color roles on the light selector, with the dark scheme on `:root[data-theme="dark"]`. Pico variables (`--pico-primary`, `--pico-secondary-*`, form elements) map onto those roles. New rules use the role names, not hex values.
- **Density.** The root stays 16px; body text and controls use `--font-size-sm` (14px); inputs, selects, and buttons are 36px (`--admin-control-height`), 28px in table rows.
- **Shared pieces.** `pageHeader(title, actions)` renders the title row; `p.admin-back` is the back link above it; `.admin-table` lists sit on a surface; `refCell` / `customerCell` / `formatDate` / `formatDateTime` render ids, guests, and dates; `.admin-panel` and `.admin-dl` group detail pages.
- **Delete buttons (PR-1906).** A button that deletes, removes or revokes saved data (or resets a saved override to the default) carries `admin-button-danger`: white text on `--danger-button` (`#9f2d2d` light, `#c0392b` dark, both AA with white), a darker `--danger-button-hover`, and the shared focus ring. The confirm dialog's confirm button gets it unless the caller passes `{ danger: false }`. A Remove that only edits an unsaved form (the data is written by that form's Save) stays a normal button. `danger_buttons_test.go` scans `dist/*.js`: a button whose text or `aria-label` starts with Delete, Remove or Revoke must have the class or a listed exception with its reason.
- **Links to other screens (PR-1906b).** A hint that sends the merchant to another screen uses `adminScreenLink(path, opts)` (`admin_screen_link.js`; modules call `ShopandaAdminScreenLink.html` with a fallback). The label comes from the sidebar ("Catalog → Attributes"), so it follows the menu. `opts.suffix` names a section (" → Email"), `opts.fragment` is its `id` on the target page (the router scrolls to `location.hash` once it renders), and `opts.subpath` is a page below the screen. The text stays plain when the sidebar hides the screen or the user lacks the permission in `PERMISSIONS`. `admin_screen_link_node_test.go` fails on a linked path that is not a sidebar entry and on a menu path typed by hand.
- **Wording (PR-1906d).** Visible admin text tells the merchant what to do. It names no other product (Magento, …), no PR numbers or phases, and no internal type, package or layer names (RBAC, L1 / L2, FPC). Technical terms belong only on Operations and Integrations screens, explained, with the technical name in brackets ("This server's memory cache (L1)"). Fields kept in the smallest currency unit say so by example with `ShopandaAdminMoney.minorUnitsExample(currency)` ("1999 = $19.99"); tax rates likewise ("2300 = 23%"). `admin_wording_test.go` scans the string literals of `dist/*.js` and `index.html`, with a short list of exceptions and their reasons.
- **Current page (PR-1906f).** `ShopandaAdminNav.markCurrent(path)` marks exactly one sidebar link `aria-current="page"`: of the links whose path equals the address or is a prefix of it at a `/`, the longest (`currentNavHref`), so Customer Groups is current on its page and Customers is not. A detail page (`/admin/products/123`) marks its list. The current link's group opens.
- **Settings scope wording (PR-1971b).** Pages with field scope badges use `settings_scope_ui.js` (`ShopandaSettingsScope`): `renderSettingsScopeBanner` renders `bannerHTML` (which level is edited) plus `legendHTML` (what **Store override**, **Per language** and unmarked mean); `renderFieldScopeBadge` and `renderFormScopeNote` use `badgeHTML` and `formNoteHTML`. A page without the banner (Tax) puts `legendHTML()` in its scope note. Store records are edited only in the Stores editor; old screen URLs redirect through `ROUTE_REDIRECTS` in `admin.js`.
- **Product grid picker (PR-1918).** To pick many products from a large catalogue, mount `ShopandaProductGridPicker.mount({host, api, base, prefix, actionLabel, danger, emptyText, marked(id), onAction(id), onDone(ok, failed)})` (`product_grid_picker.js`). It pages and filters on the server through `GET /admin/products` (`sku`, `name`, `category_id` / `not_in_category_id`, `include_total=1`), keeps ticks across pages and filters, and runs `onAction` for each ticked id, five at a time; ids whose call fails stay ticked. `base` holds the fixed filters of that grid. `marked(id)` returns a short label (for example "Added") for products already chosen elsewhere; those rows show it and cannot be ticked (PR-1947). The category screen uses two grids (in the category / not in it); the bundle, grouped and linked-parent pickers use one grid each.
- **Leave guard (PR-1972b).** A screen that holds unsaved edits sets `content._leaveGuard` (on `#admin-content`) to a function that returns true while edits are pending. `navigateTo`, back/forward, a scope switch that remounts the screen, and closing the tab then ask before dropping them; `handleRoute` clears the guard for the next screen. Bulk Prices (`bulk_prices_grid.js`, `ShopandaBulkPricesGrid.mount`) uses it: one `GET /admin/prices` per page, edits kept against the loaded values, and one `PUT /admin/prices/batch` for the changed rows (all or nothing; refused rows in `error.details.rows`). Inventory (`inventory_grid.js`, `ShopandaInventoryGrid.mount`, PR-1972c) does the same with `GET /admin/inventory` (sku, product, status, sort) and `PUT /admin/inventory/batch`; each row sends the on hand it loaded, and a row changed since is a 409 naming `current_on_hand`. Customers (`customers_grid.js`, `ShopandaCustomersGrid.mount`, PR-1997b) is a selection grid instead: it uses `ShopandaProductGridPicker`'s paging and tick helpers, and its batch form takes the Change rows from `batch_change_form.js` (`ShopandaBatchChangeForm`: `rowsHTML(fields)`, `readEntries`, `collect`, `bindToggles`), which the product attribute batch (PR-1985) now uses too; a new batch form should pass its field definitions there. Bulk Prices and Inventory are configs over `admin_edit_grid.js` (`ShopandaAdminEditGrid`: filters, selects, sortable columns, paging, change marking, the save bar and the ask before paging); a new one-number edit grid should be one too.
- **List pager (PR-1918h).** `admin_pager.js` (`ShopandaAdminPager`) is the shared pager of the PR-1918b grid standard: `pagerHTML({page, size, total, noun, label, sizes})` renders First / Previous / numbered pages / Next / Last, the row range in a status region and an optional Per page select (without `total`, pass `hasNext` and get First / Previous / Next only). It is laid out as `.admin-pager-start` (Per page) | `.admin-pager-range` | `.admin-pager-pages` (buttons), stacked on small screens, and `total: 0` renders no pager, so an empty list shows only its empty-state row (PR-2151). Since PR-2151b every admin list uses it: `ShopandaProductGridPicker.pagerHTML(state, total, noun, label)` wraps it for `{offset, limit}` states with `PAGE_SIZES`, and `goToPage(state, page, total)` (clamped; `Infinity` is the last page) replaces `step`. Products (`/admin/products?…&include_total=1`), Customers, Bulk prices, Inventory and the product pickers use that; the media picker passes `GET /admin/media`'s `total` when present (First / Previous / Next without it) and has no Per page; Per page is 20, 50, 100 or 200 (`ShopandaProductGridPicker.PAGE_SIZES`, PR-2152): admin grid handlers parse `offset` / `limit` with `httpshared.ParseAdminPagination` (limit up to `httpx.MaxAdminPaginationLimit`, 200; more is cut to 200), the grid repositories accept up to `maxGridLimit` (200) and refuse more, and the Bulk prices and Inventory batches (`pricing.MaxPriceBatchRows`, `inventory.MaxStockBatchRows`) hold a full page. Public and plugin lists keep `ParsePagination` (100); `TestAdminHandlers_UseAdminPagination` names the admin lists that stay at 100 (admin users, store credit), so a new grid handler must use the admin parser; `bind(host, onPage, onSize)` wires it. Storefront Wording uses it; new or reworked lists should too. Reviews (`reviews_grid.js`, `ShopandaReviewsGrid.mount`, PR-1918c) is the first server-paged list on it: `GET /admin/reviews` with `product_id`, `product`, `author`, `status`, `rating`, `sort` and a total, `POST /admin/reviews/batch` (`{review_ids, action}`, all or nothing through the domain transition, refused rows in `error.details.rows`), and the view in the query string (`stateFromQuery` / `stateQuery`, `onState` → `history.replaceState`). Back-in-stock sign-ups (`back_in_stock_admin_ui.js`, `ShopandaBackInStockAdminUI.mount`, PR-1918c2) follows the same shape with `POST /admin/back-in-stock/unsubscribe` and `POST /admin/back-in-stock/export` (`{signup_ids}`) for the selection; filters that hold personal data (email, customer name) stay out of the query string. Orders (`orders_grid.js`, `ShopandaOrdersGrid.mount`, PR-1918d) is a read-only grid: `GET /admin/orders` with `order` (part of the id), `customer` (contact email, account email or name), `status`, `payment_status`, `sort` (`created_at`, `total`, `status`) and a total; rows add `customer_name`, `customer_email` and `payment_status`. The customer search stays out of the query string and out of the audit entry (`customer_filter: true|false`). Returns (`returns_grid.js`, `ShopandaReturnsGrid.mount`, PR-1918d2) has the same shape: `GET /admin/returns` with `order`, `customer` (contact or account email), `status`, `sort` (`created_at` / `-created_at`) and a total; rows add `customer_email`. Transactions (`transactions_grid.js`, `ShopandaTransactionsGrid.mount`, PR-1918d3): `GET /admin/payments` with `order`, `provider_ref`, `method` (all contains), `status`, `sort` (`created_at`, `amount`) and a total; `order_id` still returns one order's payment. No filter there holds personal data, so the whole view is in the query string. Promotions (`promotions_grid.js`, `ShopandaPromotionsGrid.mount`, PR-1918e) adds row ticks and `POST /admin/promotions/batch` (`{promotion_ids, action}` with `activate` / `deactivate`, 1..500, all or nothing, refused rows in `error.details.rows`, audit `promotion.batch`) to `GET /admin/promotions` with `name`, `active`, `window` (`current`, `scheduled`, `expired`), `sort` (`created_at`, `name`, `start_at`, `end_at`) and a total; the screen gets the discount summary from `admin.js` as `discount`. Coupons (`coupons_grid.js`, `ShopandaCouponsGrid.mount`, PR-1918e2) follow the same shape: `GET /admin/coupons` with `code`, `active`, `sort` (`created_at`, `usage_count`) and a total, each row with `promotion_name` from a join, and `POST /admin/coupons/batch` (`{coupon_ids, action}` with `activate`, `deactivate` or `delete`; audit `coupon.batch` with the codes). Vouchers (`vouchers_grid.js`, `ShopandaVouchersGrid.mount`, PR-1918e3) have no batch: `GET /admin/vouchers` takes `code` (after `NormalizeCode`), `email` (order contact or customer email), `status`, `sort` (`issued_at`, `balance`) and returns a total and each row's `email`; with `order_id` or `customer_id` it is still the register list. Code and email stay out of the query string (a code is redeemable); `opts.bindActions` is `admin.js` `bindVoucherActions`. Pages (`pages_grid.js`, `ShopandaPagesGrid.mount`, PR-1918f): `GET /admin/pages` with `title`, `slug` (contains), `active`, `sort` (`updated_at`, `title`) and a total, and `POST /admin/pages/batch` (`{page_ids, action}` with `publish` / `unpublish`; audit `page.batch`). The batch publishes `cms.page.updated` for each page that changed, as a single edit does, so the URL rewrite and page cache listeners need nothing new; a failed sync listener is audited per page (`page.update`) and the batch still succeeds. Content blocks (`blocks_grid.js`, `ShopandaContentBlocksGrid.mount`, PR-1918f2): `GET /admin/content-blocks` with `title` (contains), `type`, `active`, `sort` (`updated_at`, `title`) now answers `{blocks, total, offset, limit}` (it was a bare array; the placements panel reads `data.blocks`), and `POST /admin/content-blocks/batch` (`{block_ids, action}` with `activate` / `deactivate`; audit `content_block.batch`). Block changes publish no event, so neither a single edit nor the batch clears the full-page cache. Media (`media_grid.js`, `ShopandaMediaGrid.mount`, PR-1918f3): `GET /admin/media` adds `type` (`image`, `pdf`, `zip`), `sort` (`created_at`, `filename`, `size`) and a total, and `POST /admin/media/batch` (`{asset_ids, action}` with `delete`, 1..100; audit `media.batch`) checks every file first (all or nothing, refused rows in `error.details.rows`), then deletes them one by one through `Service.Delete`: blobs cannot share a transaction, so a file that fails there gives a 409 with `error.details.deleted_asset_ids`. Delete and the batch also refuse a file used as a store logo or favicon or a hero block image (`Service.WithAssetUses`, `postgres.MediaUsageRepo`; nil fails closed). The screen gets `preview`, `copy` and `confirm` from `admin.js`; uploads call the grid's `reload`. Jobs (`jobs_grid.js`, `ShopandaJobsGrid.mount`, PR-1918g) is the first grid without a total: `GET /admin/jobs` adds `id` (part of the id; a whole UUID is an exact match), `sort` (`id`, `type`, `status`, `attempts`, `run_at`, `created_at`) and answers `has_more` from one extra row (`Service.ListPage`), so the pager gets `hasNext`. `GET /admin/jobs/types` lists the distinct types with a loose index scan, and `POST /admin/jobs/batch` (`{job_ids, action}` with `retry`, 1..500, all or nothing under `FOR UPDATE`; audit `job.batch`) does what Retry does to each job. Both go through the optional `jobs.GridAdmin` port, which the plugin queue wrap forwards like `ReplaceFailed`; Reader and Admin implementations need nothing new. Search reindex runs (`reindex_runs_grid.js`, `ShopandaReindexRunsGrid.mount`, PR-1918g2) is a read-only grid with a total: with the optional `search.RunGridReader` wired (`SearchAdminHandler.WithGrid`), `GET /admin/search/reindex` adds `id`, `scope`, `status` and `sort` (`started_at`, `finished_at`, `status`) and answers `total`, `offset` and `limit`; without it the plain list stays. Inbound idempotency (`idempotency_grid.js`, `ShopandaIdempotencyGrid.mount`, PR-1918g3) is read-only without a total: `GET /admin/integrations/idempotency` adds `key` (contains, case ignored) and `sort` (`created_at`, `-created_at`) through `IdempotencyListFilter.Key` and `Ascending`, and answers `has_more` from one extra row. The audit log (`audit_log_grid.js`, `ShopandaAuditLogGrid.mount`, PR-1918i) is a grid with a total and detail rows: with `AuditLogAdminHandler.WithGrid(reader, config)` (`admin.AuditLogGridReader`: count, facets, admin names), `GET /admin/audit` adds `admin`, `result`, `exclude_reads` (`admin.IsViewAction`), `sort` (`created_at`, `action`, `admin`, `result`) and answers `total`, `time_zone` and `retention_days`, with `admin_name` / `admin_email` per entry; `GET /admin/audit/facets` lists actions and resource types (loose index scans). Date-only filters are days in the shop time zone. The export takes the same filters. PR-1918i2 adds `action_search` (part of the code, or of a label from `adminapp.AuditActionLabel`, resolved to codes with `AuditActionsLabelled`) and `resource` (exact id, or part of a name for `admin.NamedResourceTypes`); entries answer `action_label`, and `resource_exists` / `resource_name` from `AuditLogGridReader.ResourceNames` for `admin.LinkedResourceTypes`, and the facets answer `action_labels`. A new core `AuditAction` needs a label in `audit_labels.go` (`TestAuditActionLabels` fails without one); a new linked type needs its table in the repo and its screen in the grid's `LINKS`. `Auditor.LogAction` stores the context's request id as `metadata.request_id` (unless the details set one) and logs it on `admin.action`.
- **Icon buttons (PR-2159).** `admin_icon_button.js` (`ShopandaAdminIcons`) is the one icon button of the admin: `button(icon, label, {kind, attrs, disabled})` renders a square button with an icon from the sprite (`/admin/icons.svg`), named by `aria-label` and `title`. `label` is plain text and is escaped once; `attrs` is attribute text you have escaped (`data-…`); `kind: "danger"` adds `admin-button-danger`, any other kind is the plain outlined button. The size is the control height (`--admin-control-height`, 36px; `--admin-control-height-sm`, 28px, inside `.admin-table`) and comes from CSS only. `group(html)` wraps neighbouring icon buttons in `.admin-icon-group` (gap `--space-2`). `svg(id)` is the decorative icon alone, and `sortMark(desc)` is the sort direction in a grid header (the sprite arrow, down when `desc`; decorative, since the header's `aria-sort` names the order; PR-2159b). Every admin grid uses it; `TestGridSortMarks_UseSpriteArrows` fails on a text ↑ / ↓ in admin JS. The category and menu trees (`ShopandaTreeDrag.moveButtons(moves, name)`, name now plain text), attribute options, related products and product documents use it; a new reorder or remove button should too. `TestAdminDeleteButtonsAreDanger` also checks that an icon button whose label starts with Delete, Remove or Revoke is `kind: "danger"`.
- **Form layout (PR-2155).** Give an admin form `class="admin-form"` (or a wrapper `div` for a lone search box) and it lays its fields out in columns that scale from `--admin-form-col-min` (15rem) up to an even share of the form's 72rem max width: four or three columns on a wide screen, one on a phone. Fieldsets, sections, hints, actions, buttons, check boxes, text areas and `.admin-form-wide` take a whole row, and a direct `fieldset` lays its own fields out the same way. Put a field and its hint in one `<div class="admin-field">` cell (add `admin-form-wide` when the hint is long). Inputs are capped by kind: numbers and decimal inputs 12rem, other one-line fields and selects 40ch, text areas and hints 75ch; buttons keep their own width. The product page uses it (product form, variants, stock rules, extensions, bundle modes, linked eligibility, downloadable files, related products, category filter). PR-2155b moved the settings screens (and the shipping and payment method editors, plugin settings, store information and addresses) and the catalog and content editors (category, attribute, attribute group, page, block, coupon, promotion), and removed the old two-column list; give a new form the class, never an ID in admin.css. A wrapper `div` whose fields a script fills or hides together (block config fields, the promotion's guided fields) takes `.admin-form-fields` to keep them on the form's columns. A titled panel outside a form is a `section.admin-section`, not an inline `margin-top`. PR-2155c moved every remaining form (orders, shipping zones and rates, customers and customer groups, store credit, stores, webhooks, extension fields, the account, cache, search reindex, site identity, tax rules, the menu editor, email templates, vouchers, assignments, variant extensions). `TestAdminFormLayout_EveryForm` fails on a new `<form>` without `.admin-form`; the only exceptions are the login page, dialogs, the media picker search bar and the two bulk edit tables. A `label.admin-form-wide` gives its one-line input up to 75ch (a long id). A grid column that holds a form needs a `minmax(0, 1fr)` track, or it grows to the form's columns (the order page side column).
- **Page sections (PR-2156).** A titled part of a page is a `section` with an `h3`: `.admin-form-section` inside an `.admin-form` (its fields use the form's columns, and a direct `fieldset` inside it too), `.admin-section` for a panel outside a form that saves on its own. Both draw a rule above the title; the first section of a form has none. An `h4` inside either is sized under the `h3`. The product form builds its sections in `product_form_sections.js` (General, Attribute group, Attributes, Price and tax, Shipping, Media; an empty one is left out); a plugin's core field lands in General, an attribute field in Attributes, or in Attribute group when its group is chosen per product (`meta.attribute_group_per_product`, PR-2157). `product_attribute_groups.js` renders the `attribute_group` select and hides the other per-product groups: their controls are disabled (no browser check) but `collectProductPayload` still sends their values. The panels after the form keep their IDs and come in this order: Variants, Stock rules, Categories, the type sections host, Extensions, Reviews.
- **Shell.** `admin_nav.js` owns the sidebar rail (`localStorage` `shopanda-admin-nav`), collapsible groups (`shopanda-admin-nav-groups`), rail tooltips, and the scope popover; `admin_theme.js` owns the color scheme. Both export pure helpers tested with `node --test` through Go wrappers.
- **Markup hooks.** IDs and `data-*` attributes used by `admin.js` and the `*_test.go` / `*_test.js` suites (`admin-context-*`, `admin-nav-toggle`, `new-*-btn`, panel IDs on order detail) are contracts: keep them when restyling, or migrate the tests in the same change.

## Fragments (ESI-equivalent)

Shopanda has no edge/CDN ESI resolver. PR-1045 provides the same effect at the app level: the cached shell contains an htmx placeholder; the browser fetches a small always-fresh HTML snippet.

**Template helper:** `{{fragment "name"}}` (optional second arg = element id). Storefront registers it via `theme.WithFragment(storefront.FragmentTemplateFunc(…))` alongside slots. Every placeholder **must** ship a skeleton (loading state) — empty holes that pop in after load are not acceptable.

| Name | Endpoint | Skeleton / notes |
| --- | --- | --- |
| `csrf` | `GET /fragments/csrf` | Empty `<input name="csrf_token">`; swaps to the real token |
| `greeting` | `GET /fragments/greeting` | Generic "Account"; signed-in name for authenticated requests |
| `cart-count` | `GET /fragments/cart-count` | `Cart (0)`; also refreshes on `cart-updated` |
| `mini-cart` / `minicart` | `GET /fragments/mini-cart` | "Loading cart…"; `innerHTML` into `.mini-cart-shell`; `hx-trigger` is `intersect` (every time the shell is shown, including reopen), not `load` or `once` |
| `recently-viewed` | `GET /fragments/recently-viewed` | Loading copy; cookie history written on PDP view |

All fragment handlers set `Cache-Control: no-store` (and `/fragments` is on the Phase 10 `CacheControlMiddleware` denylist). Never cache fragment responses.

`nav-disclosure.js` loads from `layout.html` via `Layout.ShellScriptURL`, so replacing `_header.html` keeps it. A child theme that replaces `layout.html` must keep that script tag. The shell refetches on every reveal through `intersect` even when that script is absent, so closing the preview, changing the cart, and opening it again loads the current cart. Vendored htmx 1.9.12 cannot filter `cart-updated` on visibility, so the script refreshes `.mini-cart-shell` on `cart-updated` only while its `<details>` is open. It does not fetch again on the disclosure `toggle`; `intersect` is the reveal request. It closes the account and cart disclosures on Escape or a pointer down outside them. Escape is cancelled only when it starts inside one of those panels. The primary nav disclosure is `open` in the markup, so Home, Products, and categories stay available when the script does not run. Below 641px the script removes `open` after it runs, so a phone can show those links for a moment before that. Without the script, Menu toggles the disclosure and the links stay available.

`listing-filters.js` (PR-1978) loads from `product_list.html` and `category.html`. A click on a link in `.listing-filters`, `.listing-toolbar`, `.pagination`, or `.category-subnav`, and a submit of a `data-range-filter` form, fetch that same URL as a normal page, swap `main#content`, and `history.pushState` the URL; back and forward fetch again. Any failure (network, non-200, redirect, a page without `.listing-layout`) falls back to a normal navigation. The server sends the normal full page, so the full-page cache needs no vary header or extra key. Scripts in the fetched `<main>` are dropped, so a plugin script inside a listing slot runs only on a full load. The filter panel and the facet groups the shopper opened or closed are kept in `sessionStorage` (`shopanda-listing-filters`) and applied after a swap and after a full load; a stored state never closes the panel or a group with a selected value. `range-filter.js` listens on the document so a swapped price form keeps working.

**CSRF fragment is authoritative:** `GET /fragments/csrf` mints a `shopanda_csrf` cookie when missing (same as account/checkout middleware), so logout on allowlisted pages works without first visiting `/account/*`. Authenticated FPC shells still require JavaScript/htmx so the empty skeleton is replaced before logout POST — treat JS as required for signed-in cached chrome.

**Custom themes + FPC:** each logout `<form>` must contain a working htmx hole (`hx-get="/fragments/csrf"`) inside that form. A path string (or hole) elsewhere on the page is not enough — FPC `BYPASS`es. Prefer `Layout.UseFragments` + `{{fragment "csrf"}}` (default theme pattern).

**Wishlist:** the default theme has no wishlist UI — no fragment shipped. Add one the same way as recently-viewed when the theme gains the surface.

### Adding a fragment (worked example: recently viewed)

1. **Data source** — cookie `shopanda_recently_viewed` (URL-escaped product IDs, max 8). Prefer cookies/session for shopper-private lists; do not put this into the FPC body.
2. **Endpoint** — `RecentlyViewedFragment` in `fragment.go`, wrapped with `withFragmentCacheControl`. Optional `?add=<productID>` records a view on the fragment request (so FPC HIT PDPs still update history).
3. **Helper registration** — add the name to `fragmentPaths` / `fragmentSkeletons` in `internal/interfaces/http/storefront/fragment_helper.go` (HTTP adapter owns routes/htmx markup; wire via `theme.WithFragment(storefront.FragmentTemplateFunc(…))`). PDP uses an explicit `hx-get="…?add={{ .Product.ID }}"` so the product id is available on HIT.
4. **Theme placement** — skeleton must be non-empty (see `themes/default/templates/product.html`).
5. **Tests** — assert `Cache-Control: no-store` and that two cookies/sessions produce different HTML when state differs.

**Fragments vs slots:** slots inject plugin HTML at render time into the (possibly cached) page; fragments are always-live per-request holes. See [THEME_SLOTS.md](THEME_SLOTS.md).

## Integrator Platform

**Audience:** agencies and integrators connecting ERP, warehouse, PIM, or custom price/cart rules.

The living spec is [INTEGRATOR_PLATFORM.md](INTEGRATOR_PLATFORM.md) (ports, CSV/ERP seams, precedence). For ordering when several plugins share a seam, start with [PLUGIN_COMPOSITION.md](PLUGIN_COMPOSITION.md). `./app plugins report` prints live registrations.

## Roadmap and Future Work

Phases 1–12 and 14 are **shipped** (Phase 12 still has VAT / configurable / assignment-CSV / linked-parent storefront caveats). **Phase 13 — Plugin Runtime** (owned schema + on-demand sync jobs) is the site-ready gate before a real merchant site.

| Focus | Status |
| --- | --- |
| Integrator platform, merchant discovery, jobs/search/cache | Shipped |
| Product types, visibility, bundle/grouped, linked, downloadable | Shipped with caveats |
| Plugin-owned migrations + on-demand sync enqueue | **Done** (PR-1084–1088) — site-ready gate met |

See [Integrator Platform spec](INTEGRATOR_PLATFORM.md) and [EU Compliance](COMPLIANCE_EU.md). Phase roadmaps and PR specs live on the `dev` branch under `docs/phase-*` (not on `main`).

When extending the platform, keep hexagonal rules: domain ports first, explicit wiring, plugin only when behavior is optional or author-owned.

## Continuous Integration

### Portable contract (run the same checks CI runs)

Vendor YAML is an adapter. The contract lives under [`scripts/ci/`](../../scripts/ci/):

| Script | What it runs |
| --- | --- |
| `scripts/ci/unit.sh` / `make check` | `go mod verify`, `gofmt`, `go vet`, `go test ./...` |
| `scripts/ci/integration.sh` | DSN-gated packages (`SHOPANDA_TEST_DSN`); fails if those tests skip |
| `scripts/ci/govuln.sh` | Pinned `govulncheck` (fail-closed + baseline; path overridable) |
| `scripts/ci/docs-policy.sh` | Product-doc link policy + promote fixture (platform) |

No git hooks are installed by default. Product sites may omit all vendor CI — see [PRODUCT_SITES.md](PRODUCT_SITES.md) and [`ci-samples/`](../../ci-samples/README.md). Product forks: put behaviour on owned paths / hooks (`docs/PRODUCT_OWNED.md`), including `Makefile.product` (root Makefile `-include`s it) — see [PRODUCT_SITES.md — Product-owned convention](PRODUCT_SITES.md#product-owned-convention).

Before opening a PR against **this** repository, run:

```bash
make check
go build ./cmd/api/
```

`go test ./...` includes `TestCacheAdminUI_Node`, which execs `node --test` (Node 18+). Match CI: **Node 22** on `PATH`.

### Shopanda upstream GitHub Actions

PRs targeting `main` / `dev`, and pushes to those branches, run [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml), which shells out to `scripts/ci/*`. Checks:

| Check | What it runs |
| --- | --- |
| **`CI / unit`** | `bash scripts/ci/unit.sh` (installs **Node 22** on the runner) |
| **`CI / integration`** | Postgres 17 + `bash scripts/ci/integration.sh` |
| **`CI / govuln`** | Pinned `govulncheck` + `bash scripts/ci/govuln.sh` |
| **`CI / docs-policy`** | `bash scripts/ci/docs-policy.sh` |
| **`CI / docs-main`** | `main` only — fails if `docs/phase-*` is tracked |

A repository admin must require **`CI / unit`**, **`CI / integration`**, **`CI / govuln`**, and **`CI / docs-policy`** on `main` and `dev`, and **`CI / docs-main`** on `main` only. Do **not** require `docs-main` on `dev`.

### Integration tests (local)

Requires a Postgres 17 instance and `SHOPANDA_TEST_DSN` (see `.env.example`). Example with Docker:

```bash
docker run --rm -d --name shopanda-test-pg \
  -e POSTGRES_USER=shopanda \
  -e POSTGRES_PASSWORD=shopanda \
  -e POSTGRES_DB=shopanda_test \
  -p 5432:5432 \
  postgres:17-alpine

export SHOPANDA_TEST_DSN='postgres://shopanda:shopanda@localhost:5432/shopanda_test?sslmode=disable'
export GOFLAGS=-mod=readonly

# Same gate as CI (requires jq): fails if DSN empty, any test skips, or canaries miss.
bash scripts/ci/integration.sh
```

Repo tests apply root `migrations/` themselves. The script runs `go test -p 1` so packages do not race on `migrate.Run`.

## Supply chain (Dependabot + govulncheck)

### Dependabot

[`.github/dependabot.yml`](../../.github/dependabot.yml) opens weekly PRs for:

| Ecosystem | What it updates |
| --- | --- |
| `gomod` | Go module versions in `go.mod` / `go.sum` |
| `github-actions` | Action pins in `.github/workflows/*` |
| `docker` | Digests / tags in `Dockerfile` (and root dockerfiles Dependabot discovers) |

Review CI on each Dependabot PR before merge. Prefer small, reviewable upgrades over bulk merges.

### govulncheck (fail-closed)

CI job **`CI / govuln`** installs a **pinned** `govulncheck` (`GOVULNCHECK_VERSION` in [`ci.yml`](../../.github/workflows/ci.yml)) and runs [`scripts/ci/govuln.sh`](../../scripts/ci/govuln.sh).

Policy:

- Any vulnerability that affects reachable code fails the job (**fail-closed**).
- Temporary exceptions live in [`GOVULN_BASELINE.md`](../GOVULN_BASELINE.md) with **owner + expiry**; IDs not on that list always fail.
- Prefer upgrading Go / dependencies over extending the baseline.
- Baseline path: `SHOPANDA_GOVULN_BASELINE` or `--baseline PATH` (default `docs/GOVULN_BASELINE.md`).

Local:

```bash
go install golang.org/x/vuln/cmd/govulncheck@v1.7.0   # match GOVULNCHECK_VERSION
make govuln
# or: bash scripts/ci/govuln.sh --baseline docs/GOVULN_BASELINE.md
```

### Confirm fail-closed (do not merge)

To verify CI would catch a newly introduced vuln (throwaway branch only):

1. Add a temporary `require` of a known-vulnerable module version (or pin Go below a fixed stdlib advisory).
2. Run `bash scripts/ci/govuln.sh` — expect a non-zero exit listing an OSV ID not on the baseline.
3. Discard the change; never merge the fixture.

## Practical Advice

When adding an extension, prefer this order:

1. define or reuse the domain port
2. implement the adapter in infrastructure or interfaces
3. wire it explicitly in `main.go`
4. add tests at the adapter boundary
5. only then consider whether the pattern should be generalized into a reusable plugin hook

Shopanda already has real extension points for plugins, events, pipelines, workflows, infrastructure ports, and plugin CLI commands. Plugins register at compile time (`register_products.go` for products, `register_plugins.go` for upstream demos); there is no dynamic plugin discovery.

### Product visibility axes (PR-1055)

Each product stores four **visibility modes** (`auto` | `visible` | `hidden`): catalog, search, individually (PDP), and purchasable. Effective booleans come from `product.Visibility(inputs, opts)`:

- **`auto`** — `AutoBasis` using the product’s `Status` plus facts: quantity &gt; 0, a price row exists (including amount 0), and assigned to ≥ 1 store/view (any assignment, not request-scoped). Category is opt-in via `VisibilityOptions.RequireCategory` (default off).
- **`visible` / `hidden`** — force that axis. `Purchasable=visible` is a sellability override, not display-only.
- Unknown/empty modes fail closed (treat as not visible / not purchasable).

All four axes share one `AutoBasis` when in `auto`. To list OOS/unpriced products while blocking sale, force display axes to `visible` and leave `Purchasable` as `auto` or `hidden`.

Admin product JSON includes `VisibilityModes` and is **writable** (PR-1059): `POST /api/v1/admin/products` / `PUT /api/v1/admin/products/{id}` accept a **partial** `visibility_modes: {catalog, search, individually, purchasable}` (lowercase keys, each `auto|visible|hidden`, every key independently optional). An omitted axis keeps its current/default value — `{"catalog": "hidden"}` alone changes only that axis, on both create and update; `mergeVisibilityModes` applies present fields onto `DefaultVisibilityAxes()` (create) or the product's existing modes (update), then validates. An explicit JSON `null` for an axis (e.g. `{"catalog": null}`) behaves identically to omitting that key — each axis unmarshals into a `*string`, and JSON `null` leaves that pointer `nil` the same as a key that was never sent — so it also keeps the stored/default mode, not an error. Present-but-invalid values 422 via the same `Product.Validate()` path as every other field.

Product CSV (PR-1081) round-trips the four override modes as the exact flat columns `visibility_catalog`, `visibility_search`, `visibility_individually`, `visibility_purchasable` (not a `visibility_*` glob) plus create-only `status` (`draft|active|archived`). Visibility tokens are `auto|visible|hidden`, case-sensitive like `type` / `status`. Empty cells on create are `auto` / `draft`. A non-empty consensus that differs from the stored value on an existing product skips the slug (including new SKUs) — CSV does not update visibility modes or status (admin `PUT` still owns partial merges and lifecycle). Those four visibility headers and `status` are reserved and are not stored as variant attributes; colliding attribute keys are omitted on export. Downloadable + `active` on create is rejected with `DownloadableRequiresFileMessage` (same as admin) — import as draft → `import:downloadable-files` → admin activate. Successful creates publish `catalog.EventProductCreated` (Publish-then-PublishAsync); CLI `import:products` also batch-Triggers created IDs when `ReindexService` is wired.

Per-product download grant overrides (PR-1086) are a separate CSV: `import:downloadable-grant-settings` / `export:downloadable-grant-settings` with columns `product_slug,expiry_days,download_limit`. An empty cell clears that stored override back to the global default. Both cells empty still store a row, matching admin PUT. A slug missing from the file is not deleted. Clear the row with the admin DELETE. The file is validated before a transaction opens. An unknown slug, a product that is not `downloadable`, or a number outside the domain caps saves nothing. Inside the transaction each product row is locked with `SELECT type … FOR UPDATE` before the settings upsert, in product-id order, and the type is checked again. A type that is no longer `downloadable` rolls the file back. A repeated slug is last write wins. An upsert error clears `Applied` and rolls the transaction back. Export reads `downloadable_grant_settings` joined to downloadable products, including draft and archived. A downloadable product with no row is omitted. A row whose product slug is empty fails the export before any CSV byte is written, so the command deletes the temp file and does not publish it. `DownloadableGrantSettingsRepo.Upsert` does not read `products.type`. The production writers are `UpsertSettings` and the CSV import, and both lock the product first. A new caller uses `UpsertSettings`, or takes `SELECT type … FOR UPDATE` in the same transaction before `Upsert`. Admin `PUT` of grant settings locks the product with `SELECT type … FOR UPDATE` in the same transaction as the upsert and rejects the write when that locked type is not `downloadable`. `UpsertSettings` uses the same lock, so a caller that skips the handler cannot insert the row. Leaving `downloadable` and entering `downloadable` both delete any override row in the same transaction as the type write, so a row stored while the product was another type does not become the cap. Migration `123_delete_nondownloadable_grant_settings.sql` deletes rows already stored on a non-downloadable product. Run it only after every serving process rejects a non-downloadable grant-settings PUT: stop the previous `serve` and `worker` processes before `migrate` on this release. A previous process still running can insert a row after that DELETE. These columns do not change grants already issued; the next purchase uses the new expiry and limit. Each successful upsert writes `product.downloadable_grant_settings.put` with the CLI actor, the product id, and both values. Audit failure is logged and does not fail the command. Assignment units stay off CSV.

**Resolved vs. effective.** `ResolveAxis(mode, auto)` is domain-level and ignores product `Status` — a forced-`visible` axis always resolves `true`. That is *not* storefront truth for a non-active product: `LoadMany` (the public gate) is active-only, so a draft/archived product is never served regardless of its forced mode. `catalog.EffectiveAxis(mode, status, auto)` is the public-gate truth (`false` whenever `status != active`); always prefer `Effective` over bare `Resolved` when describing what a merchant will actually see on the storefront.

`GET /api/v1/admin/products/{id}` additionally returns a `visibility` object — informational only, not a gate. `catalog.ExplainAxes(product.VisibilityModes, product.Status, snap.Inputs, opts)` is a **domain** function and returns a struct, `catalog.AxesExplanation{Catalog, Search, Individually, Purchasable AxisExplanation}` (PR-1059 CR — was `map[string]AxisExplanation`); `AxisExplanation` itself has **no JSON tags** (it is a domain type, not an HTTP shape). `snap` comes from `catalog.VisibilityFactsAdminSource.LoadManyAnyStatus` (loads facts regardless of product `Status`, unlike the public `VisibilityFactsSource.LoadMany`, so a draft/archived product's AutoBasis failures can still be explained). `internal/interfaces/http/admin/product_admin.go` owns the wire shape: `newAdminAxisExplanation(exp)` maps each `catalog.AxisExplanation` to an `adminAxisExplanation` DTO with explicit snake_case `json` tags and an always-present `failure_codes` (never `omitempty` — empty is serialized as `[]`, not omitted, so OpenAPI examples and the real wire response match on every axis, forced or auto):

```json
{
  "enforced": true,
  "status": "draft",
  "auto_basis": false,
  "failure_codes": ["status_inactive"],
  "input_failure_codes": [],
  "axes": {
    "catalog": { "mode": "visible", "override": true, "resolved": true, "effective": false, "failure_codes": [] },
    "search": { "mode": "auto", "override": false, "resolved": false, "effective": false, "failure_codes": ["status_inactive"] },
    "individually": { "mode": "auto", "override": false, "resolved": false, "effective": false, "failure_codes": ["status_inactive"] },
    "purchasable": { "mode": "auto", "override": false, "resolved": false, "effective": false, "failure_codes": ["status_inactive"] }
  }
}
```

`enforced` mirrors `catalog.visibility.enforce` (whether the public axis gate is actually live) — `effective` always reports what *would* happen for the current mode/status, whether or not the gate is live; the SPA shows this as a single section-level caption (`"Enforcement off — preview"`), not a per-badge prefix (see below). `failure_codes` (top level) is `catalog.AutoBasisFailureCodes(status, inputs, opts)` — every failing `AutoBasis` condition as a **stable code**, in check order (`status_inactive` → `no_stock` → `no_price` → `no_store_assignment` → `no_category`), not a prose string; `no_store_assignment` is reserved and cannot appear today since every `VisibilityFactsSource` hard-codes `HasStoreAssignment=true` (no product↔store table exists yet). Each axis's `failure_codes` repeats the same list only when that axis is `auto` and `auto_basis` is `false`.

**`input_failure_codes` and the live status preview (PR-1059 CR round 3).** `failure_codes`/`auto_basis` bake in the product's *saved* `status` at fetch time; they go stale the moment a merchant changes the form's status select without saving. `input_failure_codes` is `catalog.AutoBasisInputFailureCodes(snap.Inputs, opts)` — the same list with `AutoBasisCodeStatusInactive` always excluded (stock/price/store/category only), which never changes with the form's status. The admin SPA treats `input_failure_codes` as the source of truth for any *live* recompute: `product_visibility_section.js`'s `deriveAutoBasis(status, inputFailureCodes)` / `deriveFailureCodes(status, inputFailureCodes)` combine a candidate status with `input_failure_codes` client-side — `deriveAutoBasis` is `status === "active" && inputFailureCodes.length === 0`; `deriveFailureCodes` prepends `"status_inactive"` only when `status !== "active"`. `stateFromVisibilityPayload` calls these on load (so the very first render already goes through the same code path, not `payload.auto_basis`/`failure_codes` directly), and `bindStatusChange` calls them again on every `status` select change, re-rendering every axis's badge **and** failure-list content (not just visibility — `updateRowFromMode` now rebuilds the `<li>` items too) from the recomputed values.

The `visibility` key is omitted entirely when no facts source is wired (`ProductAdminHandler.WithVisibilityFacts` not called). A missing snapshot (PR-1059 CR round 3 — previously silently omitted both `visibility` and `visibility_error`) now sets `visibility_error: "product not found in visibility facts"` instead: because `VisibilityFactsRepo`'s facts query joins live product/variant/stock/price rows (no asynchronous "first refresh" step), the only way `FindByID` finds the product but the facts query does not is a concurrent delete between the two reads — a real (if rare) failure worth surfacing, not a "nothing to show yet" pending state. A visibility-facts load error (e.g. the DB call itself fails) also does not 500 the request — it logs a warning and sets `visibility_error: "visibility facts unavailable"` instead, with `visibility` omitted and the product still returned. The SPA distinguishes these two "no `visibility`" cases from a true pre-save create: `visibility_error` set (either message) → an explicit "Visibility facts unavailable — reload to retry" state; no payload and no error → the pending "`<Mode>` — computed after save" state (now reserved for a genuinely not-yet-saved create, since a missing snapshot on an existing product is always an error).

The admin GUI (`product.form` section `id: "visibility"`, registered in `cmd/api/wire_services.go` after `RegisterProductSchemas` — see below) renders four mode selects plus a storefront-facing badge, and, only when an axis is `auto` and `auto_basis` is `false`, the mapped failure-code list under that axis. Badge copy is deliberately short (PR-1059 CR — simplified from the original "Would be …"-prefixed sentences): `Auto — visible` / `Auto — hidden`, `Forced visible`, `Forced visible — not live (product inactive)`, `Forced hidden`. Two section-level captions replace what used to be per-badge noise: `"Enforcement off — preview"` (only when `enforced` is `false`) and `"Preview as of form status (save to persist modes)."` (always, for live state) — the latter because the main form's `status` select has its own `change` listener (`bindStatusChange`) that re-renders every badge/failure-list from the **currently selected** status, not the one the page loaded with, so merchants can preview a pending status change before saving. The badge itself is recomputed client-side on every mode or status change from `{mode, auto_basis, status}` (`effectiveForMode`, mirroring `EffectiveAxis`) — never reused from a stale per-axis `effective` that was only valid for the previously-selected mode/status. Helpers live in `product_visibility_section.js`.

### Admin vs public visibility boundary (PR-1056)

Public product exposure uses **two gates**, not one:

1. **Status scope (PR-1054)** — repository reads are active-only by default; cart uses `ActiveForPurchase`. `AllowProduct` does **not** replace this. Forced `VisibilityModeVisible` still resolves true for draft/archived on the axis gate alone.
2. **Axis gate (PR-1056)** — `catalog.AllowProduct` / `catalog.FilterProducts` keyed by `VisibilitySurface`.

| Surface | Axis | Typical routes |
| --- | --- | --- |
| `catalog` | `VisibleInCatalog` | REST/HTML PLP, category products, sitemap product URLs; GraphQL `products` / `categoryProducts` |
| `search` | `VisibleInSearch` | REST/HTML search + suggest fragments |
| `individually` | `VisibleIndividually` | REST/HTML PDP, variants, reviews (GET+POST), recently-viewed; GraphQL `product` / `productBySlug` |
| `purchasable` | `Purchasable` | cart add/update + checkout (enforced in PR-1058) |

The full audited map (REST + HTML/SSR + fragments + GraphQL root fields, with `EnforceIn` PR-1057 / PR-1058 / PR-1082) is `storefront.PublicProductVisibilityRoutes()`. GraphQL operations use Method `GQL` and the root field name as Path (plugin-registered, not `wire_routes.go`).

### Storefront visibility enforcement (PR-1057)

Axis gates run only when `catalog.visibility.enforce` is true (`SHOPANDA_CATALOG_VISIBILITY_ENFORCE`). Default is **false**: migration 086 left modes at `auto`, and AutoBasis requires qty &gt; 0 plus a price row — enabling without a mode backfill 404s OOS/unpriced PDPs. See RUNBOOK.

When enforce is on, public reads resolve axes with AutoBasis facts from `catalog.VisibilityFactsSource` (`postgres.VisibilityFactsRepo`): active status only, four modes, quantity &gt; 0, price row exists, category assignment. `HasStoreAssignment` is always `true` until a product↔store table exists. Missing snapshots deny. Nil facts (enforce off) skips the axis gate.

| Helper | Use |
| --- | --- |
| `AllowWithFacts` | Single PDP / variant parent / review parent |
| `FilterWithFacts` | Sitemap batch (individually surface — PDP URLs) |
| `FilterIDsWithFacts` | Search hits, suggest `ProductID`s, CMS carousel IDs |
| `ListVisiblePage` | REST PLP / category products — returns `VisiblePage` with opaque `NextAfter` cursor (`NextAfterCursor`); clients pass `?after=`. GraphQL `products` / `categoryProducts` reuse the same helper and return a `ProductConnection` (`items`, `truncated`, `hasMore`, `nextAfter`, `depthLimited`) with `after` resume arg (when set, `offset` is ignored) |

Listing responses include `meta.truncated`, `meta.has_more`, `meta.depth_limited`, and `meta.next_after` (when has_more). The cursor encodes DB offset plus any remaining visible skip so budget stops mid-`offset` do not jump pages. When `after` is set, query `offset` is ignored. Resume with `after`, never by bumping visible `offset`. Past 100k repository rows `depth_limited` is true and `next_after` is omitted (classic `offset` is not capped the same way).

Search and suggest (PR-1079) filter via **indexed** visibility fields when `catalog.visibility.enforce` is on: the handler calls `search.ApplyVisibilityAxisFilter` / `ApplySuggestVisibilityAxisFilter` (`visible_in_search` / `visible_in_catalog`) before `SearchEngine.Search` / `Suggest` — engines do **not** bake visibility into Suggest for every caller. A fail-closed post-filter still runs when enforce is on. Meili visibility **and** `status` filters fail open for missing attrs (`(attr = true OR attr NOT EXISTS)` / `(status = "active" OR status NOT EXISTS)`) until reindex; ordered deploy is migrate → reindex → enable enforce (see DEPLOYMENT.md). Prefer `ListVisiblePage` over post-LIMIT `FilterProducts` for paginated REST catalog listings.

Admin REST (`/api/v1/admin` and `/api/v1/admin/…`) and operator paths (import/export/seed) use `catalog.WithOperatorProductReadScope` (include-non-active + bypass axis gates) so shared helpers that call `AllowProduct` stay consistent with the admin UI.

### GraphQL product read parity (PR-1082)

When `plugins.graphql.enabled` is true, `POST /api/v1/graphql` is a **public, unauthenticated** catalog read surface. It overlaps some admin REST *product* fields (type, modes, composition children) but is **not** an admin API: linked-eligibility allowlists (`linkedEligibleParents` / `linkedEligibleCategories`) stay admin-only under ProductsRead. GraphQL keeps product-state `requiresLinkedParent` (bool) only. No composition/assignment mutations.

| Field | Notes |
| --- | --- |
| `type` | Domain `Product.Type` (`simple` / `virtual` / `bundle` / `grouped` / `configurable` / `downloadable`) |
| `visibilityModes { catalog search individually purchasable }` | Persisted modes (`auto` / `visible` / `hidden`) |
| `requiresLinkedParent` | Bool from the product row (product state; not the admin allowlist) |
| `bundleComponents` | Empty unless `type = bundle`; children batched via `ListByIDs`, gated with `AllowWithFacts` (`Individually`); hidden/missing children omitted; load/facts errors fail the field |
| `groupedMembers` | Empty unless `type = grouped`; same child gating as bundles |
| `products` / `categoryProducts` | `ProductConnection` with `items` + listing meta (`truncated`, `hasMore`, `nextAfter`, `depthLimited`); args `offset`/`limit`/`after` (after supersedes offset) |

Visibility: when `catalog.visibility.enforce` is on, the plugin wires `VisibilityFactsRepo` and gates `product` / `productBySlug` with `AllowWithFacts` (`Individually` → null when denied) and listings with `ListVisiblePage` (`Catalog`). Nil facts / enforce off matches REST (no axis gate). Bundle/grouped list services are attached from DB in plugin Init (reusing the resolver product repo).

### Product read scope (PR-1054)

`catalog.ProductRepository` returns **active** products only unless the caller opts in:

- **Storefront / cart / GraphQL** — default context; draft/archived rows are omitted (`FindBy*` returns `(nil, nil)`; `List` excludes them).
- **Admin REST** — `AdminContextMiddleware` sets `catalog.WithOperatorProductReadScope` on `/api/v1/admin` paths so operators still see drafts and bypass axis gates.
- **Import / export / seed / jobs** — call `catalog.WithOperatorProductReadScope(ctx)` (or set include-non-active + bypass explicitly) before reads that must see the full catalog. Product CSV import and the seed registry set this at entry; new CLI/worker paths must do the same.

`cart.Service.AddItem` rejects non-active products with a validation error regardless of scope.

### Product form type sections (PR-1053)

The product edit form includes a **Type** selector (`product.form` field `type`). Type-specific panels (bundle components, grouped members, linked children, downloadable files) register with:

```go
adminApp.RegisterProductFormSection(registry, admin.FormSection{
    ID: "bundle-components", Title: "Bundle components", Types: []string{"bundle"},
})
```

`RegisterProductFormSection` validates `Types` against `catalog.Type`. Prefer it over raw `RegisterFormSection` for product panels. `RegisterFormSection` still rejects empty/duplicate IDs.

### Bundle composition (PR-1060)

Bundle products (`catalog.TypeBundle`) own rows in `bundle_components` (UUID FKs to `products`; bundle side cascades on delete, component side `RESTRICT` so linked products cannot be deleted until unlinked). Build links with `catalog.NewBundleComponent(bundleID, componentID, quantity)` — `Required` defaults to `true`. Domain rules: `Validate` (quantity 1–9999, non-empty IDs; it does not trim) and `ValidateComposition` (parent `bundle`; component types `simple`, `virtual`, or `downloadable` only). IDs are trimmed in `NewBundleComponent`, `BundleService.Add`, `List`, and `Remove`. `application/catalog.BundleService` `List` loads the parent and rejects non-bundle products; `Add` trims and validates, then locks both product rows (`FOR UPDATE`, sorted id order) and upserts the link in one transaction. After the upsert and before commit, `Add` returns validation when the required-component count exceeds `catalog.MaxBundleRequiredComponents` (50); that error rolls the upsert back. After the lock, either product must be `active` unless the context has `catalog.IncludeNonActiveProducts` (set by `WithOperatorProductReadScope`); otherwise `Add` returns `NotFound`, the same result `List` gets from `FindByID`. `Remove` loads the parent with one `FindByID`, rejects a non-bundle parent, trims ids, and deletes one link. It does not list the composition and does not lock product rows. Postgres: `postgres.BundleComponentRepo` (`WithTx` binds counts and upserts to that transaction; `CountByBundleID` / `CountByComponentID` support admin type-change guards on `ProductAdminHandler.WithBundleComponents`). A payload that includes `type` locks the product and validates against the locked type, including when that value matches the earlier `FindByID`. `CountByBundleID > 0` blocks any target other than `bundle` even if the locked type is not bundle. Updates that omit `type` do not take the lock. It fails closed when the bundle repo or `WithTxStarter` is nil. Admin HTTP is `ProductCompositionAdminHandler` (`GET`/`POST /api/v1/admin/products/{id}/bundle-components`, `DELETE .../bundle-components/{componentId}`). `componentId` is the component product id. List rows are snake_case and include the child `name`, `slug`, and `type`. POST upserts; omitted `required` is true. A non-bundle parent is 422. A missing link on delete is 404. The product form section id is `bundle` (`Types: ["bundle"]`). CSV: `import:bundle-components` / `export:bundle-components` with columns `parent_slug,component_slug,quantity,required` (additive; omit does not delete).

### Grouped membership (PR-1061)

Grouped products (`catalog.TypeGrouped`) own rows in `grouped_members` (UUID FKs to `products` on both sides, both `ON DELETE CASCADE`). There is no quantity and no required flag. Build links with `catalog.NewGroupedMember(groupID, memberID)`. Domain rules: `Validate` (non-empty IDs, no self-link; it does not trim or mutate ids) and `ValidateComposition` (parent `grouped`; member types `simple`, `virtual`, or `downloadable` via `Type.IsGroupedMemberLeafType`, separate from the bundle leaf helper). `ValidateComposition` is service-only. `GroupedMemberRepository.Insert` stays on the port because `GroupedService.Add` calls it, and it does not read product types. The row-gated admin type-change guard is the safety net for a direct insert. IDs are trimmed in `NewGroupedMember` and in `GroupedService` `List`, `Add`, and `Remove`. Membership is display-only: adding or removing a row does not change the member's `Purchasable` result or visibility (PR-1055). A member stays independently purchasable on its own page and may belong to more than one group. Both foreign keys are `ON DELETE CASCADE`: deleting a member SKU silently unlinks it. A future product delete API must not return 422 for that membership. `application/catalog.GroupedService` `List` loads the parent and rejects non-grouped products; `Add` trims and validates, then locks both product rows (`FOR UPDATE`, sorted id order) and insert-ignores the link in one transaction. After the lock, either product must be `active` unless the context has `catalog.IncludeNonActiveProducts` (set by `WithOperatorProductReadScope`); otherwise `Add` returns `NotFound`, matching `List`. `Remove` loads the parent with one `FindByID`, rejects a non-grouped parent, trims ids, and deletes one link (`NotFound` when missing). It does not list the membership and does not lock product rows. Postgres: `postgres.GroupedMemberRepo` (`WithTx` is adapter-only and is not on the domain port; `CountByGroupID` / `CountByMemberID` support admin type-change guards on `ProductAdminHandler.WithGroupedMembers`). A payload that includes `type` locks the product and compares the requested type to the locked row, so a stale `FindByID` cannot skip the guard. Counts are row-gated: `CountByGroupID > 0` blocks any target other than `grouped`, and `CountByBundleID > 0` blocks any target other than `bundle`, even when the locked type does not match those rows. Updates that omit `type` do not take the lock. The fail-closed unwired-repo check is on `ProductAdminHandler`, not `GroupedService`. It fails closed when either composition repo or `WithTxStarter` is nil. Admin HTTP is the same handler (`GET`/`POST /api/v1/admin/products/{id}/grouped-members`, `DELETE .../grouped-members/{memberId}`). POST is insert-ignore. A non-grouped parent is 422. A missing link on delete is 404. The product form section id is `grouped` (`Types: ["grouped"]`). CSV: `import:grouped-members` / `export:grouped-members` with columns `parent_slug,member_slug` (additive).

Configurable products (`catalog.TypeConfigurable`) store shopper-facing choices in `configurable_options` and `configurable_option_values` (PR-1088). An option has a code, a label, and at least one value. Codes are lowercase (`^[a-z][a-z0-9_]{0,63}$`). A product may have at most `catalog.MaxConfigurableOptions` (5) options, and each option at most `catalog.MaxConfigurableOptionValues` (50) values. `ConfigurableOptionService.Replace` locks the product and writes the whole set. An empty set clears the rows. Each replace deletes the previous rows and inserts new UUIDs. The postgres adapter refuses `Replace` unless it is already bound to a transaction, so a constraint error rolls back the delete with the caller's transaction. Code is the stable identity. A label may change. Once a variant is bound to a code, a replace that drops or renames that code is refused until the binding is removed. The binding slice does not cascade the rename and does not warn-and-save. Phase 12 PR-1094 binds a variant with `(product id, option code, value code)` and does not foreign-key these UUIDs. Adding a value to an existing option is allowed while bindings exist. Adding an option, clearing the options, or dropping a bound value is refused. `ProductAdminHandler.WithConfigurableVariantBindings` fails closed on any type change when the repo is nil, and blocks any target other than `configurable` while binding rows exist. A stored option with no values is listed so it can be seen. PUT still requires at least one value per option, so the repair is an empty `options` array or a complete valid set. Admin JSON does not accept or return the ids. The write does not create variants and does not publish `ProductUpdated`. Admin HTTP is `GET` and `PUT /api/v1/admin/products/{id}/configurable-options` (`products.read` / `products.write`). `options` is required on PUT. A missing or null field is 422 and does not clear. There is no product-form section. The product page resolves the bound variant on add (Phase 12 PR-1094). One option is one select. Two or more options are one list of complete bound combinations, so a shopper cannot assemble a set that no variant sells. The page price is that bound price, or "From … to …" when the bound variants differ. A range keeps the 30-day lowest line and uses the range as the current price. That from/to string is in the 30-day line when the line is shown, and beside Add when it is not. With price history wired, the 30-day figure is the lowest prior price among the priced bindings that is below that variant's current price. Without price history the line stays labeled as the reference offer, which is the catalog offer variant's history. A binding with no price in the store currency is left off the list, and add refuses that combination. If those prices cannot be loaded, or the price lister is unwired, the page says not for sale and does not keep the first variant's price. Migration 127 rejects a binding whose product id does not match the variant. The service check remains so the admin write still returns a validation error. Options with no bindings, or a failed option load, show "not for sale" and do not render Add to cart. `NewConfigurableOptionService` requires the binding repository. Phase 13 PR-1094 is a different change. A posted variant id is refused while options exist. A configurable product whose option repository is unwired is refused too. `config_*` fields are resolved only when `product_id` is a configurable product that has options. A multi-option page posts `combination` (`color=red|size=s`). `POST /storefront/cart/items` cannot buy an optioned configurable: it refuses a bare variant id and does not accept option selections. `POST /api/v1/carts/{cartId}/items` is a different API and still accepts a variant id. `ProductAdminHandler.WithConfigurableOptions` fails closed on any type change when the repo is nil, and blocks any target other than `configurable` while option rows exist.

### Linked-product eligibility (PR-1067)

A child product declares which parent products it may later be assigned to. This is catalog-time eligibility, not composition and not instance assignment. Eligibility rows do not change `Purchasable` or visibility. The purchasable gate is `Product.RequiresLinkedParent` (PR-1068). Two scoping mechanisms, OR-combined:

- Explicit parent allowlist: `linked_eligible_parents(child_product_id, parent_product_id)` (UUID FKs to `products`, both `ON DELETE CASCADE`, self-link CHECK). Build with `catalog.NewLinkedEligibleParent(childID, parentID)`.
- Category rule: `linked_eligible_categories(child_product_id, category_id)` (`category_id` is TEXT, matching `categories.id`). The child is eligible for any product assigned to that category via `product_categories`. Membership is exact, not an ancestor walk. Build with `catalog.NewLinkedEligibleCategory(childID, categoryID)`.

Domain `Validate` checks non-empty IDs and rejects a self-parent; it does not trim or mutate ids. There is no type restriction: eligibility is not a product type. IDs are trimmed in the `New*` constructors and in `LinkedEligibilityService` `List*` / `Add*` / `Remove*` / `IsEligible` / `HasRules`. `application/catalog.LinkedEligibilityService` `ListParents` / `ListCategories` load the child through `FindByID` (draft is `NotFound` unless `WithOperatorProductReadScope`). `AddParent` locks both product rows (`FOR UPDATE`, sorted id order) and insert-ignores. `AddCategory` locks the child, requires the category to exist, and insert-ignores (`CategoryRepo` has no `WithTx`; the category read is outside the write transaction — FK `23503` is the concurrent-delete backstop; PR-1073 maps `linked_eligible_categories_category_id_fkey` to `"category not found"`). After the lock, a product must be `active` unless the context has `catalog.IncludeNonActiveProducts`. `Remove*` load the child and delete one row (`NotFound` when missing); they do not lock. `IsEligible` and `HasRules` are join-table predicates: they do not consult product status or visibility. Empty IDs are validation; a self pair (`IsEligible`) is false; missing products or an empty rule set are false, not `NotFound`. A draft child with a matching rule is still `IsEligible`/`HasRules` true. Eligibility is not purchasable and not assignable. After the product is in scope, `IsEligible` only answers whether a parent matches a rule; active/visible still have to be checked on both sides. Postgres: `postgres.LinkedEligibilityRepo` (`WithTx` is adapter-only). Admin HTTP (PR-1073): `GET`/`POST /api/v1/admin/products/{id}/linked-eligible-parents`, `DELETE .../linked-eligible-parents/{parentId}`, and the category equivalents under `linked-eligible-categories` (`products.read` / `products.write`). Concurrent category-delete insert `23503` on `linked_eligible_categories_category_id_fkey` is `"category not found"`. CSV: `import`/`export:linked-eligible-parents` (`child_slug,parent_slug`) and `import`/`export:linked-eligible-categories` (`child_slug,category_slug`) — additive; export uses `ListAll*SlugRows` (joined slug query, no catalog paging). Duplicate CSV rows are insert-ignore at the DB but still count as `Added` (same as composition CSV). Product form section id `linked` (`Types: nil`, shown on every product edit). Admin product form checkbox `requires_linked_parent` on create/update; product CSV column is create-only (empty → false; existing mismatch skips). There is no assignment CSV (Phase 12 PR-1095). Support uses `/admin/sales/assignments` (PR-1071 endpoints).

### Downloadable file attachment (PR-1074)

A `Type=downloadable` product attaches one or more Media domain assets via `downloadable_files(product_id, asset_id, position, label)`. Storage stays on `media.Storage` / `assets`; this table is the product-to-asset join only. Product FK `ON DELETE CASCADE`; asset FK `ON DELETE RESTRICT`. Build with `catalog.NewDownloadableFile(productID, assetID)` (`Position` defaults to 0, empty `Label`). Domain `Validate` checks IDs, position 0–9999, and label length ≤ 200; `ValidateAttachment` requires `TypeDownloadable`.

`application/catalog.DownloadableFileService` `List` loads the product (any type) and returns join rows — it does not reject non-downloadable products. `Attach` locks the product and the asset (`FOR UPDATE`) in the same transaction as the upsert, checks the locked type, and writes the join. Draft products need `WithOperatorProductReadScope` (same as composition). `Remove` deletes the join regardless of product type (404 if the pair is missing); last-file-while-active applies only when type is downloadable and status is active (`DownloadableRequiresFileMessage`). Postgres: `postgres.DownloadableFileRepo` (`WithTx` is adapter-only; `CountByProductID` / `CountByAssetID` support admin guards and media delete). Domain `Validate` trims `Label`.

Admin soft-write (PR-1074): `ProductAdminHandler.WithDownloadableFiles` blocks leaving `downloadable` while rows exist, and rejects Create / Draft→Active / type-change onto Active downloadable when the count is 0. Soft-write takes status from the same `LockTypeAndModes` `FOR UPDATE` as type/pricing/stock/explode so a concurrent Active→Draft is not overwritten from a stale Active FindByID, and the file-check skip uses that locked status — not the pre-lock snapshot. An already-Active file-less downloadable may keep Active for name-only updates; Active→Draft always succeeds. Soft-write on already-Active returns before the nil-guard check; Create / Draft→Active / type-change onto Active with a nil guard still fail closed. Sell path still blocks purchase. `DownloadableFileService.List`/`Remove` are type-agnostic (illicit joins on a non-downloadable are listable/clearable); Attach stays type-gated. Visibility facts set `MissingDownloadableFile` when type is downloadable and the join is empty; after `ResolveAxis` that forces Purchasable false (including `VisibilityModeVisible`). ExplainAxes code `no_downloadable_file` is purchasable-axis only; admin GET exposes `missing_downloadable_file` and the SPA forces purchasable false via `effectiveForMode` / `FAILURE_LABELS.no_downloadable_file` (PR-1068 mirror); forced-visible badge text shows both linked-parent and missing-file reasons when both apply. Cart `WithDownloadableFiles` and checkout `ValidateCartStep.WithDownloadableFiles` reject a zero-file downloadable line and call `RejectRequiredMissingDownloadableFileLeaves` for every bundle (fixed and dynamic) — independent of `catalog.visibility.enforce`, bypass, and a nil facts source. Shared counter shape: `catalogapp.DownloadableFileCounter`. Folding the file-count gate into `RequiredLeafVariants` (so pricing/reserve share one walk) is deferred. `media.Service.Delete` fails closed when the attachment counter is nil, counts as defense-in-depth, deletes the `assets` row first (`RESTRICT` if attached), then the blob; after a successful row delete, blob/thumbnail errors are logged, `EventAssetDeleted` still publishes, and Delete returns nil. `AssetRepo.LockForUpdate` requires a transaction (like `ProductRepo`); `AssetRepo.Delete` maps FK `23503`. Shipping is already false via `Type.RequiresPhysicalShipping` (PR-1050). Admin HTTP / CSV / GUI for attach/replace are PR-1078: `DownloadableFileService` is constructed at serve; routes under `/api/v1/admin/products/{id}/downloadable-files` and `…/downloadable-grant-settings` (`products.read`/`products.write`); CSV `import`/`export:downloadable-files`; form section `downloadable`. `Replace` swaps the join in one TX and retargets `download_grants` by asset id (live+expired; includes bundle-parent units) — not product-scoped. Shared assets (other `downloadable_files` rows for `old_asset_id`) return 422 unless `global_retarget=true` (then every grant on the blob moves). Response surfaces `grants_moved` / `grants_revoked`. Prefer keeping expired rows when UNIQUE allows; expired old rows deleted to free UNIQUE vanish (grant ids gone, no revoke event). Expired new-asset UNIQUE blockers are deleted first; live UNIQUE conflict revokes the old grant and publishes `download.grant.revoked` (notifier required when step 4 revokes — fail closed). Omitted position/label keep the previous join values. Settings GET 404s when the product is missing; settings DELETE is idempotent. Storefront delivery is PR-1077 (below) — still prefer private/non-public ACL for grant blobs so ordinary public media URLs are not a parallel path.

**Tax Meta (PR-1076):** `PricingContext.Meta["tax_classes"]` is `map[string]string` (variantID → class). Cart and checkout call shared `pricing.EnsureTaxClasses` — fill missing keys from `catalog.LineTaxClassCode` (`downloadable` → `"digital"`; `virtual`, grouped, and configurable → `"standard"`; a bundle, exploded or not, is `"digital"` only when every required component is downloadable and there is at least one — optional components are ignored on a non-empty required list, so Required is a tax input; an optional downloadable with no required component fails closed; a missing optional product on that empty required list fails closed; `BundleTaxClass` of an empty slice is still `standard` because that function does not see optional rows and the refuse lives in the component loader; a required child bundle fails closed; a missing or inactive required component fails closed; an exploded bundle uses that same required-component rule on the parent total before the split, and order creation does not tax the leaf lines again — Phase 12 PR-1093); preserve pre-set keys; reject empty/unknown classes; coerce `map[string]interface{}` string values. Rate-table calculator **fails closed** when class is `digital` and no rate exists for `tax_country`, or when a digital row has `Rate == 0` (`tax.MissingRateFailsClosed`; validation error, not 0% VAT — use class `zero` for intentional zero). Migration `108` (required via `shopanda migrate`) + optional seed backfill non-zero `standard` → `digital` via `tax.RateRepository` (`ListByClass` + `CreateIfNotExists`). Migration `125` backfills any still-missing digital twin and installs `tax_rates_mirror_digital`: a non-zero `standard` insert or update creates a missing `digital` row. `Upsert` and `CreateIfNotExists` do not contain that copy; the trigger does. The trigger does not change an existing digital row, including rate 0, and setting standard to 0 or deleting it leaves digital in place. A raw update of a standard row's country or `store_id` creates a digital row for the new key and leaves the old one. A zero-bps standard row does not create digital; a later positive update of that row does, when digital is still missing. Tax settings is Settings → Tax (Phase 12 PR-1091): one save writes that class only, and a non-zero standard save still relies on the migration 125 trigger for a missing digital row. The list flags digital rate 0 and a positive standard rate with no digital row. Class zero is exactly 0. Other classes are 1 to 10000 basis points. A non-empty store id must already exist. Delete removes that one row and leaves the digital twin. Phase 12 PR-1090 and PR-1093 apply that parent rule before the split. Leaf lines are not taxed again. Tax-domain sign-off is Phase 12 PR-1092 and is not a code change. Phase 13 uses PR-1089–1092 for other work. Phase 13 PR-1093 is a different change from Phase 12 PR-1093. Hook overrides that set a non-digital class on a downloadable skip fail-closed — trusted-VAT risk. Checkout place-of-supply is address country; cart may use store country for preview. Domain constants: `tax.TaxClassStandard`, `tax.TaxClassDigital`. **Store default class (PR-1913c):** cart and checkout call `pricing.EnsureTaxClassesWithDefault` with `pricing.StoreDefaultTaxClass(ctx, cfg)` (`tax.DefaultClass`: store `store::<id>::tax.default_class`, then shop-wide, then `standard`; unknown values give `standard`). A filled `standard` becomes that default; `digital` and pre-set keys are unchanged. `EnsureTaxClasses` is the same with default `standard`. **Product class (PR-1913e):** `catalog.Product.TaxClass` (nullable `products.tax_class`, empty = not set; `catalog.NormalizeProductTaxClass`, `catalog.ProductTaxClasses`) reaches pricing as `LineTaxClass.ProductTaxClass`. A pre-set Meta key still wins. Otherwise the product class is used as is, before the type or bundle rule and without the default-class swap. An unknown value is a validation error. `ShelfTaxResolver.ForProducts` uses the same precedence. Search hits carry no class, so storefront listings load it with `catalog.LookupProducts`. Admin create and update take `tax_class`: on update, an omitted field keeps the class and `""` clears it. PR-1913j: product CSV column `tax_class` (create-only, like weight), and the batch edit `POST /api/v1/admin/products/batch-attributes` takes an optional `tax_class` (GET lists `tax_classes`). The batch port is `catalog.ProductAttributeBatchWriter.SetBatch(ctx, ids, catalog.ProductBatchChange{Attributes, TaxClass, AttributeGroup})` (was `SetAttributes`): one UPDATE, `TaxClass` / `AttributeGroup` nil keeps each product's value, `""` stores NULL. PR-2157b adds `attribute_group` to the batch (GET lists `attribute_groups`, the groups a product chooses); the product form, the batch and product CSV share `catalog.ValidateChosenAttributeGroup`. Admin config accepts only a known class (or empty) for `tax.default_class`. **Operator trap:** a plugin `tax.Calculator` (e.g. `taxdemo` flat rate) typically ignores `tax_classes` — class Meta only affects the core rate-table calculator.

### DownloadGrant (PR-1075)

Post-purchase download entitlements live in `download_grants` (not `ProductAssignment`). Columns: `id`, `order_item_id` (opaque `orderID/variantID` via `assignment.UnitID`), `customer_id` (empty for guest orders), `asset_id` (`ON DELETE RESTRICT`), `expires_at`, `download_limit`, `download_count`, `created_at`. UNIQUE `(order_item_id, asset_id)` makes `order.paid` re-delivery idempotent. Domain package: `internal/domain/download` (`DownloadGrant`, `CanDownload` / `RecordDownload` / `Revoke` / `Extend` / `ResetCount`). Sentinels: `ErrExpired`, `ErrExhausted`, `ErrCountConflict` (use `errors.Is`). Revoke sets `expires_at = now` (no separate `revoked_at` column — deferred).

**`order.paid` publishers** (do not subscribe grants to `checkout.completed` — that would grant before Stripe capture):

| Source | When |
| --- | --- |
| `InitiatePaymentStep` | Sync provider success, or `$0` / `payment_skipped` — order moved to `paid` first |
| `payment.completed` webhooks | After payment persist (Stripe + generic) — order moved to `paid` first |
| Late payment revive (PR-1920) | Success webhook for a `failed` payment whose order was failed and could take its stock and store credit back — order `failed → pending → paid`, `OldStatus` = `pending`; `payment.completed` has `OldStatus` = `failed` |
| Admin order status → `paid` | After `UpdateStatus` |
| Integration `ApplyStatus(paid)` | `StatusService` with event bus |

Pending Stripe initiate does **not** publish `order.paid`.

Where money settles, `application/order.PaymentSettler` (PR-1902) moves the order `pending`/`confirmed` → `paid` with a compare-and-set on the stored status (so it and `FailIfPending` never overwrite each other), then publishes `order.paid` with the real previous status as `OldStatus`. An already `paid` order republishes (`OldStatus` = `paid`). A `failed` or `cancelled` order is not changed and gets no event; the settler logs `order.settle_payment.order_not_payable` at error level. An order write error fails the checkout step or returns HTTP 500 from the webhook so the provider retries. A success webhook for a `failed` payment goes to `checkout.LatePayment` (PR-1920) instead: revive or full refund (`payment.refunded`, order stays `failed`). `order.paid` / `payment.refunded` handlers must stay idempotent. Core subscribes `refund.RevokeOnFullRefund` to `payment.refunded` (PR-1925): a full refund revokes the order's download grants and voids its unused vouchers; the grant and voucher issuers then refuse the order.

`application/download.Issuer` is subscribed to `order.EventOrderPaid` (async, alongside notification). It refuses unpaid orders unless payable is 0 and there is no payment row (payment skipped). For each line: `TypeDownloadable` → list files and issue one grant per asset; missing variant/product or zero files **fails the handler** (no warn-and-skip). Non-exploded `TypeBundle` parents walk **required** downloadable leaves (one level, same shape as `RejectRequiredMissingDownloadableFileLeaves`) and issue under the parent `order_item_id`; nil components fail closed. Optional components, nested bundles, and grouped members are out of scope. All inserts for one order share a transaction (`WithTx`); `download.grant.issued` publishes only after Commit. Limit = resolved default × line quantity (× component qty for leaves), capped at 10000. `IssueIdempotent`: existing row (any state, including revoked) → return unchanged (`existed=true`) — paid redelivery must not resurrect. Support re-issue is `Service.Reissue` via admin HTTP `POST …/download-grants/{id}/reissue` (`downloads.write`, PR-1078): one TX with row lock, `expires_at` strictly after now, Extend then CAS `ResetCount` when requested (lower limit applied only after count is 0), publishes `download.grant.reissued`. Webhooks / admin / `ApplyStatus` / `$0` initiate **republish `order.paid`** on already-completed/already-paid retries; publish failure after money persist is logged/swallowed so heal retries work. Order confirmation email dedupe uses `notification_dedupe` UNIQUE `(subject_key, kind)` (kind `order_confirmed`) claimed as `pending` before enqueue and marked `completed` after success so SQS/RabbitMQ cannot double-send on republish; stable job id remains a secondary guard on Postgres queues. Enqueue failure deletes the pending claim so a later paid signal can retry; only stale pending rows are reclaimable. Global defaults: `catalog.downloadable.default_expiry` (≤ 3650d) and `default_download_limit` (1–10000; explicit `0` rejected). `ListByCustomer("")` is validation — list guests by `ListByOrderItem` until guest rebind. Returns approve/refund revokes grants for return lines in the same TX as assignment revoke; partial qty on lines that already have grants is rejected. `media.Service.Delete` counts **live** grants (`expires_at > now`) separately from `downloadable_files` attachments (nil grant counter fails closed). Events: `download.grant.issued`, `download.grant.revoked`, `download.grant.reissued` (all three are in `domain/webhook.SupportedEvents` for outbound webhook subscription). No durable outbox — UNIQUE + republish heal paths are the recovery.

### Storefront download delivery (PR-1077)

Customers download through the grant gate, not through permanent media URLs:

| Method | Path | Auth |
| --- | --- | --- |
| POST | `/api/v1/account/downloads/{grantID}` | `RequireAuth` (Bearer and/or session cookie; same as other `/api/v1/account/*`) |

**POST, not GET** — delivery increments `download_count` and must not be triggered by prefetch/probes.

Flow: `PrepareDelivery` (ownership + `CanDownload`, no count change) → load Media asset → prove object exists → deliver → `ClaimDelivery` (ownership-checked atomic `download_count + 1`) → **302** or stream. Never return `storage.URL()`.

- **SignedURLStorage** (localfs and S3): `Head(ctx, path)` then short-lived `SignedURL` (`SignURLOptions` with ~60s TTL capped to remaining grant expiry; response overrides `Cache-Control: private, no-store` + `Content-Disposition: attachment`) → **302**. Local HMAC GET streams via `Open` + `http.ServeContent` (client disconnect stops the body write). This is the storefront grant path when the backend implements signed URLs — including localfs after PR-1090.
- **ReadableStorage only** (backends without signed URLs): `Read(ctx, path)` loads bytes then streams the response. `ctx` must be non-nil; cancellation is cooperative between I/O. Callers treat `context.Canceled` / `DeadlineExceeded` as client-gone (no Internal 500). localfs also implements `ReadableStorage` for admin invoice PDF reload and product wrappers — that path is not the local grant download hot path.

Presign/Head failures return **500** with a stable message (cause logged) and **do not** increment. Missing blob → **404**, no increment. Wrong owner / guest → **403**. Missing grant → **404**. Expired / exhausted → **422**. Concurrent last-slot race → **409**.

**Private download prefix:** upload with form field `private_download=true` (or `1`) so the asset lands under `private/downloads/{assetID}/…`. S3 `Save` then sets `Cache-Control: private, no-store` and skips public ACL. Admin SPA media library checkbox sends `private_download=1`. **`DownloadableFileService.Attach` rejects** assets whose path is not under `private/downloads/` so public `uploads/` objects cannot become **new** grant targets.

**Signed Location allowlist:** `s3store.Storage.SignedURLHosts()` lists hosts the SDK actually presigns against — `s3.{region}.amazonaws.com` and `{bucket}.s3.{region}.amazonaws.com` for production AWS (empty Endpoint), or the custom endpoint host for MinIO. CDN `BaseURL` is for public `URL()` only and is not treated as a required/only presign host.

**Residual risk (honest):** product-image uploads still go under `uploads/` with public long-cache headers (by design). New Attach is prefix-gated (cannot re-attach public). Legacy `uploads/` joins remain **deliverable** until re-uploaded under `private/downloads/` and re-linked. Keep `private/downloads/` off public `/media` aliases. Admin grant list/revoke/re-issue is PR-1078 (`downloads.read`/`downloads.write` on order/customer detail and `/api/v1/admin/download-grants`). Replace with `global_retarget=true` moves **every** grant on the shared blob (including other products' order lines) — there is no product-scoped grant rewrite. Guest grant rebind on `LinkToCustomer` remains deferred.

### RequiresLinkedParent purchasability gate (PR-1068)

`catalog.Product.RequiresLinkedParent` is an explicit boolean (migration `097`, default false). It is not derived from `HasRules`. `NewProduct` sets it false. `Validate` does not restrict it by type.

When the flag is true and `catalog.AssignmentContext` is empty, the **purchasable** axis is false after `ResolveAxis`. `VisibilityModeVisible` does not override that. Catalog, search, and individually are unchanged. A non-empty context is a trimmed `ParentProductID` or `Deferred: true`. `AssignmentContextFrom` returns empty when the value is missing. `ResolvePurchaseAssignment` prefers a stored cart-line context, then the request. `LinkedParentBlocksPurchase` is the single predicate used by axis resolve, cart, checkout, required bundle leaves, and `BundleService.Add`.

`Deferred: true`, a non-whitespace parent product id, or a non-whitespace parent unit id leaves the gate. When a parent product or unit is present, cart and checkout call `assignment.Flow.CheckPurchase` (`IsEligible`, and ownership when a unit is named). Storefront must not set `Deferred` on every request or the flag is a no-op.

`VisibilitySnapshot.RequiresLinkedParent` is loaded with the facts row and copied onto inputs at resolve. `AllowWithFacts`, `FilterWithFacts`, `FilterIDsWithFacts`, and `ListVisiblePage` copy `AssignmentContextFrom(ctx)` before that resolve. The code `requires_linked_parent` is attached only to the purchasable axis in `ExplainAxes`. It is not an `AutoBasis` code. The admin purchasable badge reads `visibility.requires_linked_parent` and that axis code.

Cart `ensureVariantPurchasable` and checkout `ValidateCartStep` enforce the same rule after the active check (and, in cart, after the grouped-parent check). They resolve assignment from the line first, then the request. A visibility bypass and a nil facts source do not skip it. Add stamps a non-empty request context onto the line. Guest claim keeps a stamped line and drops an unstamped one. Required bundle leaves are rejected with the same message. The default product page shows the same Assign later / owned-card choice when the product is flagged, and when an unflagged bundle has one required flagged leaf (PR-1087). That form uses the page product id and does not post `assignment_parent_product_id`. An owned card for that leaf must be eligible for the leaf. A kit-level `assignment_parent_unit_id` is still refused when more than one required leaf is flagged (`RequiredFlaggedLeafIDs` plus `RejectMultiLeafParentUnit`). Phase 12 PR-1096 is still open. When it lands, an exploded kit posts `assignment_leaf_deferred_<product id>` or `assignment_leaf_unit_<product id>` for each of those tickets. JSON `assignment_leaves` uses `defer` or a unit id. Phase 13 PR-1096 is a different change. The cart line stores that map, and order creation writes each exploded ticket with its own choice. A kit that stays one order line is still Assign later only. Whole-kit Assign later stays valid. The create_order check still runs when validate was skipped or the kit gained another flagged leaf after the line was stamped. An optional leaf does not show the choice. A missing bundle-component repository leaves the old form. The gate does not use `HookCartAddItemBefore`.

Admin `POST` / `PUT /api/v1/admin/products` accept `requires_linked_parent` (`*bool`). Omit on create stores false. Omit on update keeps the stored value. The product JSON field is `RequiresLinkedParent`. Product CSV imports/exports `requires_linked_parent` (create-only; existing mismatch skips). GraphQL exposes `requiresLinkedParent` read-only (PR-1082) and does not mutate it. No config key.

### ProductAssignment instance domain (PR-1069)

`assignment.ProductAssignment` binds one purchased/issued child unit to one purchased parent unit. This is instance-level, not catalog eligibility (PR-1067) and not the purchase-time `catalog.AssignmentContext` hint (PR-1068). An `unassigned` unit is not the same as "not purchasable" — purchasability is still `RequiresLinkedParent` evaluated before purchase.

Table `product_assignments(id, parent_order_item_id, child_order_item_id, status, created_at, revoked_at, forced_at, forced_reason)`. `forced_at` and `forced_reason` are null except when an operator force-binds (migration `102`). Migration `103` checks `char_length(forced_reason) <= 500` when `forced_reason` is not null. Unit ids are opaque TEXT. Cart-time and post-purchase mint `assignment.UnitID(orderID, variantID)` (`orderID + "/" + variantID`) — one unit per order line. They are not FKs — `order_items` has composite PK `(order_id, variant_id)` and no unique id. `CanonicalUnitID` lowercases the order UUID and leaves the variant id as written.

State machine: `unassigned → assigned → revoked`, or `unassigned → revoked` when a never-assigned unit is released (cancel/return before anyone assigns it). Revoke is not a delete. A revoked row stays; reassignment inserts a new `assigned` record, it does not resurrect the revoked one. A revoked never-assigned row keeps a null parent so `CurrentByChild` is not "still live." `NewUnassigned` / `CreateUnassigned` is the post-purchase default (no target yet). `NewAssigned` / `CreateAssigned` is the cart-time path (skips `unassigned`). `Assign` is only `unassigned → assigned`. `Revoke` is `assigned → revoked` or `unassigned → revoked`. At most one current (`unassigned` or `assigned`) row per child (partial unique index). Domain `Validate` does not trim; `New*`, `Assign`, and `application/assignment.Service` trim. `Validate` rejects an empty child, a missing parent on assigned, and a self-bind. `NewAssigned` and `Assign` are the only parent writers; `storedParent` plus `Update` writes `parent_order_item_id` only on `unassigned → assigned`. Any other parent rewrite is validation and is not written. `storedStatus` plus `Update ... WHERE status = storedStatus` is the same optimistic write as returns (`ErrStatusConflict`). `FindByID` rejects a non-UUID as validation. `WithTx` is postgres-only. `application/assignment.Flow` is the PR-1070 path: `CheckPurchase` (eligibility + ownership when a parent is present), `RecordPurchase` on checkout (`CreateAssigned` when a parent unit is selected, otherwise `CreateUnassigned`), and `AssignOwned` for self-service. HTTP writers are cart add (`assignment_parent_product_id`, `assignment_parent_unit_id`, `assignment_deferred`) and `POST /api/v1/account/assignments`. The state-model service still does not load order lines or call `IsEligible`. `ListByParent` reads rows for one parent unit. Admin HTTP is PR-1071 (below).

### Assignment flow (PR-1070)

Cart lines persist parent product, parent unit, and deferred (migration `100`). `AssignmentContext.Empty` is false when any of those is set. A guest may defer or name a parent product; naming a parent unit requires sign-in and ownership of that order line. Ownership is a completed payment or payable 0 (store credit / skipped payment). In-flight pending payments are not listed or bindable. `CreateOrderStep` writes assignments only through `Flow.RecordPurchase` and fails closed unless the order and assignment share one transaction. Checkout failure after the order exists uses `FailIfPending` so a confirmed or cancelled order is not overwritten. When `FailIfPending` actually transitions pending→failed it publishes `order.failed` (so merchants that already received mid-checkout `order.created` get a follow-up); a sync publish error is logged and does not skip credit restore or revoke. A failed unpaid order restores redeemed store credit via `storecredit.Restore` (no issuance cap), including when the order is already failed, and publishes `checkout.unpaid_failed` so that restore can be retried with `checkout:payment-failed:{orderID}`. An accepted pending Stripe payment or a synchronous approve recorded before `UpdateStatus` is not failed or refunded from compensation — the webhook or completed payment settles it. `AssignOwned` and `ListOwnedParents` resolve required linked leaves the same way checkout does. Unit ids are rebuilt with `CanonicalUnitID` before lookup and write. A declined card or a provider error after `Create` also revoke. One `payment.failed` handler fails a still-pending order, restores `StoreCreditApplied` with `checkout:payment-failed:{orderID}` (no issuance cap), then revokes. A publish error returns 500; a retry on an already-failed payment publishes again so fail / credit / revoke can finish. Duplicate exploded leaves collapse to one unit. Exploded bundles record each required leaf that has `RequiresLinkedParent`; a non-exploded bundle is one unit and eligibility still uses those leaf product ids. An `unassigned` purchased unit is not “not purchasable” — that flag is still `RequiresLinkedParent` before purchase. Same-order card+ticket uses deferred at cart time, then post-purchase assign once both units exist.

### Admin assignment API (PR-1071)

Operators list and correct instance assignments without SQL. Unit ids are `orderID/variantID` and contain `/`, so the list and current reads take them as query parameters.

| Method | Path | Permission |
| --- | --- | --- |
| GET | `/api/v1/admin/assignments?parent_unit_id=` | `assignments.read` |
| GET | `/api/v1/admin/assignments/current?child_unit_id=` | `assignments.read` |
| POST | `/api/v1/admin/assignments` | `assignments.write` |
| POST | `/api/v1/admin/assignments/{id}/revoke` | `assignments.write` |

`assignments.read` and `assignments.write` are on Admin, Manager, and Support. Editor has neither. Support can correct a binding without `products.write`. Migration `101` backfills those rows; compiled defaults alone are not enough after `InitEffectivePermissions`.

`ListByParent` canonicalizes the parent unit id (order UUID lowercased, variant unchanged). The default `status` is `assigned` (the card). `status=revoked` and `status=all` are optional. `limit` defaults to 100 and is capped at 100. `offset` skips matches after that filter. Status, limit, and offset are pushed into the `product_assignments_parent` read. The query fetches `limit+1` and the body returns `has_more`. Unassigned rows have a null parent and are omitted. `CurrentByChild` and `ListByChild` also canonicalize the child unit id. Current is the live row, or null.

`Flow.AdminAssign` rejects a non-UUID order part before the order read and lowercases a UUID order id so it hits the existing row. PostgreSQL `22P02` from an order or variant id lookup is validation on those postgres adapters. The order and the order line must exist. The product id comes from that line's catalog variant. A missing catalog variant is `assignment child catalog variant was not found` (or the parent equivalent), not "unit was not found". A new row requires `RequiresLinkedParent` or a required linked leaf. An existing unassigned row may be assigned without that flag; eligibility then uses the product id on the order line. A live assigned row is 409. Cancelled, failed, and unpaid orders are 422 unless `force` is true and `reason` is non-empty. `reason` is at most 500 characters (`assignment.MaxForcedReasonLen`). HTTP returns 422 for that length only when `force` is true; a long reason with `force` false is not stored and is not a 422. `SetForced` enforces that rune cap. `Validate` does not, so a longer stored reason can still be scanned. Migration `103` checks `char_length(forced_reason) <= 500` when the reason is not null. Customer id is reported and is not an ownership check. A new insert is 201. Unassigned → assigned is 200. A new row with no linked-parent product and no linked leaf is rejected before eligibility. `parentEligibleForLeaves` still returns false for an empty id list. `force: true` writes `forced_at` and `forced_reason` only when the child or the parent is not bindable. `force` on an already-bindable pair is 422 `force not applicable` and does not store the override.

List, current, and revoke JSON include `child_customer_id`, `child_order_status`, `child_payment_status`, `parent_customer_id`, `parent_order_status`, `parent_payment_status`, and `forced`. Those order fields are a live read (`OrderRepository.FindByIDs` when the adapter implements it, otherwise one `FindByID` per order). `FactsForUnits` lowercases a UUID order id before the order lookup and keys its result by `CanonicalUnitID`, so an uppercase order id hits the lowercase `o.ID` and callers look up the canonical unit id. A cancelled or unpaid unit stays visible after the bind. `forced` and `forced_at` come from the row. The stored `forced_reason` is returned as `reason` only when the row was force-bound. The response does not also emit `forced_reason`. If the fact read fails, list, current, and revoke still return 200 with the assignment rows and empty fact fields, and log `admin.assignment.facts_failed` with `route` (`list`, `current`, or `revoke`) and `error`. List logs that once, with `count` set to the row count. `assignment_id` is included when that read is a single row. A failed fact read does not undo a revoke.

Revoke is `Service.Revoke`. An already-revoked id is 200 with the same body, including those live facts, and does not write another `assignment.revoke` audit entry. The row stays, including force columns.

Create uses the same assignment JSON. The request field is `reason`. Create and a first revoke audit `assignment.create` and `assignment.revoke`. A failed create uses the attempted child unit id as the audit resource id. `ListByChild` still returns the full child history with no limit; a page cap is a follow-up if that read is exposed over HTTP.

### Returns and ProductAssignment (PR-1072)

Ticket (child) order lines stay independently returnable through the existing Returns/RMA service — returning a ticket does not add or remove the card's order line. `returns.Service` is wired with `WithAssignmentFlow`; `assignment.Flow` gets `WithOpenReturnChecker(returnService)`.

**Revoke (Approve / Refund).** Domain status transition runs first in memory. Then revoke + return `Update` share one DB transaction (`Flow.WithTx` + returns `WithTx`). Wrong-status calls never revoke. On commit, returns publishes `assignment.revoked` with reason `return_approved` or `return_refunded`. `RequestReturn` does not revoke. Missing assignment rows are skipped; Refund revoke is idempotent.

**Parent gate.** Returning a parent that still has live assigned children **not also on this RMA** is blocked at `RequestReturn`, `Approve`, `Receive`, and `Refund` via `Flow.AssertParentReturnable`. Children that are themselves lines on the current request are skipped (same-order "return card and its tickets"). Message: `cannot return a parent unit that still has assigned children; revoke or return those children first (required: <child unit ids>)`. Cascade-revoke and warn-only were rejected.

**Return quantities (PR-1923).** `RequestReturn` checks quantities early for a fast error, then re-checks them inside the transaction that saves the return, after `SELECT 1 FROM orders … FOR NO KEY UPDATE` on the order row (`ReturnRepo.LockOrderForReturns`). Returns that still hold units (not rejected or cancelled) count; the refund share of each line is computed again under that lock. Return requests of one order therefore run one at a time; the order lock is taken before the per-unit advisory locks.

**Assign / purchase while RMA open or refunded.** `AssignOwned`, `AdminAssign`, `CheckPurchase`, and `RecordPurchase` call `AssertNotOnOpenReturn` for the parent unit (and the child when it already exists). Checkout stamping a new ticket onto a card that is on an open or refunded RMA is refused the same way as post-purchase assign. `ListOwnedParents` omits those parents so account assign UI does not offer a 422 card. Blocking statuses are `requested` / `approved` / `received` / `refunded` (rejected/cancelled do not block). Message: `cannot assign a unit that is on an open or refunded return`. Assign writes take the same per-unit advisory locks as return create/approve/refund and recheck immediately before Insert/Update in that TX.

**ReturnableLines.** Candidate lines are filtered iteratively: a parent stays only when every live assigned child is also still in the remaining same-order set (same-RMA skip shrinks as blocked children drop). Storefronts that select the card **must** include those ticket lines on the same `RequestReturn`; card-only submit still 422s with the required child unit ids. Cross-order assigned tickets hide the card (and any same-order parent that depended on a blocked mid child).

Nil assignment flow skips the hooks (tests). Admin GUI: `/admin/sales/assignments` (parent-unit list, child-unit current, assign/revoke). There is no assignment CSV (Phase 12 PR-1095). A file would invent order units.

### Bundle and grouped pricing (PR-1062)

`catalog.PricingMode` is `fixed` or `dynamic`. `NewProduct` defaults to `fixed`. `dynamic` is valid only when `Type` is `bundle`. Admin create/update accept `pricing_mode`. An explicit `dynamic` token on any other type is 422. Omitting the field coerces a non-bundle to `fixed`, including a type change off bundle; that path locks the row and re-reads `pricing_mode` before applying the default. A payload that omits `type` but sends `pricing_mode` takes the same lock. Unknown tokens are rejected. Setting dynamic while any variant still has a price row is 422 (`remove bundle prices before enabling dynamic pricing`). That check returns 500 when the variant or price repository is unwired. A create with both repositories wired and no variants yet succeeds; an empty product id skips the row scan once the repositories are confirmed. The bundle product-form section sends `pricing_mode`, `stock_mode`, and `explode_order_lines` on create and update when type is bundle, and omits them otherwise. Product CSV has those columns after `type`. Empty cells default to `fixed` / `fixed` / `false` on create. A non-empty value that does not match an existing product is an error and that slug is skipped; CSV does not update modes (the admin PUT still owns the lock and the own-price/own-stock checks). Attribute columns named `pricing_mode`, `stock_mode`, `explode_order_lines`, `requires_linked_parent`, `status`, `visibility_catalog`, `visibility_search`, `visibility_individually`, `visibility_purchasable`, `has_weight`, `weight_kg`, `variant_weight_kg`, `weight_lb`, `variant_weight_lb`, `image_url`, `gallery_images`, `upsells`, `cross_sells`, `documents`, or `track_stock` are reserved and are not stored as variant attributes (exact names — not a `visibility_*` glob). The weight columns (PR-2130) are kg via `catalog.ParseWeightKg` / `FormatWeightKg`, or lb via `catalog.ParseWeightLb` / `FormatWeightLb` (PR-2215; `ProductExporter.WithWeightUnit("lb")` writes the lb columns); `has_weight` and `weight_kg` follow the create-only slug consensus, `variant_weight_kg` sets `Variant.WeightGrams` on each new variant. The image columns (PR-2131) fill the product attributes `image_url` + `image_asset_id` and `gallery_images` (`catalog.ProductGalleryImages` / `GalleryAttrValue`); `ProductImporter.WithImageResolver` matches each URL to its asset (`media.URLResolver`: storage URL prefix → `AssetRepo.FindByPath`, private paths refused). Without a resolver, rows that set those columns fail. `upsells` / `cross_sells` (PR-2132) are related product slugs: `ProductImporter.WithRelations` (a `ProductRelationRepository` subset) checks every slug is in the shop or the file, compares an existing product's stored lists, and calls `ReplaceRelated` for created products after the whole file is written; `ProductExporter.WithRelations` writes them from `ListRelatedForProducts`. `documents` (PR-1962c3) is `URL::Title|URL…`: `ProductImporter.WithDocuments(store, resolver)` matches each URL with `media.URLResolver.ResolveDocumentURL` (public PDFs only), checks the list with `catalog.NormalizeProductDocuments`, compares an existing product's stored list (files and default titles, `catalog.CSVDocumentTitle`), and calls `ReplaceDocuments` for created products after the whole file is written; `ProductExporter.WithDocuments` writes them from `ProductDocuments.List`. Titles per language are not in CSV. `track_stock` (PR-1982d) is `on`, `off` or empty (`inventory.TrackStockMode`, any case): `ProductImporter.WithStockSettings` (a `ProductStockSettingsRepository` subset) compares an existing product's stored choice and, for created products, reads their stored settings and saves them with `TrackStock` set after the whole file is written; without it, rows that set the column fail. `ProductExporter.WithStockSettings` writes the stored choice from one `ListProductStockSettings` call. Visibility + status ship in product CSV as of PR-1081 (create-only; empty → `auto` / `draft`). Assignment units have no CSV (Phase 12 PR-1095). `downloadable_grant_settings` shipped in PR-1086.

`pricing.ResolveUnitPrice` is the only base-price lookup. `BasePriceStep` (step name stays `base`) and `cart.Service` lookup both call it, so a cart add and a later recalculate cannot disagree. `cart.NewService` requires prices, variants, products, and bundle components and panics if any is nil. `cmd/api` passes those same repos to `NewBasePriceStep`. `NewBasePriceStep` panics if any of those is nil. `NewBasePriceStepLegacy` is a stored-row test helper and is not used in production. Cart add memoizes resolver results for the request, keyed by variant, currency, and store. For a dynamic bundle, `ensureVariantPurchasable` calls the resolver with the cart currency after status and visibility; a failed resolve is a validation error.

- **fixed** (and any non-bundle except grouped): the variant's price row, store scope then global.
- **dynamic bundle**: sum of required components only. Each required component must be an active leaf (`simple`, `virtual`, or `downloadable`; operator scope may include non-active) with exactly one variant; that variant's price (store then global) is multiplied by `component.Quantity`. Amount 0 is a valid sum. An empty required set is an error. More than `catalog.MaxBundleRequiredComponents` (50) required components is an error. Optional components are ignored. The sum is not written to `prices` or `price_history`. Admin price PUT locks the product (`SELECT type, pricing_mode FOR UPDATE`) and upserts the price in that transaction, so the grouped and dynamic rejections use the locked row. CSV price import and the product update that enables dynamic reject an own row. The product update fails closed when those reads are unwired. Price indication skips a stored price when the mode is dynamic. JSON-LD emits no Offer for that mode, including a stock-only Offer, until a follow-up wires this resolver into those surfaces.
- **grouped**: not purchasable. Cart add fails with `grouped products are not purchasable` before price lookup, even when a stale price row exists. Price resolution, the admin price PUT, and the CSV price importer also reject the parent. Price a member product instead.

Admin price PUT (`ProductPriceAdminHandler.Update`) requires `WithHistory`. The snapshot is recorded with `WithTx` on the same transaction as the upsert. A nil history repository, or one that does not implement `WithTx`, fails the PUT closed and does not commit the price. `cmd/api` passes `repos.priceHistoryRepo`.

Listing `HasPrice` for a dynamic bundle is true only when the required count is between 1 and 50 and every required component is an active leaf with exactly one variant and a global price row (`store_id` empty; amount 0 counts). The flag is currency-agnostic: a global USD row counts for PLP, a store-only row does not. It does not match `ResolveUnitPrice` on currency. AddItem resolves the dynamic bundle in the cart currency, so a global EUR component price cannot be added to a USD cart. PDP Add is shown when a variant exists and does not consult that currency. PLP cards have no Add control. A follow-up should hide Add when `ResolveUnitPrice` fails for the request currency, because a later button keyed off `HasPrice` / `Purchasable` can show for the wrong currency. A grouped parent is never `HasPrice`. A fixed product still needs its own price row. AutoBasis only sees that bool.

`GET /api/v1/admin/forms/product.form` returns `sections` with `types` always present (`[]` = always visible). The SPA (`product_type_sections.js`) shows a section when the type selector matches. Section hosts sit **outside** `#product-form` — use dedicated save APIs for section body inputs; do not expect `collectProductPayload` to pick them up. Fill bodies via `[data-product-type-section-body="<id>"]`. Register type-specific panels with `application/admin.RegisterProductFormSection` (validates `Types` against `catalog.Type`) or `Registry.RegisterFormSection("product.form", …)` for opaque tokens. The v0 admin schema dump lives on the `dev` branch under `docs/phase-1-core/specs/ADMIN_SCHEMA.md` (not on `main`).

**Exception: the `visibility` section (PR-1059).** Registered with `Types: nil` (type-agnostic — applies to every product type, unlike bundle/grouped/linked/downloadable panels). Unlike every other section, its four mode selects **are** picked up by `collectProductPayload` (merged into the payload as `visibility_modes`), because `VisibilityModes` is a core `Product` field saved through the same `POST`/`PUT` as `name`/`slug`/`type` — not auxiliary section data with its own save endpoint. `admin.js`'s `setupProductVisibilitySection` renders the section body from `product_visibility_section.js` helpers and reads the GET response's `visibility` payload (above) for the computed badge/failures on load.

**Exception: bundle mode fields (PR-1066).** Section id `bundle` is visible only for type `bundle`. Its `pricing_mode` / `stock_mode` selects and `explode_order_lines` checkbox are also merged by `collectProductPayload`, and only when the type selector is `bundle`. The checkbox is enabled only when both modes are dynamic. Component and member pickers are not part of that payload: they POST/DELETE the composition routes and appear after the product is saved (same moment as variants). Only the picker for the saved type starts. Saving a type change to bundle or grouped starts that picker. The picker lists the chosen rows (bundle quantity and required save at once; Remove deletes the link) and, with `products.write`, mounts the product grid picker under them with `base: {type: "simple,virtual,downloadable"}` (one comma-separated type filter, PR-1947). Chosen products are marked in the grid through `marked(id)`. Helpers live in `product_composition_section.js`.

### Admin SPA navigation policy

The embedded admin SPA (`internal/interfaces/http/admin/dist/`) must not expose sidebar links that render generic “coming soon” placeholders for shipped backend APIs.

When adding a new admin API:

1. ship the admin UI in the same phase (or hide the nav item until the UI PR lands)
2. register a real `render*` handler in `admin.js` `routes`
3. do not add `renderPlaceholder` routes for features advertised in the sidebar

Regression guard: `TestAdminHandler_SidebarNavNotPlaceholder` in `admin_handler_test.go` parses sidebar `data-link` hrefs from `index.html` and asserts each maps to a real route. During migration only, paths may be listed in `adminNavPlaceholderAllowlist` — **keep that list empty** once the UI PR ships.

Linked screens that are not in the sidebar (for example webhooks under Integrations) follow the same rule: either implement the screen or do not link to it from a visible admin surface.