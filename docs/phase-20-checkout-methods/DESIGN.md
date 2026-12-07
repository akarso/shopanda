# Phase 20 — Payment and shipping methods managed in admin (design)

Status: approved by the user (2026-12-05).

## Intent

Merchants should manage payment and shipping methods the way Magento does: a list of payment methods and a list of shipping methods in the admin, each with an on/off switch and its own settings. Changing a method must not need a config edit or a redeploy. Checkout must follow what the admin set.

Today methods are fixed at boot by code and YAML. Flat rate is a hidden fallback (5.00, label in code). Stripe is on through YAML plus an env key. Payment labels and instructions are hard-coded in the SSR handler. Method codes are a closed list in the domain and in a database CHECK, so a plugin cannot add a method such as PayU or InPost.

## Goals

- Admin lists every registered payment method and every registered shipping method, with an on/off switch, title, and sort order.
- Per-method settings: title shown to shoppers, sort order, allowed countries, minimum and maximum order total, and fields the method declares (for example the flat-rate amount or manual-payment instructions).
- Store scope with per-field inheritance ("Use default" per field when a store is selected).
- Checkout (SSR, JSON API, rate quote endpoint) shows only available methods, in sort order, with admin titles, and refuses a disabled or unavailable method.
- Plugins declare their settings through an explicit schema at registration, and can register new method codes, including through `pkg/pluginsdk`.

## Non-goals

- Storing credentials in the database. Secrets stay in env vars (current policy). Encrypted secret storage is a later, separate PR.
- Pricing from shipping-zone weight tiers (`ZoneRateCalculator`). Zones keep meaning "countries you sell to".
- Translating titles beyond store scope. Per-customer-group restrictions. Refunds through `pkg/pluginsdk`. Manual instructions in the order email (later PR).

## Anti-goals

- A shop that upgrades and changes nothing must check out exactly as before (same methods, same amounts, same default).
- No hidden magic: no interface sniffing to discover settings, no reflection.
- Admin must never return a secret value.

## Constraints

- Hexagonal layering (`AGENTS.md`): domain has no DB or HTTP; checkout filtering lives in the application layer.
- Small PRs to `dev`, one responsibility each, PR spec in this phase, Polish PR descriptions.
- Admin SPA is vanilla JS in `internal/interfaces/http/admin/dist/`.
- Postgres 17 (`NULLS NOT DISTINCT` is available). `stores.id` is `TEXT`.
- GitHub CI is down; local `make check` / targeted `go test` are the only checks. `internal/application/cart` has one test that already fails on `dev`.

## Approaches considered

| Approach | Trade-off | Decision |
| --- | --- | --- |
| **New table** `checkout_method_settings`, one row per (kind, code, store) with typed nullable columns + `settings jsonb` | Typed, easy to list and validate, clean store inheritance; needs its own repo, migration, and admin API | **Chosen** (user, 2026-12-05) |
| Existing `config` key/value table (`shipping.methods.<code>.<field>`, `store::<id>::…`) | Reuses config admin, audit, redaction; the method list is assembled from keys, weak validation, the plugin config registry is global-only | Rejected |
| Secrets encrypted in DB | Admin can paste keys; needs key management and rotation | Deferred (user chose env-only) |
| Track inside phase 19 | Phase 19 says it adds no merchant features; another session owns it | Rejected — new phase 20 (user) |
| Closed method codes for now | Smaller series, but plugin schemas would only serve core methods | Rejected — open codes in this series (user) |

## Design

### Domain: method settings (`internal/domain/checkoutmethod`)

- `Kind`: `shipping` | `payment`.
- `Code`: slug `^[a-z][a-z0-9_]{1,31}$` (shared validator, also used by `shipping.ShippingMethod.IsValid` and `payment.PaymentMethod.IsValid` once codes open).
- `Settings` (one scope layer, every field optional = inherit): `Enabled *bool`, `Title *string`, `SortOrder *int`, `AllowedCountries *[]string`, `MinOrderTotal *int64`, `MaxOrderTotal *int64`, `Fields map[string]any` (missing key = inherit).
- `Schema`: `DefaultTitle`, `DefaultSortOrder`, `DefaultEnabled`, `Fields []FieldSpec`.
- `FieldSpec`: `Key`, `Label`, `Description`, `Type` (`string` | `text` | `int` | `money` | `bool` | `select`), `Options` (for select), `Scope` (`global` | `store`), `Default`, `Secret bool` + `EnvVar string`.
  - A secret field is read-only status in admin ("set" / "missing", from the env var). Saving a value for it is refused.
