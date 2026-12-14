# Phase 20 — Payment and shipping methods: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Admin can enable, disable, and configure payment and shipping methods (with store scope), and checkout follows it.

**Architecture:** New domain package `checkoutmethod` holds per-scope settings, method schemas, and a pure resolver (schema defaults ← global row ← store row). Postgres table `checkout_method_settings` stores rows. Later PRs add explicit schema registration, an application availability service used by checkout, an admin API and UI, and SDK exposure.

**Tech Stack:** Go, Postgres 17 (pgx stdlib), vanilla-JS admin SPA.

**Spec:** [`DESIGN.md`](DESIGN.md) (approved 2026-12-05). Order and status: [`ROADMAP.md`](ROADMAP.md).

## Global Constraints

- PRs target `dev`; branch `pr-20-<num>-<slug>`; commit title `PR-NNNN: <sentence>.`; commit/push only when the user asks.
- Method code: `^[a-z][a-z0-9_]{1,31}$`. Kind: `shipping` | `payment`.
- Reserved common keys (not allowed as schema field keys): `enabled`, `title`, `sort_order`, `allowed_countries`, `min_order_total`, `max_order_total`.
- Order limits are store-only, in minor units (`int64`) of the store currency. Availability only compares totals in that currency.
- No rows → behavior identical to today.
- Secrets are never stored or returned; secret fields carry `EnvVar` only.
- Domain has no DB/HTTP imports (`AGENTS.md`).
- Each PR ships its spec `docs/phase-20-checkout-methods/prs/PR-<id>.md` + index row + touched product docs.
- Local checks only (GitHub CI is down): `make check` and targeted `go test`; Postgres tests need `SHOPANDA_TEST_DSN` (use a private container, not other sessions' DBs).

## Review Focus

1. A store row that sets only `title` must still inherit `enabled`/`sort_order`/countries from global — per-field, not per-row inheritance.
2. `allowed_countries = '{}'` (explicit "all") vs `NULL` (inherit) must survive the Postgres round-trip distinctly.
3. A store-layer value for a field whose spec scope is `global` must be ignored by the resolver.
4. Lowercase / padded country codes (`" pl"`) are normalized to `PL`; invalid ones (`"POL"`) are refused.
5. Deleting a store removes its override rows (FK cascade), global rows stay.

---

## PR-2000 — Method settings storage (no behavior change)

Branch: `pr-20-2000-method-settings-store` (worktree `/home/karolk/Documents/projects/shopanda-methods`).

### Task 1: Domain types, validation, resolver

**Files:**
- Create: `internal/domain/checkoutmethod/kind.go`, `settings.go`, `schema.go`, `resolve.go`, `repository.go`
- Test: `internal/domain/checkoutmethod/settings_test.go`, `schema_test.go`, `resolve_test.go`

**Interfaces — Produces:**

```go
package checkoutmethod

type Kind string
const ( KindShipping Kind = "shipping"; KindPayment Kind = "payment" )
func (k Kind) IsValid() bool
func ValidCode(code string) bool // ^[a-z][a-z0-9_]{1,31}$

// Settings is one scope layer. nil / missing = inherit.
type Settings struct {
    Kind             Kind
    Code             string
    StoreID          string // "" = global
    Enabled          *bool
    Title            *string
    SortOrder        *int
    AllowedCountries *[]string // non-nil empty = every sell-to country
    MinOrderTotal    *int64
    MaxOrderTotal    *int64
    Fields           map[string]any
    UpdatedAt        time.Time
}
func (s *Settings) Normalize() error // validates + normalizes in place

type FieldType string  // "string" "text" "int" "money" "bool" "select"
type FieldScope string // "global" "store"
type FieldSpec struct {
    Key, Label, Description string
    Type    FieldType
    Options []string // select only
    Scope   FieldScope
    Default any
    Secret  bool
    EnvVar  string // required when Secret
}
type Schema struct {
    DefaultTitle     string
    DefaultSortOrder int
    DefaultEnabled   bool
    Fields           []FieldSpec
}
func (s Schema) Validate() error
func (s Schema) Field(key string) (FieldSpec, bool)

type Effective struct {
    Enabled          bool
    Title            string
    SortOrder        int
    AllowedCountries []string // empty = every sell-to country
    MinOrderTotal    *int64   // nil = no limit
    MaxOrderTotal    *int64
    Fields           map[string]any // non-secret fields only, defaults applied
}
func Resolve(schema Schema, global, store *Settings) Effective

type Repository interface {
    List(ctx context.Context, kind Kind) ([]Settings, error) // all scopes, ordered code, store_id NULLS FIRST
    Get(ctx context.Context, kind Kind, code, storeID string) (*Settings, error) // (nil, nil) on miss
    Upsert(ctx context.Context, s Settings) (int64, error) // Schema-validated replacement; returns new revision
    Delete(ctx context.Context, kind Kind, code, storeID string) error // missing = nil
}
```

- [ ] **Step 1: Write failing tests**

`settings_test.go`:
- `TestValidCode`: true for `flat_rate`, `payu`, `p24`; false for `""`, `a`, `Flat`, `1abc`, `flat-rate`, 33-char string.
- `TestSettingsNormalize_Countries`: `[" pl","de"]` → `["PL","DE"]`; `["POL"]` → error; `&[]string{}` stays non-nil empty.
- `TestSettingsNormalize_Totals`: negative min → error; min 1000 > max 500 → error; min only → ok.
- `TestSettingsNormalize_TitleTrimmed`: `"  Kurier "` → `"Kurier"`; `"   "` → error.
- `TestSettingsNormalize_RejectsReservedFieldKeys`: `Fields{"title": "x"}` → error.
- `TestSettingsNormalize_InvalidKindOrCode` → error.

`schema_test.go`:
- `TestSchemaValidate`: duplicate key → error; reserved key `enabled` → error; `Secret` without `EnvVar` → error; `Secret` with `Default` → error; `select` without `Options` → error; unknown type/scope → error; valid flat-rate-like schema (`amount`, money, store, default `int64(500)`) → nil.

`resolve_test.go`:
- `TestResolve_NoRows_UsesSchemaDefaults`: `Enabled=DefaultEnabled`, `Title=DefaultTitle`, `SortOrder=DefaultSortOrder`, `Fields["amount"]==int64(500)`, `AllowedCountries` empty, min/max nil.
- `TestResolve_GlobalOverridesDefaults`.
- `TestResolve_StoreOverridesPerField`: global `{Enabled:false, Title:"Flat"}`, store `{Title:"Kurier"}` → `Enabled=false`, `Title="Kurier"` (Review Focus 1).
- `TestResolve_StoreIgnoredForGlobalScopedField`: spec `publishable_key` scope global; store row sets it → global value wins (Review Focus 3).
- `TestResolve_SecretFieldsOmitted`: secret spec never appears in `Fields` even if a row carries the key.
- `TestResolve_UnknownRowFieldsIgnored`.
- `TestResolve_ExplicitEmptyCountriesOverridesGlobalList`: global `["PL"]`, store `&[]string{}` → empty.

- [ ] **Step 2: Run, expect FAIL (package does not exist)**

Run: `go test ./internal/domain/checkoutmethod/ -count=1`

- [ ] **Step 3: Implement the files above** (stdlib and the shared `apperror` types; country check = 2 ASCII letters after `strings.ToUpper(strings.TrimSpace(...))`, `UK`→`GB` like `shipping.ActiveCountryCodes`).

- [ ] **Step 4: Run, expect PASS**

Run: `go test ./internal/domain/checkoutmethod/ -count=1 -race`

### Task 2: Migration + Postgres repository

**Files:**
- Create: `migrations/138_create_checkout_method_settings.sql` (DDL exactly as in DESIGN.md "Storage")
- Create: `internal/infrastructure/postgres/checkout_method_settings_repo.go`
- Test: `internal/infrastructure/postgres/checkout_method_settings_repo_test.go`

**Interfaces:**
- Consumes: `checkoutmethod.Settings`, `checkoutmethod.Repository`.
- Produces: a plain PostgreSQL `checkoutmethod.RawRepository` via `NewCheckoutMethodSettingsRepo(db)` and the domain `checkoutmethod.NewSchemaRepository(raw, schemaFor, onInvalidSchema)` wrapper. PR-2002/2003 wire the wrapper to the registered payment and shipping schemas. Use an empty schema for unregistered methods.

- [ ] **Step 1: Write failing tests** (pattern: `testDB(t)` + `ensureProductsTable(t, db)` from `product_repo_test.go`; cleanup `DELETE FROM checkout_method_settings`)
- `TestCheckoutMethodSettingsRepo_NilDB` → error.
- `TestCheckoutMethodSettingsRepo_UpsertGetGlobal`: all fields set, `Get` returns equal values; second `Upsert` replaces (title changed, `Enabled` back to nil).
- `TestCheckoutMethodSettingsRepo_NullVsEmptyCountries` (Review Focus 2): row A `AllowedCountries=nil` → `Get` nil; row B `&[]string{}` → non-nil empty.
- `TestCheckoutMethodSettingsRepo_StoreRowSeparateFromGlobal`: same kind+code, global and store `s1` coexist; `List` returns global first.
- `TestCheckoutMethodSettingsRepo_GetMiss` → `(nil, nil)`.
- `TestCheckoutMethodSettingsRepo_Delete` (missing key → nil).
- `TestCheckoutMethodSettingsRepo_StoreDeleteCascades` (Review Focus 5): insert store row into `stores`, upsert override, delete store → `Get` nil, global row still present.
- `TestCheckoutMethodSettingsRepo_FieldsRoundTrip`: `Fields{"amount": int64(700), "note": "x"}` → JSON numbers retain precision as `json.Number`; resolve `money` and `int` to `int64` and verify the actual database-to-resolver path.
- `TestCheckoutMethodSettingsRepo_RejectsInvalid`: bad code → error before SQL.

- [ ] **Step 2: Start a private test DB and run, expect FAIL**

```bash
docker run -d --name shopanda-phase20-testpg -e POSTGRES_PASSWORD=test -e POSTGRES_DB=shopanda_test -p 127.0.0.1:55450:5432 postgres:17-alpine
SHOPANDA_TEST_DSN='postgres://postgres:test@127.0.0.1:55450/shopanda_test?sslmode=disable' go test ./internal/infrastructure/postgres/ -run CheckoutMethodSettings -count=1
```

- [ ] **Step 3: Implement migration and repo.** Upsert = `INSERT … ON CONFLICT (kind, code, store_id) DO UPDATE SET …, updated_at = now(), revision = nextval(…)`; `store_id` `""` ↔ `NULL`; arrays via `pgTypeScanner`; `fields` via `encoding/json`.

- [ ] **Step 4: Run, expect PASS** (same command) plus `go test ./internal/infrastructure/postgres/ -run 'Zone|Config' -count=1` to confirm migrations still apply.

### Task 3: Phase 20 docs + PR spec

**Files:**
- Create: `docs/phase-20-checkout-methods/README.md`, `ROADMAP.md`, `prs/README.md`, `prs/PR-2000.md`
- Modify: `docs/README.md` (phase list), `docs/diagrams/c4-component.md` (new domain port + Postgres adapter, "not wired yet")

- [ ] **Step 1:** README (intent, status Active, link DESIGN/PLAN/ROADMAP), ROADMAP (PR-2000…2009 table from DESIGN), prs index (PR-2000 done, rest planned), PR-2000 spec (summary, scope, validation commands actually run, artifact checklist: PLUGINS.md / DEPLOYMENT.md / config.example.yaml "no change").
- [ ] **Step 2:** `make check` → passes except the known pre-existing `internal/application/cart` failure (`TestService_UpdateItemQuantity_DynamicBundleLeaf_StampedLine_EmptyRequest`); `bash scripts/ci/docs-policy_test.sh` if it applies to `dev`.
- [ ] **Step 3:** Ask the user before commit / push / PR. PR description in Polish per `~/.claude/CLAUDE.md`.

---

## PR-2001 — Open method codes

Branch `pr-20-2001-open-method-codes`. Depends on PR-2000 (`checkoutmethod.ValidCode`).

**Files:** `internal/domain/shipping/shipment.go` (`ShippingMethod.IsValid`), `internal/domain/payment/payment.go` (`PaymentMethod.IsValid`), `migrations/139_open_method_codes.sql`, tests next to each.

- [ ] Tests first:
  - `TestShippingMethod_IsValid_Slug`: `flat_rate`, `inpost_locker`, `dpd` true; `""`, `Flat`, `a-b` false.
  - `TestPaymentMethod_IsValid_Slug`: `manual`, `stripe`, `payu`, `p24` true; invalid as above false.
  - `TestProviderRegistry_RegistersPluginCode` (both registries): a fake provider with code `payu` / `inpost_locker` registers and resolves.
  - Postgres (`payment_repo_test.go`, `shipping_repo_test.go`): saving a payment with `payu` and a shipment with `inpost_locker` succeeds; `Bad-Code` is refused by the CHECK.
- [ ] Implement: `IsValid` calls `checkoutmethod.ValidCode` (domain → domain import is allowed). Keep named constants. Update the comments that say "keep CHECK in sync with this list".
- [ ] Migration 139: drop `payments_method_check` / `shipments_method_check`, add `CHECK (method ~ '^[a-z][a-z0-9_]{1,31}$')`.
- [ ] Grep every `switch` on method codes (`payment.MethodStripe`, `payment.MethodManual`, `shipping.MethodFlatRate`) and confirm an unknown code takes a safe default branch; list them in the PR spec.
- [ ] Docs: PR spec, prs index; C4 no change.

## PR-2002 — Explicit registration with schema (shipping + payment)

Branch `pr-20-2002-method-registration`. Depends on PR-2000, PR-2001.

Validate schemas at registration before accepting providers. Freeze registration after plugin init and before building the repository or serving routes. Reject duplicates and late registrations. Use a concurrent-safe lookup over the frozen registry and copy schema fields and options before caching so mutable slices cannot alter a validated schema. Verify that repeated reads reuse the lookup for each method kind and code. The repository reports invalid schemas at most once per method kind and code. Wire a contextual logger callback when PR-2003 starts using the repository.

### Shipping part

- `internal/domain/shipping/provider.go`:
  ```go
  type QuoteRequest struct {
      CartID    string
      Currency  string
      ItemCount int
      Fields    map[string]any // effective non-secret method fields
  }
  type Provider interface {
      Method() ShippingMethod
      CalculateRate(ctx context.Context, req QuoteRequest) (ShippingRate, error)
  }
  ```
  Update every caller (quote step, SSR `checkoutRates`, `storefront/shipping.go`, tests, `ports/snapshot.go` if it calls it).
- `shipping.ProviderRegistry` stores `Schema` per method: `Register(p Provider, schema checkoutmethod.Schema)` (validates schema), `Schema(method) (checkoutmethod.Schema, bool)`. `DefaultMethod` / `Resolve` stay for now (PR-2003 replaces their use in checkout).
- `internal/infrastructure/flatrate/provider.go`: one constructor `NewProvider()`; amount from `req.Fields["amount"]` (resolved as `int64`; reject negative amounts); label stays "Flat Rate Shipping" as fallback (title comes from settings in PR-2003). Export `func Schema(soleMethod bool) checkoutmethod.Schema`: field `amount` (money, store scope, default `int64(500)`), `DefaultTitle "Flat Rate Shipping"`, `DefaultEnabled = soleMethod`, `DefaultSortOrder 10`.
- `cmd/api/providers.go:resolveShippingRegistry`: always register flat rate; `soleMethod = (plugin registry empty)`. Order: plugin methods first, flat rate last (keeps today's default when a plugin is present).
- Tests:
  - `TestFlatRate_AmountFromFields` (700 → 7.00 in `PLN`), `TestFlatRate_DefaultAmountWhenFieldMissing` (500), `TestFlatRate_RejectsNegativeOrFractional`.
  - `TestResolveShippingRegistry_NoPlugin_FlatRateEnabledByDefault`, `TestResolveShippingRegistry_WithPlugin_FlatRateRegisteredButDisabledByDefault`.

### Payment part

- `internal/domain/payment/provider.go`: `Initiate(ctx context.Context, p *Payment, fields map[string]any) (ProviderResult, error)` (smaller diff than a new struct; builder may switch to `InitiateRequest` if it reads better — note in spec).
- `payment.ProviderRegistry.Register(p, schema)` + `Schema(method)`.
- `internal/infrastructure/manualpay`: `Schema()` with `instructions` (text, store scope, default: "Place the order. You will receive payment details from the shop." — no promise of details on a page that does not show them), `DefaultTitle "Manual payment"`, `DefaultEnabled true`, `DefaultSortOrder 10`.
- `internal/infrastructure/stripepay`: `Schema(cfg)` with `publishable_key` (string, global, default `cfg.Payment.Stripe.PublishableKey`), `secret_key` (secret, `EnvVar SHOPANDA_PAYMENT_STRIPE_SECRET_KEY`), `webhook_secret` (secret, `EnvVar SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET`); `DefaultTitle "Stripe"`, `DefaultEnabled = cfg.Payment.Stripe.Enabled`, `DefaultSortOrder 20`.
- Register Stripe when its API secret is set, even when checkout is disabled. Payment checkout uses schema `DefaultEnabled`; refunds and webhook settlement retain access to disabled methods.
- Stripe webhook (`cmd/api/wire_services.go` ~1203, `cmd/api/stripe_webhook.go`): mount when the env webhook secret is set; keep the startup error for "YAML enabled + secret key but no webhook secret".
- Refunds: replace the Stripe-only refunder with per-method lookup — `returns.Service` gets the registry (or a `func(payment.PaymentMethod) (payment.Refunder, bool)`), `sendsProviderRefund` = refunder exists for `p.Method` ∧ `ProviderRef != ""`; `admin.RefundHandler` resolves the refunder per payment. A registered method without a refunder is refunded offline. A removed provider fails closed.
- `plugin.App`: `RegisterShippingMethod(p, schema)`, `RegisterPaymentMethod(p, schema)`; old `RegisterShippingRateProvider` / `RegisterPaymentProvider` call them with `checkoutmethod.Schema{DefaultTitle: string(code), DefaultEnabled: true}`.
- Tests:
  - `TestStripeWebhook_MountedWhenSecretSet`.
  - `TestReturns_RefundRoutedPerMethod` (fake `payu` refunder called; method without refunder → offline, no Stripe call).
  - `TestManualPay_InitiateIgnoresFields`.
- Docs: PR spec; `PLUGINS.md` (new register funcs, schema); `DEPLOYMENT.md` + `RUNBOOK.md` (Stripe webhook mounted on env secret); `config.example.yaml` comment; C4 component (schemas on registries).

No checkout behavior change: flat rate is registered beside plugin methods but disabled by default, and checkout only starts reading the switch in PR-2003. **Until PR-2003 lands, the quote step and SSR must skip methods whose schema `DefaultEnabled` is false** (one-line guard in this PR, removed in PR-2003).

## PR-2003 — Checkout follows shipping method settings

Branch `pr-20-2003-checkout-shipping-methods`. Depends on PR-2002.

**New application package** `internal/application/checkoutmethod`:

```go
type Query struct {
    StoreID  string       // store.FromContext(ctx); "" = global only
    StoreCurrency string
    Country  string       // "" = no country filter
    Currency string
    Total    *shared.Money // nil = no min/max filter
}
type ShippingOption struct {
    Code      shipping.ShippingMethod
    Title     string
    SortOrder int
    Provider  shipping.Provider
    Fields    map[string]any
}
type Availability struct { /* shipping registry, checkoutmethod.Repository, shipping zone lister */ }
func NewAvailability(ship *shipping.ProviderRegistry, repo checkoutmethod.Repository, zones zoneLister) *Availability
func (a *Availability) Shipping(ctx context.Context, q Query) ([]ShippingOption, error)
```

Filter rule (both kinds): registered ∧ `Effective.Enabled` ∧ country rule ∧ total rule; sort `SortOrder`, then code.
- Country rule: the country must be in an active sell-to zone. A non-empty `AllowedCountries` adds a method-specific restriction. Skip when `q.Country == ""`.
- Total rule: defer when `q.Total == nil`; if a bound exists and the currency differs from the store currency, the method is unavailable. Otherwise require `min ≤ total.Amount() ≤ max` (nil bound = open). Keep the malformed-limit diagnostic when reporting unavailable methods.
- Rows for unregistered codes are ignored. Repo errors → returned (checkout 500), not "no methods".

**Callers:**
- `QuoteShippingStep` takes `*checkoutmethod.Availability` instead of the registry. Query: store from ctx, country = `cctx.Input.Address.Country` (normalized like `service.go:131`), total = pricing subtotal minus discounts (`pctx.Subtotal - pctx.DiscountsTotal`), floored at zero. Requested code not in options → `apperror.Validation("selected shipping method is unavailable")`; empty code → first option that quotes successfully; no options → `apperror.Validation("no shipping method is available for this address")`. `quote.Rate.Label` = option title.
- SSR `checkoutRates` (`storefront_checkout.go` ~983): build from `Availability.Shipping` with the draft address country and the subtotal from the checkout pricing pipeline; label = title; keep "No shipping rates…" copy when empty. `StorefrontHandler.WithCheckout` takes the availability service instead of `[]shipping.Provider`.
- `GET /api/v1/shipping/rates`: optional `country`; uses `Availability.Shipping` with `Total=nil`; `method` + `label` = code + title.
- Wiring: `cmd/api/wire_services.go` builds `Availability` with the schema-filtered PostgreSQL checkout method settings repository and the zone repo. Use the frozen registry lookup and a contextual log callback. Keep country and subtotal in the availability query, and add provider-facing quote facts only with a shared source and a quote-parity test.

**Tests** (`internal/application/checkoutmethod/availability_test.go` with in-memory repo fakes):
- `TestShipping_NoRows_TodayDefaults` (only flat rate, 500).
- `TestShipping_DisabledHidden`, `TestShipping_SortOrderThenCode`, `TestShipping_StoreOverrideTitleAndEnabled`.
- `TestShipping_CountryAllowList` (PL allowed, DE refused), `TestShipping_EmptyAllowListMeansSellTo`.
- `TestShipping_MinMaxTotal` (min 10000: total 9999 hidden, 10000 shown; max inclusive), `TestShipping_StoreTotalLimits`.
- `TestShipping_UnregisteredRowIgnored`.
- Checkout: `TestQuoteShipping_DisabledMethod422`, `TestQuoteShipping_EmptyCodePicksFirstBySortOrder`, `TestQuoteShipping_FlatRateAmountFromStoreOverride` (store PLN 1500 → 15.00).
- Storefront: `TestStorefrontCheckoutRates_UsesTitlesAndOrder`, `TestShippingRatesAPI_CountryFilter`.

**Docs:** PR spec; MERCHANT.md (shipping methods behavior); C4 component (`Availability`); RUNBOOK (empty method list troubleshooting: all disabled / country not allowed / min-max).

## PR-2004 — Checkout follows payment method settings

Branch `pr-20-2004-checkout-payment-methods`. Depends on PR-2003 (shares `Availability`).

- `Availability.Payment(ctx, Query) ([]PaymentOption, error)`; `PaymentOption{Code payment.PaymentMethod; Title string; SortOrder int; Provider payment.Provider; Fields map[string]any}` (non-secret fields only; `instructions` for manual).
- New core checkout step `check_payment_method` after `recalculate_pricing`, before `quote_shipping`/`reserve_inventory`: resolves the option for `Input.PaymentMethod` (empty → first) with country from the address and total from pricing; unavailable → `apperror.Validation("selected payment method is unavailable")`; stores the chosen option in meta (`payment_option`). Append to `CoreStepCatalog` (`position.go`) and alias `"payment_method"`; check plugin step positioning tests.
- `InitiatePaymentStep` uses the meta option (provider + fields); keeps registry resolve as fallback with an error log.
- SSR payment list (`storefrontCheckoutPaymentMethods` ~1104): from `Availability.Payment`; label = title; manual instructions = `instructions` field split by blank lines; Stripe flag stays keyed on code `stripe`.
- Stripe registers when `SHOPANDA_PAYMENT_STRIPE_SECRET_KEY` is set. YAML `enabled` seeds the admin default; the availability service applies the stored switch.
- Stripe publishable key: read per request from `PaymentOption.Fields["publishable_key"]`; drop `WithStripePublishableKey` boot value (or keep as fallback default only).
- Confirmation page (`themes/default/templates/checkout_confirm.html` + its handler): when the order's payment method is `manual`, show effective `instructions` for the order's store. Theme slot doc if markup changes (`THEME_SLOTS.md`).
- `GET /api/v1/checkout/payment-methods?country=` (storefront API, same auth as `/shipping/rates`): `[{code,title,instructions?}]` for the current store, total from the current cart if one is in session, else no total filter.
- Tests: `TestPayment_DisabledHidden`, `TestPayment_StripeHiddenWhenSwitchOffEvenIfRegistered`, `TestCheckPaymentMethod_Unavailable422_NoOrderCreated` (assert no reservation / order), `TestCheckPaymentMethod_EmptyPicksFirst`, `TestStorefrontPaymentList_TitlesInstructions`, `TestConfirmPage_ShowsManualInstructions`, `TestPaymentMethodsAPI`.
- Docs: PR spec; MERCHANT.md; THEME_SLOTS.md (if markup changed); DEVELOPER.md (new core step name); C4.

## PR-2005 — Admin API for method settings

Branch `pr-20-2005-admin-methods-api`. Depends on PR-2002 (schemas); can land before PR-2003/2004.

- Handler `internal/interfaces/http/admin/checkout_method_admin.go`:
  - `GET /api/v1/admin/checkout-methods?kind=shipping|payment&store_id=` → `{"methods":[{code, kind, registered, title_default, schema:{fields:[…]}, global:{…}|null, store:{…}|null, effective:{…}, secrets:{key:{env_var, set:bool}}}]}`. Registered methods first (by effective sort order), then "not installed" rows. Serialize scope rows from the domain schema repository. Application tests must wrap their raw storage fake with the same domain repository. Return the row revision for conditional edits.
  - `PUT /api/v1/admin/checkout-methods/{kind}/{code}?store_id=` body `{"values":{"enabled":true,"title":"…","amount":700,…},"inherit":["title"]}`. Common keys map to columns; reject global overrides for monetary method fields and require store-currency amounts; Validate custom values with `Schema.NormalizeFields` so PUT uses the same rules as storage and resolution. Secret key → 422. Field with scope `global` while `store_id` set → 422. `inherit` deletes the key at that scope. Global min/max → 422. Empty row after inherit → delete row. Full replacement drops fields no longer accepted by the current schema. Return the revision from the successful mutation. Require conditional mutations using the row revision (or an absent-row precondition on create). Add `UpsertIf` and `DeleteIf` and compare the revision in the same SQL statement as the mutation. Reject stale requests with 412, including after delete and recreate.
  - Unknown kind / unregistered code on PUT → 404.
- Permissions: `shipping.read|write` for kind shipping, `settings.read|write` for payment (`internal/domain/rbac/permission.go`); route registration in `cmd/api/wire_routes.go` next to shipping zone admin.
- Audit: `admin.Auditor` with `settings.change`, resource `checkout_method`, id `kind:code`, details `store_id` + changed keys (no values for secrets — there are none stored).
- Tests: list shape incl. secret status from a fake getenv; raw DB rows with secret and unregistered values never expose them in any response scope; stale update/delete and concurrent create are rejected; store override + inherit; secret refused; global field on store scope refused; permission 403 for each kind; audit entry written.
- Docs: PR spec; DEVELOPER.md admin API list (if such a list exists); C4.

## PR-2006 — Admin UI: shipping methods

Branch `pr-20-2006-admin-shipping-methods-ui`. Depends on PR-2005.

- New `internal/interfaces/http/admin/dist/checkout_methods_admin_ui.js` (shared by PR-2007; pure render/parse helpers exported for node tests, like `store_information_admin_ui.js`), loaded from `index.html`.
- Operations → Shipping (`renderShippingSettingsPage`, `admin.js` ~9758): new first section "Shipping methods": table (switch, title, code, sort order, "not installed" badge, Edit). Switch saves immediately (`PUT` with `enabled`). Edit opens inline panel: common fields (title, sort order, allowed countries as ISO codes comma list validated against sell-to countries, min/max shown only in a selected store and entered in that store currency), then schema fields. With a store selected in the scope banner: "Use default" checkbox per store-scoped field (checked → `inherit`), global fields read-only with a note "Set in default scope".
- Copy (English, matches admin): "Shipping methods", "Use default", "Only these countries (empty = all countries you sell to)", "Minimum order total", "Maximum order total".
- Tests: node UI test (`checkout_methods_admin_ui_node_test.go` + `.test.js`) for render (switch state, inherit checkbox, read-only global field) and payload build (inherit list, money parse "7,00" → 700); Go test that `index.html` loads the script.
- Docs: PR spec; MERCHANT.md (how to switch/configure shipping methods; screenshot optional).

## PR-2007 — Admin UI: payment methods

Branch `pr-20-2007-admin-payment-methods-ui`. Depends on PR-2006 (shared component).

- Operations → Payments (`renderPaymentSettingsPage` ~9787): "Payment methods" section before "Currency & Display", same component with `kind=payment`. Secret fields: "Set in environment: yes/no" + env var name, never an input. `instructions` as textarea.
- Remove the misleading Integrations copy / refund hint that points at YAML-only Stripe setup if it no longer matches (`admin.js` ~12936, ~14371).
- Tests: node UI test for secret status rendering and textarea; payload never includes secret keys.
- Docs: PR spec; MERCHANT.md; RUNBOOK (Stripe on/off now in admin; keys still env).

## PR-2008 — SDK: plugin shipping and payment methods

Branch `pr-20-2008-sdk-checkout-methods`. Depends on PR-2002 (+ PR-2003/2004 for checkout to show them).

- `pkg/extapi`: `MethodSchema`, `MethodField` (mirror of `checkoutmethod` types, no internal imports), `ShippingQuoteRequest{CartID, Currency, ItemCount, Country, SubtotalMinor int64, Fields}`, `ShippingQuote{Ref, AmountMinor int64, Label}`, `PaymentRequest{PaymentID, OrderID, AmountMinor, Currency, Fields}`, `PaymentResult{Ref, Approved, Pending, ClientSecret}`.
- `pkg/pluginsdk.Host`: `RegisterShippingMethod(code string, schema extapi.MethodSchema, quote func(ctx, extapi.ShippingQuoteRequest) (extapi.ShippingQuote, error)) error`, `RegisterPaymentMethod(code string, schema extapi.MethodSchema, initiate func(ctx, extapi.PaymentRequest) (extapi.PaymentResult, error)) error`; adapters in `pkg/pluginsdk` wrap them into internal providers (code validated by `checkoutmethod.ValidCode`, collision with core code → error).
- Reference plugin `plugins/extref` (or new `plugins/examplemethods`): shipping `example_pickup` (amount field, store scope) and payment `example_cod` (sync approve).
- Tests: adapter round-trip (money conversion, fields passed), duplicate code error, reference plugin shows up in `Availability` and admin list (integration-ish test with fakes).
- Docs: PR spec; PLUGINS.md; EXTENSION_POINTS.md quick catalog row; AGENTS.md "Extension recipes" row; DEVELOPER.md.

## PR-2009 — SDK: payment settle port (async plugin payments)

Branch `pr-20-2009-sdk-payment-settle`. Depends on PR-2008.

- Capability `CapPayments`; `Host.Payments()` returns `PaymentsPort{ MarkPaid(ctx, paymentID, providerRef string) error; MarkFailed(ctx, paymentID, reason string) error; Get(ctx, paymentID) (extapi.PaymentView, error) }`.
- Implementation reuses what the Stripe webhook uses (`WithPaymentSettler`, `WithLatePayment` in `stripe_webhook.go`): extract the shared "settle by payment id" into an application service if it is still inside the HTTP handler.
- Rules: payment method must be one the calling plugin registered (else `ErrForbidden`); paid→paid with same ref = no-op; paid→failed refused; failed→paid goes through late-payment handling like Stripe.
- Bind in serve + worker (`Need(CapPayments)`), skipped in plugin CLI like CapJobs.
- Reference plugin: `example_cod` gets a pending variant + webhook route that calls `MarkPaid`.
- Tests: ownership refused, idempotency, late payment path, port unbound → `Need` fails init.
- Docs: PR spec; PLUGINS.md; EXTENSION_POINTS.md; AGENTS.md recipe row; RUNBOOK (plugin payments stuck pending).

## PR-2010 — Core shipping methods: free shipping + flat rate per item (proposal, needs user OK)

Not in the approved design; proposed so a shop has more than one core shipping method out of the box. Do not start without user approval.

- `free_shipping` core method (code already in the domain): amount always 0; default disabled; merchants use common `min_order_total` for "free above X" and `allowed_countries`. Schema: no extra fields. Title default "Free shipping".
- Flat rate field `price_type` (select `per_order` | `per_item`, store scope, default `per_order`): `per_item` = `amount × ItemCount`.
- Tests: free shipping visible only above min; per-item math; defaults keep today's behavior (free shipping disabled).
- Follow-up candidates (not planned): weight-based rates from zone tiers (`ZoneRateCalculator`, code `weight_based`), store pickup with addresses, encrypted secrets in DB, manual instructions in order email.

## PR-2011 — Shipping by weight from zone rate tiers

Branch `pr-20-2011-weight-based-shipping`. Depends on PR-2010 (core method helper) and phase 19 PR-1992 (cart weight in `QuoteRequest`). Approved 2026-12-14: tiers come from the existing shipping zones, not from a new method-settings table.

**Outcome.** A merchant turns on "Shipping by weight" and the price comes from the rate tiers of the shipping zone that contains the destination country, matched by cart weight. Off by default, so nothing changes for an upgrading shop.

### Decisions (my calls unless marked)

- Tiers stay on zones (user). They are global, not per store; a store switches the method on/off, renames it and limits countries/totals through the common method settings.
- Tier weights move from kg `NUMERIC` to whole grams, matching PR-1992. Admin API and UI keep showing and accepting kg (`catalog.ParseWeightKg` / format helper).
- A tier matches when `min_grams ≤ weight` and (`max_grams = 0` or `weight ≤ max_grams`); among matches the highest `min_grams` wins (today's `matchTier` rule, in grams). Only tiers priced in the order currency are considered, so one zone may hold tiers per currency.
- The zone is the highest-priority active zone listing the country (today's `resolveZone`).
- The method is **unavailable** (not an error) when: weight unknown (`WeightKnown=false`), no country, no zone, no tier for the weight, or no tier in the order currency. Never price an unknown weight as 0.
- Zone `free_shipping_threshold` is not used by this method: free shipping is its own method since PR-2010. The admin zone form gets a hint saying so; removing the column is a later cleanup.
- No schema fields of its own. Title "Shipping by weight", sort order 30, disabled by default.

### Task 1: Tiers in grams (domain + migration + repo + admin API)

**Files:** `migrations/148_rate_tiers_grams.sql`, `internal/domain/shipping/zone.go` (`RateTier`), `internal/infrastructure/postgres/zone_repo.go`, `internal/interfaces/http/admin/shipping_zone_admin.go`, tests next to each.

- Migration: add `min_grams BIGINT NOT NULL DEFAULT 0 CHECK (min_grams >= 0)`, `max_grams BIGINT NOT NULL DEFAULT 0 CHECK (max_grams >= 0)`, `CHECK (max_grams = 0 OR max_grams >= min_grams)`; copy `ROUND(min_weight*1000)`, `ROUND(max_weight*1000)`. Keep the kg columns for rolling deploys (PR-1992 pattern); the repo writes both, reads grams. Re-check the next free migration number on `dev` before starting.
- Domain: `RateTier{ID, ZoneID string; MinGrams, MaxGrams int64; Price shared.Money}`; `NewRateTier(id, zoneID string, minGrams, maxGrams int64, price shared.Money)` with the same validation in grams (≤ `catalog.MaxWeightGrams` is not needed in domain shipping — use a local max of 1 000 000 000 to avoid a catalog import, or move the constant to `shared`; builder picks, say which).
- Admin API: request `min_weight` / `max_weight` accept a number or kg string (reuse `httpshared.WeightField`), response keeps `min_weight` / `max_weight` in kg (from grams) so the UI needs no change.
- Tests: `TestNewRateTier_Grams` (max < min refused, negative refused); repo round trip in grams and migration copy (`1.25` kg → `1250`); admin create with `"1,5"` → 1500 g, list returns `1.5`.

### Task 2: Weight quote in the domain

**Files:** `internal/domain/shipping/zone_rate.go` (replace the unwired `ZoneRateCalculator`), `zone_rate_test.go`.

```go
// ErrNoRate means this method does not apply to the cart (no zone, tier, weight or currency match).
var ErrNoRate = errors.New("shipping: no rate for this cart")
func WeightRate(zones []Zone, tiers []RateTier, country, currency string, grams int64) (Zone, RateTier, error)
```

- Drop `RateRequest`, `RateRequestItem`, `sumWeights`, the zone free-shipping rate and `NewZoneRateCalculator` (no callers; confirm with grep).
- Tests: tier boundaries (exactly `max_grams` matches, `max+1` goes to next tier), open-ended last tier (`max_grams=0`), overlapping tiers pick highest min, inactive zone skipped, priority wins, currency filter (EUR tier ignored for PLN order), each `ErrNoRate` case.

### Task 3: `weight_based` core method + checkout wiring

**Files:** `internal/infrastructure/weightrate/provider.go` (+ test), `cmd/api/providers.go` (register next to flat rate / free shipping via `registerCoreShippingMethod`), `internal/application/checkoutmethod/availability.go`, `internal/application/checkout/quote_shipping_step.go`.

- `weightrate.NewProvider(zones shipping.ZoneRepository) *Provider`; `Schema()`; `CalculateRate`: `WeightKnown` false or `Country` empty → `ErrNoRate`; else list zones + the chosen zone's tiers, `WeightRate`, return `ShippingRate{ProviderRef: "weight_based:<zoneID>:<tierID>", Cost: tier.Price, Label: "Shipping by weight"}`. Repo errors are real errors.
- Registration order: flat rate, free shipping, weight-based — the first-method default does not change.
- `Availability.Quote`: `errors.Is(err, shipping.ErrNoRate)` → drop the option without the `checkout_method.quote_failed` warn (debug log only). Other errors keep the warn.
- `QuoteShippingStep`: a requested method whose quote returns `ErrNoRate` → `apperror.Validation("selected shipping method is unavailable")` (422), not 500.
- Tests: provider unknown weight / no country → `ErrNoRate`; 1500 g to `PL` → tier price; checkout with weight method selected and an unknown-weight line → 422; listing drops the method silently when no tier; boot registers it disabled and flat rate stays the default.

### Task 4: Admin hint + docs

- Zone form (`admin.js` shipping zones panel): hint next to the free-shipping threshold — "Not used at checkout. Use the Free shipping method." Rate tier column headers keep "kg".
- Docs: `prs/PR-2011.md`, index + roadmap rows, phase README "next", `MERCHANT.md` (set up zones → tiers → switch on "Shipping by weight"; products need a weight or the method hides), C4 component (weight-based provider reads `ZoneRepository`), RUNBOOK (method missing at checkout: product without weight, no tier for weight/currency). No config change.

### Validation

`go vet ./...`, `go test -count=1 ./...`, Postgres tests with `SHOPANDA_TEST_DSN` for the migration and zone repo, manual check of the zone tier form in the admin (kg in, kg out).
