# Extension Points — Which Mechanism?

Shopanda has grown five different "run some code at a certain point" mechanisms (events, hooks, the pricing pipeline, the checkout workflow, composition steps) plus close to twenty registries for wiring in infrastructure and metadata. Each one was added for a real reason, but a plugin author facing all of them at once has no single place that says *"you want this one, not that one."* This guide is that place.

Audience: plugin authors, integrators
Status: reference guide (Phase 10 architecture audit follow-up, PR-1026)

Related:

- [Multi-Plugin Composition](PLUGIN_COMPOSITION.md) — how to coordinate *multiple* plugins using these mechanisms (ordering, precedence, task→mechanism table). Read this guide first to pick a mechanism; read that one once you're sharing a seam with another plugin.
- [Plugin Authoring Guide](../../PLUGINS.md) — the full API reference table and infrastructure ports
- [Developer Extension Guide](DEVELOPER.md) — tutorial-style walkthroughs
- [Extension API policy](EXTENSION_API.md) — `pkg/extapi` stability contract

---

## Quick catalog — I want → use

| I want to… | Use |
| --- | --- |
| Confirm an async plugin payment (provider callback) | **Payments port** — `Need(CapPayments)` + `Host.Payments().MarkPaid/MarkFailed` from a public route, after verifying the provider signature (serve only). Still pending after 24 h → serve fails it (PR-2102) |
| Offer a shipping or payment method the merchant can switch and configure | **Method registration** — `Host.RegisterShippingMethod` / `RegisterPaymentMethod` with an `extapi.MethodSchema` (return the error from Init) |
| Validate or veto a cart mutation in the same request | **Hooks** — `Host.Hooks(name).Register(extapi.HookCart…, priority, handler)` |
| Adjust line/totals during pricing recalculate | **Pricing pipeline** — `Host.RegisterPricingStep` + `pluginsdk.After/Before/Replace` |
| Run ordered checkout-side effects inside checkout | **Checkout workflow** — `Host.RegisterCheckoutStep` |
| Enrich PDP/PLP API JSON | **Composition steps** — `Host.RegisterCompositionStep("pdp"\|"plp", step)` |
| Persist custom fields on entities | **Extension fields** — `Host.RegisterField`; plugin-only values need `Host.WithPluginWrite` / `PluginWriteContext` before service/port writes |
| Declare dependency on cart/catalog/orders/DB wiring | **Needs** — optional `NeedsDeclarer` + `Host.Require(pluginsdk.Cap…)`; root binds ports before `AssertNeedsMet` |
| Read active queue/search/cache/media driver at Init | **`Host.PlatformConfig("queue.driver")`** (allowlisted) or **`pluginsdk.RequireQueueDriver`** — not `ConfigValue` (scoped to `plugins.<slug>.*`) and not `App.Config` |
| Add lines or read catalog/orders from plugin code | **Host ports** — `Cart()`, `Catalog()`, `Orders()` (`pluginsdk.CartPort.AddItem` / `Get` / `EnsureActive` / `EnsureStorefrontCart` / `DiscardEmptyGuestCart` / `DeleteLineExtension`, …) |
| Reach the storefront guest/session cart from `RegisterPublicRoute` | **`CartPort.EnsureStorefrontCart`** — same cookie as storefront (`pkg/storefrontsession`); do not put `CartView.ID` or private `Items[].Extensions` in public JSON |
| Clean up after a failed first guest add | **`CartPort.DiscardEmptyGuestCart(ctx, w, r, cart.ID)`** — pass the id from `EnsureStorefrontCart` (not the request cookie); conditional delete; clears cookie only when that row was removed; a cart named by the request cookie (Ensure reused it) is kept |
| Signed-in customer on a plugin route that also sends an owner token | **`AuthMiddleware`** — opaque (non-JWT-shaped) bearer → session or guest; JWT-shaped owner tokens still 401 until product token shape is confirmed. Staff Bearer defers to session. `CustomerID` is any non-guest storefront actor |
| “Variant belongs to product slug X” in `cart.validate` | **`extapi.ClassifyProductSlug`** / **`FindVariants`** — `Match` → validate; `Other` (loaded different non-blank slug) → skip; `Unknown` (`!ProductVisible` / blank slug) → fail closed. Do not use a single bool. `ProductVisible` is status/read scope only. Drafts: `WithOperatorProductReadScope` |
| See plugin-only line values in `cart.validate` | **`CartLineView.Extensions`** is the effective line (stored + pending AddItem codes overlaid). **`pending_line`** is set only when AddItem carries extensions — plugin-only rows omitted for non-owners. Private fields never appear |
| Show public `order_item` values on confirmation email / account order / checkout confirm | Core loads public extensions onto line rows (`ExtensionDisplayRows`) then runs **`order.line.display`** enrich (`AppendOrderLineDisplayField`). Payload includes `language` (BCP 47 primary; `OrderLineDisplayLanguage()` — request lang on pages, order lang on email with store fallback). Email: `ExtensionsList` (+ `Extensions` map). SSR: range `.Extensions`. `Kind=image` → `<img src>` (https only; http/relative dropped). Stripe `payment/return`: matching HMAC flash (guest OK) else owning customer; `ViewOrderURL` only after match. Lookup / enrich / field decode errors skip-and-log. Private omitted |
| Scheduled / event / manual outbound work | **Sync jobs** — `pluginsdk` integration helpers → `integration.sync.{slug}.{name}` only |
| Skip platform job Complete/Fail (claim fence) | Return **`pluginsdk.ErrSkipOutcome`** alone (joining/wrapping a real failure — including beside `context.Canceled` — still Fail's). Install a wrap with **`Host.OnQueueBound`** (pointer preferred; keep `Reader`/`Admin` incl. `CountsByStatus`; prefer `UnwrapQueue()`). Stale claim → **`Queue.Requeue(ctx, id, attempt, opts...)`** / `jobs:requeue --min-age=…` (default 5m). Terminal → **`WithRequeueTerminal()`** (API ungated for failed/done/cancelled; keeps attempts; `run_at=NOW()`; `last_error` unchanged; not `Admin.Retry`). **CLI:** production `failed` is exhausted by Fail — use `jobs:retry` or `jobs:requeue --terminal --force`; bare `--terminal` is rare (anomalous non-exhausted failed). `--force` also covers done/cancelled; no-op when not required; `max_retries=0` counts as exhausted. Do not assume the Queue API enforces force. **`Host.OnRequeued(ctx, id, attempt)`** runs before the job is dequeueable again (Postgres `FOR UPDATE` / Redis `reclaiming`; terminal is Postgres-only); error/panic aborts Requeue (row stays in prior status) — on Postgres use `pluginsdk.RequeueTx(ctx)` for fence writes (same TX as the jobs row; external side effects must be idempotent); do not `UPDATE jobs` for that id on another connection. Zero-row Complete is outcome `not_applied` |
| Map import/export rows | **Row hooks** — `pluginsdk` import/export helpers on Host (scoped by plugin name) |
| React after something happened (webhooks, cache, notify) | **Events** — core `Bus.On` / `OnAsync` via integration registration (not hooks) |

Product plugins on the public SDK: register with `pluginsdk.Adapt(p)` and implement `pluginsdk.Plugin` — see [`plugins/extref`](../../plugins/extref/README.md).

---

## Pitfalls

- **Trusted-write strip sites** — `WithPluginWrite` / `PluginWriteContext` trust is removed at `Bus.Publish`, `pricing.Pipeline.Execute`, `checkout.Workflow.Execute`, jobs `Worker.safeHandle`, and for cart **hooks** / pricing recalculate (retained only through extension validate/upsert on `AddItem`). Do not assume the marker survives into hook handlers or async work.
- **Guest merge / claim** — `CopyTarget` runs **before** `MergedGuestID` is persisted. A failed copy leaves guest rows intact so a retry can finish. Hooks are **not** re-fired. Plugin-only line fields dropped on remove/re-add must be written again on the next trusted `CartPort.AddItem` (or your plugin add path).
- **Hook payloads** — `cart.add_item.before` sees extension **field codes** and `actor_*`; plugin-only **values** are redacted unless `plugin_write_codes` lists that code (pre-strip grant). On `cart.validate` during `AddItem` with extensions, the cart line is stored values with pending codes overlaid (pending wins); `pending_line` mirrors the in-flight inputs (unset on quantity-only adds). Plugin-only rows for other owners are omitted (not `ValueRedacted`). Private PluginOnlyWrite values are loaded into `CartView` then kept only for the owning registrant (`keepCartExtension`, same rule as `OrderPort`); `cart.validate` and `cart.add_item.before` clone the hook context per registrant so the shared context never holds private in-flight or stored values. Nil checker fails closed (no values). The public storefront still lists with `includePrivate=false`. Enforcement of PluginOnlyWrite stays in `ValidateBatch` / upsert, not in hooks.
- **Session cart cookie** — `EnsureStorefrontCart` replaces non-active / not-found / Forbidden (claimed) guest cookies; other `GetCart` errors do not rewrite the cookie. After a failed first guest add, call `DiscardEmptyGuestCart(ctx, w, r, cart.ID)` with the Ensure id (request cookie is unchanged when Ensure only sets the response). A cart named by the request cookie was not created by this request and is kept. `Secure` comes from `storefrontsession.WithCookieSecure` (security middleware + trusted proxies). Mutating public routes that set this cookie need CSRF coverage (`/extref/` is included; product plugins should use that prefix or `/storefront/`).
- **Catalog read scope** — `ProductVisible` tracks parent row presence under status/read scope (storefront omits non-active). It does **not** encode catalog/search/individually/purchasable axes. Use `ClassifyProductSlug` so Unknown (fail closed) is not confused with Other (skip). Background/admin drafts: `catalog.WithOperatorProductReadScope`.
- **Customer identity on plugin routes** — Opaque (non-three-segment) owner bearers → session cookie or guest. Expired/revoked/JWT-shaped failures stay 401 without cookie fallback. Staff Bearer prefers the shopper session on storefront/plugin paths only; on `/api/v1/admin` and `/api/v1/auth` a valid Bearer wins. Confirm Metal Dogs owner-token shape before claiming customizer can keep AuthMiddleware for JWT-shaped tokens.
- **Exclusive string line fields** — opt in with `Access.ExclusiveString` (e.g. `extref.design_id`). Cart `AddItem` / `UpsertLineExtension` reject a differing non-empty value before `carts.Save`, then write plain + exclusive fields in one `UpsertBatchSelective` transaction (conditional `ON CONFLICT … WHERE` only on exclusive codes). A design conflict rolls back gift_note in the same batch. On sign-in, a guest line whose exclusive value differs from the account line for the same variant (both non-empty, private fields included) is dropped; the account line stays and the guest variant is reported in the claim's dropped lines (log `cart.guest.claim.lines_dropped`, reason `exclusive_value`).
- **Needs must be bound** — after `bindProductPorts` + `InitAll`, composition roots call process-kind **`assert*`** helpers in `cmd/api/plugin_boot.go` (not bare `AssertNeedsMet`, not hand-copied skip lists): **`assertServeNeedsMet`** (serve, after `BindCartPort` / CapJobs+CapMedia via `setupWorker`); **`assertWorkerNeedsMet`** (worker, scheduler, search-reindex, jobs CLI, schedule CLI — skip `CapCart` + `CapCatalogSeed`; call **after** `resolveAndBindJobQueue` + `resolveAndBindMediaStorage`); **`assertWorkerLiteNeedsMet`** (cache / extension-field / discovery — also skip `CapJobs` + `CapMedia`); **`assertPluginCLINeedsMet`** (plugin CLI RequiresDB — always skip `CapCart` + `CapIntegration*` + `CapJobs` + `CapMedia`; skip `CapCatalogSeed` unless the owning command bound it). Production still owns bind → Init → assert inline; **`bootServePlugins` / `bootWorkerPlugins`** are thinner test helpers that lock the same skip lists (not a substitute for full serve/worker wiring). **Plugin CLI** (`runPluginCLICommand`): Init runs without product/integration ports (help / non-DB commands). On **any** `RequiresDB`, the root opens the DB and `bindProductPorts`. **`CapCatalogSeed` bind (PR-1590/1591):** only when the owning plugin declared `Need(CapCatalogSeed)` **and** (command `Needs` includes `CapCatalogSeed`, **or** command `Needs` is empty — compat over-bind for every `RequiresDB` of that plugin). There is no supported Needs opt-out: `CLICommand.Needs` accepts only CapCatalogSeed, so a CapCatalogSeed plugin's other `RequiresDB: true` commands still get the write port under empty-Needs compat — keep non-seed siblings `RequiresDB: false` until a real opt-out exists. Fail closed only when **command** `Needs` includes CapCatalogSeed without `RequiresDB` (plugin-level Need alone does **not** block sibling eval/`RequiresDB: false` commands). Unknown or empty-string command Needs fail closed. Command Needs alone without plugin-level declare does not open `Host.CatalogSeed()` (`declaredOrUnscoped`). Empty Plugin owner while CapCatalogSeed is Needed fails closed. Products must not edit `cli_plugins.go` for seed.
- **CLI / worker** — any process that runs `InitAll` on plugins must call the same product port binding as HTTP serve (`bindProductPorts`); otherwise `Needs()` for `CapCatalog` / `CapOrders` fails at startup. Catalog seed/import plugins declare `Need(CapCatalogSeed)`, register a `pluginsdk.CLICommand` with `RequiresDB: true`, and call `Host.CatalogSeed()` inside the command handler (not in `Init`; use `BootstrapDB` + `CapDB` if raw SQL is needed — no `*sql.DB` on `CLIContext`) — prefer `Import(ctx, batch)` (one transaction); EnsureProduct/Variant/Price + SetStock remain for step-wise use (stock qty is units not yet sold: with a db the port stores qty minus active holds, like the admin — PR-1954) — distinct from read-only `CapCatalog`. **`CapCatalogSeed` is CLI-seed-only** — not bound on serve/worker; plugin CLI binds per the CapCatalogSeed rules above (declare + command Needs / empty-Needs compat). Prefer `CLICommand.Needs: CapCatalogSeed` on the seed command; keep non-seed siblings `RequiresDB: false` (empty Needs on another RequiresDB still over-binds the write port). **Breaking vs PR-1564:** empty `CatalogProductSeed.Status` creates `draft` (not `active`); published rows need `Status: "active"` (case-sensitive). Create-only: disagreeing `Status` / `Type`, or Attributes that fail match rules, error instead of soft success. Attributes: `nil` = no check; `{}` = assert empty stored map (error lists stored keys); non-empty = every seed key must equal stored (extra stored keys OK; missing seed keys vs stored → error, so re-seed cannot add attributes). Attribute mismatch errors include key, stored value, and requested value (product and variant). Empty `Status` on an existing `active` product is a soft no-op. `Name`/`Description` on an existing slug stay soft-ignored. `downloadable`+`active` is rejected (no file attach on seed). Prices: default create-only; `CatalogPriceSeed.Update` changes amount + history in one tx when db+WithTx are bound (standalone Ensure opens one short tx per price — use `Import` for large loops). **Host break (PR-1567):** `NewCatalogSeedPort` now returns `(CatalogSeedPort, error)` and errors if `db` is set but repos lack WithTx (no silent sequential Upsert/Record). `EnsurePrice`'s bool is `written` (create **or** amount-changing Update), not insert-only. Seed price writes **do not** emit `pricing.EventPriceUpserted` and **bypass** admin grouped/dynamic-bundle price guards — after a plugin CSV re-seed with `Update`, run `search:reindex` / cache invalidate (see RUNBOOK).
- **`CapCart` is serve-only** — only `serve` constructs `cart.Service` and calls `BindCartPort`; worker, scheduler, search-reindex, and the cache/schedule/extension-field CLIs never bind `CartPort`. Those processes skip `CapCart` / `CapCatalogSeed` in assert helpers so plugins that declare `Needs(CapCart)` or `Needs(CapCatalogSeed)` do not block their boot. `serve` uses `assertServeNeedsMet` after `BindCartPort`. `Host.Cart()` also returns `ok=false` unless that plugin declared `CapCart` — binding the port for serve does not open it to every plugin that kept a Host handle.
- **`CapJobs` / `CapMedia` bind before assert on worker-like roots** — never assert CapJobs/CapMedia before `resolveAndBind*`. Cache / extension-field / discovery skip those caps (`assertWorkerLiteNeedsMet`). `MediaPort` is raw storage (no path allowlist).
- **Integration writers** — `IntegrationOrderStatusUpdater` / `ShipmentStatusUpdater` / `StockSyncer` require `CapIntegrationOrder` / `CapIntegrationShipment` / `CapIntegrationStock` (declare via `Require` when the plugin is enabled).
- **Core driver switches** — `ConfigValue` on a scoped Host returns `""` for `queue.driver` (and other core keys). Use `Host.PlatformConfig` for the allowlisted set (`queue.driver`, `search.engine`, `cache.driver`, `media.storage`) or `pluginsdk.RequireQueueDriver(h, "postgres")` to fail Init on an unsupported backend. Do not read `App.Config` from a public-SDK plugin.

Details on plugin-only fields: [§ Plugin-only writes](#plugin-only-writes-accesspluginonlywrite) below.

---

## Pick a mechanism

Answer these in order:

```text
Does this run as part of one request/workflow, where step B needs step A's
output right now (same call stack)?
  │
  ├─ no ──> Does it react to something that already happened (an entity was
  │         created/updated/deleted), fire-and-forget, no return value needed?
  │           │
  │           ├─ yes ──> EVENTS (Bus.On / Bus.OnAsync)
  │           │
  │           └─ no ───> you probably want a registry (infra port, config,
  │                      CLI command, admin route — see "Registries" below)
  │
  └─ yes ─> Which request/workflow is it?
              │
              ├─ Cart mutation (add/update/remove item, validate)
              │     ──> HOOKS (app.Hooks(name).Register(...))
              │
              ├─ Price calculation (fee, discount, tax)
              │     ──> PRICING PIPELINE (app.RegisterPricingStep)
              │
              ├─ Checkout (validate, reserve, pay, create order)
              │     ──> CHECKOUT WORKFLOW (app.RegisterCheckoutStep)
              │
              └─ Storefront response shaping (PDP/PLP — SEO, price
                 indication, reviews, compliance blocks)
                    ──> COMPOSITION STEPS (app.RegisterCompositionStep)
```

The four "same request" branches (hooks, pricing pipeline, checkout workflow, composition steps) all look similar — ordered handlers over a mutable context, first error stops the chain — but they are **four separately-typed mechanisms, not one generic system with four call sites**. Picking the wrong one usually still compiles (most take `step any`), so this guide exists because the compiler won't catch the mistake for you.

---

## The four "same request" mechanisms

### Hooks — `internal/application/hooks`

```go
// internal/application/hooks/context.go
type Handler func(ctx *Context) error
type Context struct{ Name string; /* payload, unexported */ }
func (c *Context) Get(key string) (interface{}, bool)
func (c *Context) Set(key string, value interface{})

// internal/application/hooks/registry.go
func (r *Registry) Register(hook string, priority int, registrant string, handler Handler) error
func (r *Registry) Invoke(ctx context.Context, hookCtx *Context) error
```

Plugin-facing (`internal/platform/plugin/hooks.go`, types from `pkg/extapi`):

```go
app.Hooks("acme/assortment").Register(extapi.HookCartValidate, 100, func(hctx *extapi.HookContext) error {
    cart, _ := hctx.Get("cart")
    // inspect / append validation issues; return error to abort the mutation
    return nil
})
```

- **Synchronous, priority-ordered** (lower runs first), against a **mutable shared payload** — later handlers see earlier handlers' writes via `Get`/`Set`.
- A handler can **veto**: returning an error aborts the chain and the triggering request fails.
- Panics inside a handler are recovered and turned into an error — a broken plugin hook can't crash the process, only fail its own chain.
- Documented hook points: cart-lifecycle (`HookCartAddItemBefore/After`, `HookCartUpdateItemBefore`, `HookCartRemoveItemAfter`, `HookCartRecalculateBefore`, `HookCartValidate`) plus `HookOrderLineDisplay` (`order.line.display` — derived email/SSR line fields). Cart hooks abort on the first handler error; `order.line.display` uses `InvokeContinueOnError` (errors/panics skip-and-log, later handlers still run; fields restored by value on failure; each handler gets a deep copy of `extensions`; `order_id`/`variant_id`/`language` sealed). Cancel is checked only between handlers (a started handler is not interrupted). See `pkg/extapi/hooks.go` and `GET /api/v1/admin/extensions/hooks` for the live catalog.
- **Use for:** validating or enriching a cart mutation within the same request, where a plugin needs to read what an earlier plugin already decided.
- **Don't use for:** checkout (there's a dedicated mechanism below), or anything that should keep running after the response is sent (that's an event).

### Pricing pipeline — `internal/domain/pricing`

```go
// internal/domain/pricing/step.go
type PricingStep interface {
    Name() string
    Apply(ctx context.Context, pctx *PricingContext) error
}

// internal/domain/pricing/pipeline.go
type Pipeline struct{ steps []PricingStep }
func NewPipeline(steps ...PricingStep) Pipeline
func (p Pipeline) Execute(ctx context.Context, pctx *PricingContext) error
```

Plugin-facing: `app.RegisterPricingStep(step, position...)` (`internal/platform/plugin/pricing_steps.go`) — `position` is `before:<anchor>`, `after:<anchor>`, or `replace:<anchor>` against `CoreStepCatalog = []string{"base", "catalog_promotions", "cart_promotions", "cart_discount_split", "tax", "finalize"}` (default `after:base` if omitted). Actual merge happens in `internal/application/pricing/position.go`'s `MergePluginSteps`.

- Fixed, non-generic pipeline over exactly one type, `PricingContext` — this is the only same-request mechanism with a `replace:` position (a plugin can swap out a core step entirely, e.g. a custom tax calculation replacing core tax).
- **Use for:** fees, discounts, custom promotion pricing adjustments.
- **Fees (PR-1927):** an `AdjustmentFee` (cart-level `AddAdjustment` or line-level `AddItemAdjustment`, any position) is counted in `Fees()` / `GrandTotal()` and charged at checkout as the order `fee_amount` (one total; invoice line "Fees"). Core tax does not tax fees; add your own `AdjustmentTax` if the fee carries VAT. The fee total must not be negative (checkout fails). Store credit may cover fees; returns do not refund them.
- **Cart discounts and tax base (PR-1910):** `cart_discount_split` splits the cart-level discount adjustments across lines by line value (largest remainder, exact sum, earlier line wins ties) into `PricingItem.CartDiscount` / `extapi.PricingLine.CartDiscount`, capping the sum at the cart value. A core cart promotion with `apply_to` sets the domain `Adjustment.Lines` (item indexes); the split puts that discount on those lines only, before the whole-cart discounts (PR-2101). Plugin cart-level discounts are always whole-cart. Core tax taxes each line's `NetTotal()` (Total − line discounts − CartDiscount, ≥ 0); a replacement tax calculator should do the same. Add cart-level discounts at `after:cart_promotions` (or `before:cart_discount_split`): one added at `before:tax` runs after the split, so it is counted in `Discounts()` but not in any line's net or tax base. `Items()[i].Total` keeps its meaning (line total before discounts).
- The pricing pipeline runs on cart mutations, read-only shipping previews, and final checkout. Pricing steps may read pricing inputs and change the in-memory pricing context. They must be repeatable and side-effect-free. Leave coupon usage, stock reservations, remote writes, and event publishing to checkout workflow steps. Core checkout consumes coupons in the order-save transaction.
- Shipping previews receive the current cart, destination, tax classes, and coupon code. A pricing step must tolerate optional metadata and must not require prior checkout workflow steps, including stock validation and order creation.

### Checkout workflow — `internal/application/checkout`

```go
// internal/application/checkout/step.go
type Step interface {
    Name() string
    Execute(ctx context.Context, cctx *Context) error
}

// internal/application/checkout/workflow.go
func NewWorkflow(steps []Step, bus *event.Bus, log logger.Logger) *Workflow
func (w *Workflow) Execute(ctx context.Context, cctx *Context) error
```

Plugin-facing: `app.RegisterCheckoutStep(step, position...)` (`internal/platform/plugin/checkout_steps.go`) — `start`, `end` (default), `before:<anchor>`, `after:<anchor>` against `CoreStepCatalog` (`validate_cart, recalculate_pricing, check_payment_method, quote_shipping, reserve_inventory, create_order, select_shipping, initiate_payment`; no `replace:` here, unlike pricing). `quote_shipping` (PR-1913) prices the shipping rate and its VAT before the order exists and stores `*checkout.ShippingQuote` under meta `shipping_quote`; `create_order` charges it on the order and `select_shipping` (after `create_order`, it needs the order id) records the shipment at the same cost. Steps anchored on `create_order` keep their place; a step that changes prices must run before `check_payment_method` (for example `after:recalculate_pricing`) so payment eligibility and shipping VAT use the final lines. The existing `before:quote_shipping` position runs before the payment check to preserve this behavior. Use `after:check_payment_method` to run between the payment check and the shipping quote.

Looks like a `PricingStep` — ordered steps over a mutable context, halt-on-error — but it is a **separate, checkout-only type** with extra machinery baked in that the pricing pipeline doesn't have:

- Publishes lifecycle events around every step (`checkout.step.started/completed`, `checkout.failed`, `checkout.completed`) — checkout is the one place where "workflow" and "events" overlap on purpose.
- Wraps every step in its own OTel span (`checkout.step.<name>`) and records checkout metrics.
- Recovers panics **per step** — but only to close and annotate that step's own span before re-panicking. This is not isolation: the panic still propagates out of `Execute` unbounded, exactly as if the per-step recover didn't exist. A panicking plugin step still fails the whole checkout request; whatever stops that from crashing the process is recovery further up the call stack (e.g. an HTTP-layer recovery middleware), not anything in `Workflow` itself.

**Use for:** checkout-time validation or side effects (fraud checks, custom compliance holds, third-party fulfillment reservation) that must run inside the checkout transaction, not after it.

**Context rule:** pass the request `ctx` into forward-progress blocking calls (DB, payment initiate, inventory reserve). Do **not** reuse it for compensating rollback or for persisting an already-committed side effect (PSP already charged; order already saved) — those need a detached bounded context (`context.WithoutCancel(parent)` + timeout). See [PLUGIN_COMPOSITION.md](PLUGIN_COMPOSITION.md#cart-and-pricing-composition) for the full compensating-work pattern.

### Composition steps — `internal/application/composition`

```go
// internal/application/composition/step.go
type Step[T any] interface {
    Name() string
    Apply(ctx *T) error
}

// internal/application/composition/pipeline.go
type Pipeline[T any] struct{ steps []Step[T] }
func NewPipeline[T any]() *Pipeline[T]
func (p *Pipeline[T]) AddStep(s Step[T])
func (p *Pipeline[T]) Execute(ctx *T) error
```

Plugin-facing: `app.RegisterCompositionStep(pipeline, step)` (`internal/platform/plugin/plugin.go`) — `pipeline` is `"pdp"` or `"plp"`, `step` is asserted to `composition.Step[ProductContext]` or `composition.Step[ListingContext]` at wiring time (registered untyped as `any`, so a type mismatch fails at plugin init, not at compile time — double-check your `Step[T]`'s `T` matches the pipeline you registered against).

- The only **generic** same-request mechanism, reused for both PDP (`ProductContext`) and PLP (`ListingContext`).
- `Apply(ctx *T) error` takes **no `context.Context`** — unlike every other mechanism above. Composition steps are meant to be response-shaping transforms over an already-fetched, in-memory struct, not steps that make their own blocking network calls. A step that needs an external call (e.g. a PIM enrichment lookup) manages its own timeout internally instead of relying on request cancellation — see `plugins/pimdemo/plugin.go`.
- Concrete core steps live in `internal/application/composition/*_step.go`: SEO meta/JSON-LD/canonical, catalog offer price and availability (product + listing), EU Omnibus price indication (product + listing variants), reviews aggregation, GPSR/WEEE compliance blocks. The product offer step runs before JSON-LD and price indication so those steps reuse `meta.offer`. JSON-LD emits an Offer only when that snapshot has an amount. Listing offer runs before listing price indication and writes `meta.offers`. Later plugin steps must not replace those keys.
- **Use for:** enriching a storefront product/listing API response — extra fields, computed badges, external PIM/review data.

---

## Events — `internal/platform/event`

The one mechanism above that is *not* about the current request.

```go
type Handler func(ctx context.Context, evt Event) error
func (b *Bus) On(name string, h Handler)       // synchronous
func (b *Bus) OnAsync(name string, h Handler)  // asynchronous
func (b *Bus) Publish(ctx context.Context, evt Event) error
```

- `On` handlers run **sequentially, in the publisher's own goroutine** — an error aborts `Publish` (and skips remaining sync handlers *and* all async ones). This is the escape hatch for "must happen before the request completes, but isn't a first-class step in any of the four mechanisms above" — used sparingly (e.g. `internal/application/rewrite/subscriber.go` needs a URL slug to exist before the response returns).
- `OnAsync` handlers each run in their **own goroutine**, after all sync handlers succeed, with the **bus's shutdown context** — not the request context, so a client disconnect doesn't cancel a webhook dispatch that's already started. Errors are logged, not propagated; nothing retries them beyond what the handler itself enqueues.
- No ordering guarantee across handlers for the same event name.
- **Use for:** side effects and notifications that should happen *because of* something, not *as part of* it — sending a webhook, invalidating a cache, notifying another system. `internal/application/webhook/dispatcher.go` is the canonical example: it subscribes `OnAsync` to every event in `domainwebhook.SupportedEvents` and enqueues a delivery job.
- **Don't use for:** same-request sequencing ("run B after A, and B needs A's return value") — that's exactly what the four mechanisms above exist for. An async handler that assumes it runs before some other in-request code will occasionally lose that race.
- Keep `OnAsync` bodies short (enqueue a job, don't call a third-party API inline) — see [RUNBOOK.md's "Event bus drain"](../../RUNBOOK.md#event-bus-drain-sigterm) for the shutdown-grace budget a slow handler eats into. For outbound / retryable work from a domain event, prefer `pluginsdk.Integration(slug).RegisterOnEvent(...)` — serve wires the enqueue with envelope `trigger=event`. `Enqueue` is for run-now (always stamps `trigger=manual`). A failed enqueue from the bus is log-only (`event.async_handler.failed`); durability begins only after the queue accepts the job. The example plugin uses `RegisterOnEvent` for `order.created`.

---

## Gotcha: two things named "Pipeline"

`internal/domain/pricing.Pipeline` and `internal/application/composition.Pipeline[T]` share a name and a shape (ordered steps, halt-on-error) but are **unrelated Go types with no common interface** — there is no `type Pipeline interface` anywhere that both satisfy. If you're reading code and see `Pipeline`, check the import path before assuming which one it is. The checkout `Workflow` (above) is really a third member of this same family — steps + mutable context + halt-on-error — that simply isn't named "Pipeline" at all.

If you're looking for a single unifying "Step" interface across all four same-request mechanisms: there isn't one, and adding one is explicitly out of scope for this platform (see [PLUGIN_COMPOSITION.md's core rule](PLUGIN_COMPOSITION.md#core-rule) — chain handlers, don't build a framework to unify them). This guide's job is to help you pick the right one quickly, not to collapse them.

---

## Registries

Everything above is about *when your code runs*. Registries are about *what your plugin makes available* — infrastructure implementations, metadata, routes, permissions — resolved once at startup (`Init`), not re-invoked per request the way hooks/steps are.

Every plugin-facing registry follows the same shape: a `Register*` method that records **who** registered **what**, usually reached through a scoped wrapper keyed by your plugin's name (`app.Hooks(name)`, `app.Export(name)`, `app.Slots(name)`, `app.PromotionRules(name)`) rather than a raw registry object. Learn that idiom once and every registry below works the same way.

> This table is manually maintained, not generated, and this exact kind of table has drifted from source before (an earlier revision of this table, and of the equivalent one in [PLUGINS.md](../../PLUGINS.md#extension-mechanisms), both documented a nonexistent `Assets().RegisterManifest(...)` call). If a call below doesn't compile, trust the compiler over this page: `grep -n "^func (a \*App) Register" internal/platform/plugin/*.go` lists every real plugin-facing `Register*` signature directly from source.

| Registry | File | Registers | Plugin-facing API |
| --- | --- | --- | --- |
| Hooks | `internal/application/hooks/registry.go` | `hooks.Handler` (priority + registrant) | `app.Hooks(name).Register(...)` |
| Extension fields | `internal/application/extension/registry.go` | `domainext.FieldDef` (custom fields on entities) | `app.Extensions().RegisterField(...)` (loader assigns the owner after `Init`; `app.ExtensionsFor(name)` elsewhere); trusted writes: `app.WithPluginWrite(ctx, name, codes...)` (see below) |
| Export row hooks | `internal/application/exportctx/registry.go` | export `RowHandler` per entity | `app.Export(name).RegisterRowHook(...)` |
| Import row hooks | `internal/application/importctx/registry.go` | import `RowHandler` per entity | `app.Import(name).RegisterRowHook(...)` |
| Assets | `internal/application/assets/registry.go` | route-gated CSS/JS manifest | `app.Assets(name).Register(manifest)` |
| Slots | `internal/application/slots/registry.go` | HTML `Renderer` per `(anchor, placement)` | `app.Slots(name).RegisterRenderer(...)` |
| Plugin config | `internal/platform/plugin/config.go` | admin-editable settings schema | `app.RegisterConfig(def)` |
| RBAC permissions | `internal/domain/rbac/registry.go` | `rbac.Permission` + default roles | `app.RegisterPermission(perm, roles...)` |
| CLI commands | `internal/platform/cli/registry.go` | `cli.Command` | `app.RegisterCommand(cmd)` |
| Shipping providers | `internal/domain/shipping/registry.go` | `shipping.Provider` keyed by method | `return app.RegisterShippingMethod(provider, schema)` |
| Payment providers | `internal/domain/payment/registry.go` | `payment.Provider` keyed by method | `return app.RegisterPaymentMethod(provider, schema)` |
| Promotion evaluators | `internal/domain/promotion/evaluator_registry.go` | 4 evaluator func types (catalog/cart × condition/action). Stacking (PR-1914): a catalog action result is capped at the line value left after earlier promotions; a cart action gets the cart value left after line and earlier cart discounts and is capped at it; a cart condition gets the value after line discounts | `app.PromotionRules(name).RegisterCatalogCondition/Action/RegisterCartCondition/Action(...)` |
| Promotion condition types (rules tree, PR-1981) | `internal/domain/promotion/condition_type.go` | `ConditionType`: id, label, scope (`cart` / `line`), operand, allowed operators, optional key, evaluator. The core validates stored values and runs the tree; a line type at cart level means "at least one line matches". The admin editor lists the type from `GET /api/v1/admin/promotions/rule-types`. `in.Cart.Now` is in the time zone of the cart's store (`locale.time_zone`, PR-2210), like the built-in date and time conditions | `pluginsdk` `Promotion().RegisterConditionType(extapi.PromotionConditionType{…})` (see `plugins/promodemo`) |
| Public routes | `internal/platform/plugin/public_routes.go` | `http.Handler` per pattern; duplicate pattern panics at startup; optional `pluginsdk.NoCache()` / `plugin.WithNoCache()` merges the longest static path before `{` into the HTTP cache denylist (prefix match — siblings under that prefix also no-store). Registration errors when a `{` cut leaves an empty or single-segment prefix (`/{id}`, `/api/{v}/…`), or for known broad roots (`/api`) even without braces; static one-segment mounts (`GET /customizer`) are allowed | `h.RegisterPublicRoute(pattern, handler)` or `…, pluginsdk.NoCache()` |
| Search provider | `internal/domain/search/search.go` (`SearchEngine`) | one implementation; second `Register*` panics | `app.RegisterSearchProvider(provider)` |
| Cache provider | `internal/domain/cache/cache.go` (`Cache`) | one implementation; second `Register*` panics | `app.RegisterCache(c)` |
| Queue provider | `internal/domain/jobs/job.go` (`Queue`) | one implementation; second `Register*` panics | `app.RegisterQueue(queue)` |
| Sync jobs | `internal/platform/plugin/sync_job.go` | cron / event / manual outbound jobs → **`integration.sync.{slug}.{name}` only** (no free-form types) | `app.Integration(slug).RegisterSyncJob` or `pluginsdk` `RegisterCron` / `RegisterOnEvent` / `RegisterManual` + `Enqueue` |
| Media storage provider | `internal/domain/media/storage.go` (`Storage`) | one implementation; second `Register*` panics | `app.RegisterMediaStorage(storage)` |
| Tax calculator provider | `internal/domain/tax/calculator.go` (`Calculator`) | one implementation; second `Register*` panics | `app.RegisterTaxCalculator(calculator)` |
| Mail sender provider | `internal/domain/mail/mail.go` (`Mailer`) | one implementation; second `Register*` panics | `app.RegisterMailSender(mailer)` |

For payment or shipping, return registration errors from plugin initialization. The deprecated `RegisterPaymentProvider` and `RegisterShippingRateProvider` wrappers still panic on invalid registration so existing plugins fail fast.


That's 19 rows as this table happens to break them down — shipping and payment providers (above) are multi-implementation-by-method rather than single-winner, so they're listed separately from the strictly-one-implementation ports here. The architecture audit's own "thirteen registries" figure isn't independently checkable from this repo (the audit document isn't in-tree) and may have grouped some of these differently than this table does — treat the row count here as "however many distinct `Register*` surfaces exist today," not a reconciliation against that number. Full API signatures and further detail live in [PLUGINS.md § Extension mechanisms](../../PLUGINS.md#extension-mechanisms) — this table exists to answer *"is there a registry for X"* at a glance; go there once you've found the right row.

Two registries exist but aren't currently exposed through `plugin.App` — `catalog.AttributeRegistry` (`internal/domain/catalog/attribute_registry.go`, PIM attribute schema) and `admin.Registry` (`internal/domain/admin/registry.go`, admin form/grid schemas). If your plugin needs either, check current wiring in `cmd/api/wire_services.go` before assuming it's reachable from `Init` — this may change; this note is a snapshot, not a guarantee.

---

## Where to go next

- Coordinating **with another plugin** on the same seam (priority bands, `before:`/`after:` conventions across teams, what wins on a conflict) → [PLUGIN_COMPOSITION.md § Multi-team precedence](PLUGIN_COMPOSITION.md#multi-team-precedence)
- A ready-made **task → mechanism** table (e.g. "ERP CSV column remap" → import row hook) → [PLUGIN_COMPOSITION.md § Integrator task → mechanism](PLUGIN_COMPOSITION.md#integrator-task--mechanism)
- Full **API signatures** for every mechanism and infrastructure port → [PLUGINS.md § Extension mechanisms](../../PLUGINS.md#extension-mechanisms)
- **Tutorial**-style walkthroughs → [DEVELOPER.md](DEVELOPER.md)

## Plugin-only writes (`Access.PluginOnlyWrite`)

A field registered with `Access{PluginOnlyWrite: true}` stays readable per its `Visibility` (a `public` field is still shown in cart/order responses) but only trusted plugin code may create, update **or delete** its values. A trusted write by the **non-empty** field owner also counts as private access for that one field: owned `VisibilityPrivate` + PluginOnlyWrite does **not** need `canAccessPrivate=true` on cart `ValidateBatch`/`UpsertBatch`/`Delete` when `WithPluginWrite` names the code. Unowned private PluginOnlyWrite (admin-created, empty owner) still requires `canAccessPrivate` — a cart-path grant alone is not enough. `CartPort.Get`, `EnsureActive`, `EnsureStorefrontCart`, and `cart.validate` return the owner's private PluginOnlyWrite values after filtering; unattributed Host and the public cart omit them. Private extension values must stay out of public JSON the same way `cart_id` does (do not encode `CartView.Items[].Extensions` from an owner-scoped port onto a shopper-facing response).

- **Untrusted paths** — public cart API (`POST /api/v1/carts/{cartId}/items`), SSR `/storefront/cart/*`, admin extension values API (PUT and DELETE), GraphQL — get **403** (`forbidden_private_field` when the field is also private, else `forbidden_plugin_only_field`) and nothing is stored or removed.
- **Trusted write** — mark the context in-process and name the field codes the plugin owns: `ctx = app.WithPluginWrite(ctx, "my-plugin", "my.field")` (`extensionapp.WithPluginWrite`), then pass `ctx` to the service call (for example `cartService.AddItem(ctx, ...)`). Trust is **per field code**: other plugin-only fields in the same batch are still rejected, so forwarding request-derived `extensions` is safe as long as the codes you name are your own. The call panics on a blank plugin name or no codes. Stored rows get `updated_by = "plugin:<name>"`. Never take codes or the marker from request input.
- **Trust is confined** — the event bus strips the marker on `Publish`; `cartService.AddItem` keeps the grant only for extension validate/upsert (other cart methods that recalculate rely on pricing `Pipeline.Execute`); checkout `Workflow.Execute` and job `Worker.safeHandle` also strip before foreign/plugin callbacks. Domain pricing/jobs call `pluginwrite.Strip` at those choke points; application code uses `extensionapp.StripPluginWrite`. New dispatchers that forward `ctx` into plugin callbacks must strip and be added to `TestRequiredStripSitesPresent` (active call, not inside `//` or `/* */`). Hook `Invoke` does not take a `context.Context`, so it cannot forward the marker.
- **Owner-checked** — after a plugin's `Init` returns, the loader assigns every extension field registered during that `Init` to the plugin (`plugin.Name()`); no global "current plugin" flag is involved. If `Init` fails, those fields are **rolled back** (a retry registers cleanly). A field registered under another plugin's name via `ExtensionsFor` makes the `Init` fail and is rolled back. Only a trusted write whose registrant equals the owner (case-sensitive, whitespace-trimmed) may write or delete the field: `ValueService` returns 403 regardless of entry point, and `App.PluginWriteContext` returns an error on a mismatch (`App.WithPluginWrite` panics instead). Unrecovered goroutines crash the process — **`OnAsync` handlers** and any goroutine the plugin starts — so use `PluginWriteContext` there. Sync `On` handlers run on the `Publish` caller and are recovered under HTTP RecoveryMiddleware or `Worker.safeHandle`; otherwise they crash. `Init` recovers. The worker recovers and fails the job (panic text stored). `updated_by = "plugin:<owner>"` then names the owner.
- **Unowned fields** — fields registered outside `Init` (a goroutine, `Start`, a stored `Extensions()` value), loaded from the database or created through the admin API have no owner and accept any trusted registrant. A goroutine (or hook) of plugin A that registers *during* plugin B's `Init` is attributed to B by the snapshot-diff: unowned → B becomes the owner; `ExtensionsFor("A")` → B's `Init` fails and is rolled back. Never register fields from background goroutines; a precise fix needs a per-plugin `App` facade (changes the `Init` signature). `InitAllContext` logs `extension.plugin_only.unowned` after every boot path (serve, CLI, `plugins report`), and serve logs it again after persisted fields load (each field once); fields registered later are not reported, and nothing is logged without `App.Logger`. Field codes are not required to use the owner's namespace.
- **Not a security boundary** — the registrant is a plain string passed by the caller, so in-process code can still pass another plugin's name. Ownership prevents accidental and cross-plugin writes; review plugin code as trusted code. `App.ExtensionRegistry()` is core wiring: `Replace` refuses to clear `PluginOnlyWrite` on an owned plugin-only field, but `Remove` is not owner-aware (admin delete and loader rollback use it), so a plugin holding the raw registry could remove a field and re-register it under its own name.
- **Rollback scope** — a failed `Init` removes only the extension fields it registered; hooks, events, pipelines and other registrations it made stay, and a leftover hook may reference a removed field. `PluginWriteContext` contexts built before the failure remain valid values but fail owner/registry checks at write time.
- **Enum option labels (PR-1957)** — `Validation.Options` stays the list of values, so `EnumOptions(...)`, value checks and what a plugin reads or writes do not change. Merchants set the texts in the admin; they are stored beside the values in `Validation.OptionLabels` (`{value: {label, labels: {lang: text}}}`, JSON `option_labels`). Shop pages and the order email show `Validation.OptionText(value, lang)` (language label, else default label, else the value) in `ExtensionsList` / `order.line.display` base rows; the `Extensions` map and hooks keep the raw value. The cart, order and checkout JSON keep `value` and add `value_label` for enum fields (PR-1957b, `extensionapp.EnumValueLabel`), in the request language, else the store language. Uniqueness and store-language checks run on admin saves only; a plugin registration is not refused for them.
- **Field definitions** — `PUT`/`DELETE /api/v1/admin/extensions/fields/{code}` on a plugin-only field return 403 `plugin_only_field_immutable` (checked in the service and atomically in the Postgres repo). Setting `plugin_only_write` on an ordinary field is a one-way latch via the API. To retire a plugin-only definition after the owning plugin no longer registers it, soft-delete with `app extension-field retire <code>`, then purge with `--purge-values --confirm-idle` (serve/worker stopped) — see [RUNBOOK — Retire plugin-only extension fields](../../RUNBOOK.md#retire-plugin-only-extension-fields).
- **Line remove + re-add** — `RemoveItem` clears the line's values (ungated by design); re-adding the line from the storefront carries no plugin-only value, so plugins must (re)write it on add (e.g. via their own add path).
- **Core internals stay trusted** — line removal and orphan cleanup (`DeleteAllForTarget`), `ClaimGuestCart` merge / copy (`CopyTarget`) and the order-item snapshot do not go through this check and keep handling these fields.
- Adding a line with a plugin-only value from plugin code needs the plugin to hold the cart service; a dedicated `plugin.App` port for that is a separate step.