- `Effective` = schema defaults ← global row ← store row, per field. A pure function, unit-tested.
- Enabled, title, sort order, and allowed countries inherit from global settings. Minimum and maximum order totals belong to a store only. Method fields declare their own scope. The `int` and `money` types both represent non-negative whole numbers. Custom fields use the schema’s scalar types, with money and integers represented as `int64`. A missing, null, or invalid stored value inherits the next lower valid value. Use `inherit` in admin to clear an override.

### Storage

```sql
CREATE SEQUENCE checkout_method_settings_revision_seq AS BIGINT;

CREATE TABLE checkout_method_settings (
  kind              TEXT NOT NULL CHECK (kind IN ('shipping','payment')),
  code              TEXT NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,31}$'),
  store_id          TEXT NULL REFERENCES stores(id) ON DELETE CASCADE, -- NULL = global
  enabled           BOOLEAN NULL,
  title             TEXT NULL,
  sort_order        INT NULL,
  allowed_countries TEXT[] NULL,  -- NULL inherit; '{}' = every sell-to country
  min_order_total   BIGINT NULL,  -- minor units, store currency
  max_order_total   BIGINT NULL,
  fields            JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(fields) = 'object'),
  revision          BIGINT NOT NULL DEFAULT nextval('checkout_method_settings_revision_seq'),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (store_id IS NOT NULL OR (min_order_total IS NULL AND max_order_total IS NULL)),
  CHECK (min_order_total >= 0 AND max_order_total >= 0 AND min_order_total <= max_order_total),
  UNIQUE NULLS NOT DISTINCT (kind, code, store_id)
);

ALTER SEQUENCE checkout_method_settings_revision_seq OWNED BY checkout_method_settings.revision;
```

The domain `checkoutmethod.Repository` (`List`, `Get`, `Upsert`, `Delete`) wraps raw storage and uses registered schemas to reject invalid writes and filter custom fields on reads. PostgreSQL implements the raw storage port. Application code and its tests use the wrapper with their storage adapter. Invalid settings produce validation errors. An invalid registered schema produces an internal error on write. Reads of that method keep its common fields, suppress its custom values, without interrupting reads of other methods. The domain repository validates each non-empty schema once per method kind and code and reports an invalid schema once through an optional callback. Runtime wiring passes a callback that uses the configured contextual logger. Schema lookups return immutable data for the lifetime of the repository. A database sequence supplies a fresh revision on every insert or replacement, including a delete and recreate. Upsert replaces the full row and returns its new revision. A read-modify-write drops previously stored values absent from the validated replacement, including fields rejected by a changed schema. Common-only saves with an empty schema clear all custom fields. Use the complete registered schema when editing installed methods. No seed rows: no rows means schema defaults, which reproduce today's behavior.

### Open method codes

- `shipping.ShippingMethod.IsValid` and `payment.PaymentMethod.IsValid` check the slug, not a fixed list. The named constants stay.
- New migration replaces `payments_method_check` and `shipments_method_check` with the slug regex.
- Stripe-specific branches that switch on the `stripe` code (SSR card step, confirmation notice, Stripe webhook handler) stay as they are.
- Refunds switch to a per-method lookup (`payRegistry.Refunder(p.Method)`) instead of "every non-manual payment goes to the Stripe refunder" (`internal/application/returns/service.go:830`, `cmd/api/wire_services.go:1222`, `internal/interfaces/http/admin/refund_admin.go:84`). A method without a refunder is refunded offline, like manual today (my call).

### Explicit registration with schema (extension point)

Internal (`internal/platform/plugin`):

- `RegisterShippingMethod(provider shipping.Provider, schema checkoutmethod.Schema)`
- `RegisterPaymentMethod(provider payment.Provider, schema checkoutmethod.Schema)`
- The existing `RegisterShippingRateProvider` / `RegisterPaymentProvider` stay as wrappers with an empty schema (common fields only).

Shipping provider contract gains the inputs it needs:

```go
type QuoteRequest struct {
    CartID    string
    Currency  string
    ItemCount int
    Country   string       // may be "" on the public rates endpoint
    Subtotal  shared.Money // see "order total" below
    Fields    map[string]any // effective method fields for this store
}
CalculateRate(ctx, QuoteRequest) (ShippingRate, error)
```

This changes an internal interface only; shipping and payment providers are not in `pkg/pluginsdk` today. Payment `Initiate` gets the effective fields the same way (via an `InitiateRequest` or an added argument; the builder chooses the smaller diff).

Core methods declare schemas:

| Method | Fields | Defaults |
| --- | --- | --- |
| `flat_rate` | `amount` (money, store scope) | 500; enabled only when no other shipping method is registered (today's fallback rule); title "Flat Rate Shipping" |
| `manual` | `instructions` (text, store scope) | enabled (core always registers it today, `plugins/core/register.go:43`); title "Manual payment"; today's payment-step text |
| `stripe` | `publishable_key` (string, global), `secret_key` (secret, env `SHOPANDA_PAYMENT_STRIPE_SECRET_KEY`), `webhook_secret` (secret, env) | enabled = `payment.stripe.enabled`; title "Stripe"; publishable key default from YAML |

Behavior changes from the registration rules: `flat_rate` is always registered (no longer only a fallback), so the admin can switch it on beside a plugin method. Stripe is registered whenever the env secret is present; the admin switch decides whether shoppers see it. `payment.stripe.enabled` becomes the default for that switch.

Stripe webhook (my call): the route is mounted whenever `SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET` is set, independent of the admin switch, so pending payments still settle after the admin turns Stripe off. The startup error for "YAML enabled but no webhook secret" stays as today (`cmd/api/stripe_webhook.go`).

`pkg/pluginsdk` (last two PRs): `Host.RegisterShippingMethod` / `Host.RegisterPaymentMethod` with `extapi` types (`extapi.MethodSchema`, `extapi.ShippingQuoteRequest`, `extapi.PaymentRequest` / `PaymentResult` with `Pending`) adapted to the internal ones, plus a reference plugin.

Async plugin payments (user, 2026-12-05): a plugin method may return `Pending` and later settle the payment from its own webhook route through a new capability port (`Need(CapPayments)` + `Host.Payments()`: `MarkPaid(ctx, paymentID, providerRef)` / `MarkFailed(...)`). The port reuses the core payment settler and late-payment handling the Stripe webhook uses, is idempotent, and refuses a payment whose method is not the calling plugin's. Webhook signature checks stay inside the plugin.

### Checkout honors settings (application layer)

A service `checkoutmethod.Availability` (in `internal/application/checkoutmethod`) is built from the registries, the repository, and the shipping-zone repository:

- `Shipping(ctx, Query) []ShippingOption` and `Payment(ctx, Query) []PaymentOption`.
- `Query`: store (from `store.FromContext`), country, currency, order total.
- Filter: registered ∧ enabled ∧ (country ∈ allowed countries, where empty means every sell-to country) ∧ min ≤ total ≤ max. Sort by sort order, then code.
- Each option carries the provider, effective title, and effective fields.

Users of the service:

- `QuoteShippingStep`: a requested code missing from the list → 422 "selected shipping method is unavailable". An empty code → the first option (replaces the hard-coded flat_rate preference).
- Payment (my call): a new early checkout step validates the payment method before `reserve_inventory` / `create_order`, so an unavailable method never reserves stock or creates an order. Min/max for payment uses the pricing total at that point. The initiate step keeps resolving the provider as a safety net. An empty code → the first option.
- SSR checkout shipping and payment lists. Titles come from settings; the Stripe publishable key is read per request from effective settings.
- Manual `instructions` (user, 2026-12-05) show on the payment step and on the order confirmation page (store-scoped value for the order's store). The default text no longer promises details that are not shown.
- `GET /api/v1/shipping/rates` (behind `requireAuth`): optional `country` query param; without it no country filter. Min/max is not applied there (the endpoint has no cart total); checkout enforces both.
- New `GET /api/v1/checkout/payment-methods` (my call, PR-2004): headless clients get `code`, `title`, `instructions` for the current store, optional `country`. Today no endpoint lists payment methods.

Compare store limits against the items subtotal after discounts, before shipping and store credit, in the store currency. If a known quote or checkout total is in a different currency, methods with limits are unavailable until a subtotal in the store currency is available. When the total is unknown, the rates preview may defer this check to checkout.

### Admin API

- `GET /api/v1/admin/checkout-methods?kind=shipping|payment&store_id=` → per method: `code`, `registered`, `schema`, `global`, `store` (when a store is selected), `effective`, secret status. The repository supplies schema-filtered scope rows. For unregistered methods it omits all custom field values. Secret status comes from the environment, and even rows inserted outside the admin API must be filtered.
- `PUT /api/v1/admin/checkout-methods/{kind}/{code}?store_id=` with `{ "values": {...}, "inherit": ["title", …] }`. Validate against the schema and refuse secret, unknown, and out-of-scope fields, including global order limits. Require a revision precondition for mutations. Check it atomically at replace or delete time and reject stale edits. Audit through `admin.Auditor`.
- Permissions (my call): shipping methods → `shipping.read` / `shipping.write`; payment methods → `settings.read` / `settings.write`. No new permission.
- Rows for a code that is no longer registered are listed as "not installed" and ignored by checkout.

### Admin UI

- Operations → Shipping: a "Shipping methods" section first (table: switch, title, code, sort order, Edit). The edit panel renders fields from the schema. With a store selected (existing scope banner), each store-scoped field gets a "Use default" checkbox; global fields are read-only there with a note.
- Operations → Payments: the same component for payment methods. Secret fields show "Set in environment: yes/no" and the env var name.

## PR plan (target `dev`, PR-2000+)

| PR | Scope |
| --- | --- |
| PR-2000 | Phase 20 docs (this design, README, ROADMAP, prs index); domain `checkoutmethod` (settings, schema, effective resolution); migration + Postgres repo. No behavior change. |
| PR-2001 | Open method codes: slug validation for shipping/payment methods; migration replacing both CHECKs. |
| PR-2002 | Explicit registration with schema; refunds routed per method; Stripe webhook mounted on env secret; `QuoteRequest` / payment request carry effective fields; core `flat_rate`, `manual`, `stripe` declare schemas; flat rate always registered. |
| PR-2003 | Checkout shipping follows settings (availability service, quote step, SSR list, rates endpoint). |
| PR-2004 | Checkout payment follows settings (early validation step, SSR list, titles, manual instructions on payment step and confirmation page, Stripe publishable key from settings, `GET /api/v1/checkout/payment-methods`). |
| PR-2005 | Admin API for method settings (list, schema, scoped save, audit, redaction). |
| PR-2006 | Admin UI: shipping methods list and edit form. |
| PR-2007 | Admin UI: payment methods list and edit form. |
| PR-2008 | `pkg/pluginsdk` registration of shipping and payment methods (sync results) + reference plugin + PLUGINS.md / EXTENSION_POINTS.md. |
| PR-2009 | Payment settle port for plugins (`CapPayments`: mark paid / failed from a plugin webhook), pending support in the reference plugin, docs. |

Each PR ships its spec in `docs/phase-20-checkout-methods/prs/` and the product docs it touches (C4, PLUGINS.md, DEPLOYMENT.md, RUNBOOK.md, MERCHANT.md, `config.example.yaml`).

## Left to the builder

- Package names and file layout inside the layers above.
- Payment request shape (new struct vs added argument).
- Whether the availability service caches settings (start without a cache; the table is small).
- Exact admin markup, reusing existing settings components and the scope banner.
