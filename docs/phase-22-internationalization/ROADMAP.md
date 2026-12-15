# Phase 22 — Roadmap

All PRs target `dev`. Evidence (file:line) was checked at `dev` `03e2176e`; line numbers drift, so search for the named function when a line does not match. Each PR re-checks its own evidence before it starts.

## How to work on this phase

Read first: `AGENTS.md`, `docs/README.md`, `.cursor/rules/pr-documentation-checklist.mdc`, and one finished spec such as `docs/phase-21-follow-ups/prs/PR-2105.md` (it added the promotion time zone this phase generalizes).

Per PR:

1. Branch `pr-22-<num>-<slug>` from the latest `dev`.
2. Test first. Write the test that shows the gap, run it, and copy its failing output into the spec's "Before" block.
3. Implement. Keep the PR to its row; anything else goes to "Out of scope" in the spec.
4. Run the tests:
   - `go build ./...`, `go vet ./...` and `go test -count=1 ./...`.
   - The admin JS tests: `node --test internal/interfaces/http/admin/*test.js`.
   - With a database change, `SHOPANDA_TEST_DSN=… bash scripts/ci/integration.sh` against a scratch database.
   - `gofmt -l` on changed Go files. `make check` stops at gofmt on files already unformatted on `dev`.
5. Write `prs/PR-<num>.md`:
   - Sections: status `done`, Summary, Decisions, Scope, Out of scope, Validation (Before/After), Artifact checklist.
   - In the checklist, write "No change — …" for an artifact that needs no change.
6. Update `prs/README.md` (row → `[PR-x](PR-x.md) | done`) and the status column below.
7. Commit `PR-<num>: <Sentence>.`, push, and run `gh pr create --base dev`.
   - The PR body is in Polish. It starts with `Zadanie: PR-<num>`, then has the sections `## Co to daje`, `## Co zrobiono`, `## Uwagi`.
   - It ends with `🤖 Generated with [Claude Code](https://claude.com/claude-code)`.

Rules that matter here:

- Ports at the consumer, explicit wiring in `cmd/api` (`wire_services.go`, `wire_routes.go`). No globals.
- Store-scoped settings use the existing pattern: key `store::<storeID>::<key>`, falling back to the unscoped key. See `scopedConfigKey` and `configKeyScopes` in `internal/interfaces/http/admin/config_admin.go:109`, and `security.ScopedConfigKey` / `AdminMFARequired` in `internal/domain/security/mfa_config.go`.
- Machine formats stay machine formats. Never localize:
  - JSON APIs and form input values.
  - CSV numbers and JSON-LD (`price` must stay `1234.50`).
  - Sitemaps, ISO dates in APIs, and cache keys.
- Amounts are minor units (`int64`) with the currency's ISO exponent (EUR 2, JPY 0, KWD 3). The exponent helper exists as `currencyExponent` in `internal/application/importer/catalog.go:685`.
- Weight is stored in whole grams and stays that way. Units are only for entry and display.

## Vocabulary

| Term | Meaning |
| --- | --- |
| Shop setting | Unscoped config value (`locale.time_zone`). The admin edits it with no store selected. |
| Store setting | The same key scoped to a store (`store::<id>::locale.time_zone`); falls back to the shop setting. |
| Format locale | BCP 47 tag used for formatting (`en-US`, `pl-PL`). Default: store `Language` + `-` + store `Country`. |
| Language pack | One file per language with the storefront's messages (Track D). |
| msgid | The English source text of a message, used as its key (`"Add to cart"`). |

## Open questions

Asked before the PR that needs the answer starts. Each has a proposed default; ask the owner, do not assume.

| ID | Question | Proposed default | Needed by |
| --- | --- | --- | --- |
| Q1 | Which languages may a store show? Today the browser's `Accept-Language` wins over the store language (`language_middleware.go:18-56`), so a German browser on the US store would get German wherever a German pack exists. | A store has a primary language plus optional extra languages. `?lang=` and the browser pick only among those; anything else gets the primary language. **Owner: as proposed, on every route including `/api/v1` (PR-2230).** | PR-2230 |
| Q2 | How should imperial weight read on the storefront: `1.5 lb` always, ounces under 1 lb (`12 oz`), or pounds and ounces (`1 lb 8 oz`)? | Pounds with up to 2 decimals; ounces (whole) under 1 lb. Admin entry is decimal lb. **Owner: as proposed (PR-2213).** | PR-2213 |
| Q3 | In a multi-store shop, which time zone do promotion date, weekday and time rules use? Promotions are shared by all stores. | The time zone of the cart's store. **Owner: the cart's store (PR-2210).** | PR-2210 |
| Q4 | Which time zone dates an invoice: the store's, or one shop (legal entity) time zone? | The shop time zone. The invoice is issued by the company, whichever store sold. **Owner: the shop time zone, sealed on the invoice at issue (PR-2211).** | PR-2211 |
| Q5 | Which language packs ship with the core? | English (the source) and Polish. Others are separate packs. **Owner: as proposed; Polish in the informal "Ty" (PR-2238).** | PR-2238 |

## Track A — Locale formatting (first)

Money and numbers by format locale; dates in a locale pattern (still UTC until Track B). Format locale before Track B = store `Language` + store `Country` (e.g. `en` + `US` → `en-US`); invalid or missing country → language only.

| PR | What goes wrong today | Change | Status |
| --- | --- | --- | --- |
| PR-2201 | **Bug:** emails show minor units. The order confirmation passes `subtotal.String()` etc. (`internal/application/notification/service.go:616-647`), and `Money.String()` is `"%d %s"` (`internal/domain/shared/money.go:142`). €28.29 shows as `2829 EUR`; `notification_test.go:2675` asserts that text. Invoice email `Total` too (`service.go:1336`). Cart recovery email divides by 100 (`internal/application/cart/recovery_handler.go:318`). | New package `internal/domain/locale` with `Formatter` (tag, exponent-aware `Money(amount, currency)`, `Number`). Move `currencyExponent` there; the importer uses it. Emails format with the order language + store country. See "PR-2201 notes". | done |
| PR-2202 | Storefront and invoice money are `"%s %.2f"` / `"%s %d.%02d"` after `/100`: `formatStorefrontMoney` (`internal/interfaces/http/storefront/storefront.go:2200`), `formatStorefrontMajor` (`storefront_range_filters.go:311`, labels only), invoice `formatMoney` (`internal/infrastructure/invoicepdf/renderer.go:342`). JPY shows 2 decimals. `currency.display_format` is a store-scoped admin setting (`config_admin.go:78,113`) that nothing reads. | All three use `locale.Formatter` with the request store's format locale (invoice: order language + store country). Range filter input values stay machine format. Remove `currency.display_format` from admin config and docs (it never had an effect). Guard test: JSON-LD `price` (`internal/application/composition/price_indication_builder.go:265`) stays `1234.50`. | done |
| PR-2203 | Dates are `UTC().Format("2006-01-02")`: account orders (`storefront_account.go:719`), returns (`storefront_account_returns.go:196,228,255`), invoice PDF (`renderer.go:96`), voucher email (`notification/service.go:1192`). | `Formatter.Date(t)` / `DateTime(t)` with a locale pattern table and `Formatter.Location` (UTC until PR-2211). Table: `en-US` `01/02/2006` `3:04 PM`; `en-GB` `02/01/2006`; `pl`, `de` `02.01.2006`; time `15:04`; unknown locale → ISO `2006-01-02`. Sitemap `lastmod` stays ISO. | done |
| PR-2204 | Admin `formatMoney` is `(amount/100).toFixed(2)` (`internal/interfaces/http/admin/dist/admin.js:16369`), wrong for JPY and KWD. (Admin language is out of scope; this is a correctness bug.) | Use `Intl.NumberFormat(undefined, {style: "currency", currency})`, which knows the exponent; keep the browser locale like `formatDate` (`admin.js:16354-16367`). Node test with JPY and KWD. | done |
| PR-2205 | **Bug (found in PR-2202):** machine major-unit strings divide by 100 whatever the currency: JSON-LD `price` (`formatMajorUnits`, `internal/application/composition/price_indication_builder.go`), Omnibus `lowest_30d_price` / `current_price`, the configurable `major` and lowest (`storefront.go`, search `float64(form.SellPriceMin)/100`), range filter values and `price_min`/`price_max` parsing (`storefront_range_filters.go`). A JPY 1235 product has JSON-LD `price` `12.35`. | Use `locale.Exponent`: JPY `1235`, KWD `1.234`; parse filter input with the same exponent. Machine format otherwise unchanged (dot, no grouping). | done |

### PR-2201 notes

- **Library.** `golang.org/x/text` (already in `go.mod`) gets separators right but not currency patterns. A probe on `v0.41.0` gave:
  - `pl-PL`: `PLN 1 234,50`; wanted `1 234,50 zł`.
  - `en-US`: `$ 1,234.50`; wanted `$1,234.50`.
- **First step: a spike.** Try `github.com/bojanz/currency` (CLDR-based formatter with locale patterns and ISO digits). Check that it gives:

  | Locale | Amount | Wanted |
  | --- | --- | --- |
  | `pl-PL` | PLN | `1234,50 zł` (CLDR: Polish groups from 5 digits, `12 345,00 zł`; owner chose CLDR as is in PR-2201) |
  | `en-US` | USD | `$1,234.50` |
  | `de-DE` | EUR | `1.234,50 €` |
  | `en-US` | JPY 1235 | `¥1,235` |

  If it fits, add it: `go.mod`, `bash scripts/ci/govuln.sh`, and `docs/GOVULN_BASELINE.md` if needed. If not, keep a small pattern table for the tested locales and fall back to x/text for the rest. Record the choice in the spec.
- **Tests.** Formatter table tests for the four rows above. A notification test that the confirmation shows `28,29 zł` for a `pl`/`PL` order and `$28.29` for `en`/`US`. Update the old `2829 EUR` assertions.

## Track B — Regional settings per store

| PR | What goes wrong today | Change | Status |
| --- | --- | --- | --- |
| PR-2210 | The only time zone is `marketing.promotions.time_zone` (shop-wide, promotions only; `internal/application/pricing/promotion_time_zone.go`). No unit, week or format-locale setting. | New admin group **Regional** with four keys, each store-scoped with a shop fallback. See "PR-2210 notes". | done |
| PR-2211 | Shopper-facing dates are UTC: a 23:30 order in Warsaw shows the next day. | `Formatter.Location` = store time zone for storefront account pages and emails. Invoice PDF date uses the time zone from Q4. The same call sites take the format locale from `locale.ResolveSettings` (`locale.format`, PR-2210) instead of language + country. | done |
| PR-2212 | Calendar boundaries are UTC or the admin's browser time zone. See "PR-2212 notes". | All four boundaries use the shop time zone, or the admin's selected store. | done |
| PR-2213 | The product page shows `Weight: 1.25 kg` (`storefront_product_details.go:145-151`, `catalog.FormatWeightKg`). | `Formatter.Weight(grams)` in the store's `locale.weight_unit` and decimal separator: kg up to 3 decimals; lb per Q2. 1 lb = 453.59237 g, 1 oz = 28.349523125 g (exact). | done |
| PR-2214 | Admin entry and display are kg only. See "PR-2214 notes". | The admin JS converts in the shop's `locale.weight_unit`; the API contract stays kg. | done |
| PR-2215 | Product CSV has `weight_kg` / `variant_weight_kg` only (`internal/application/exporter/products.go:23`; importer from PR-2130). | Import also accepts `weight_lb` / `variant_weight_lb`; both kg and lb set on one row is an error. Export writes the shop unit's columns. Both names stay reserved (not attributes). | done |
| PR-2216 | No first day of the week. The promotion editor lists weekdays Monday first (`internal/interfaces/http/admin/dist/promotion_rules_editor.js:10`). | The promotion editor orders weekdays by the shop setting. Templates get `.Locale.FirstDayOfWeek` (theme authors' calendars). Stored weekday keys (`mon`…`sun`) do not change. | done |

### PR-2210 notes

The four keys:

| Key | Values | Default |
| --- | --- | --- |
| `locale.format` | BCP 47 tag | Store language + country |
| `locale.time_zone` | IANA name, validated like `ParsePromotionTimeZone` | `Europe/Warsaw` |
| `locale.weight_unit` | `kg`, `lb` | `lb` for country US, LR, MM; else `kg` |
| `locale.first_day_of_week` | `monday`, `sunday`, `saturday` | From the store country (CLDR weekData) |

- **Resolver.** `locale.Settings(ctx, storeID)` resolves all four in one call: store value, then shop value, then the default.
- **First day of the week.** x/text does not expose CLDR weekData, so keep a small table: Sunday for US, CA, MX, BR, JP, IL, PH, …; Saturday for a few Middle East regions; Monday otherwise. Note the CLDR version in a comment.
- **Migration.** Move the value of `marketing.promotions.time_zone` to `locale.time_zone`. Keep reading the old key as a fallback for one phase, and remove it from the admin group.
- **Promotions.** They resolve the time zone through the new resolver, per Q3. Change `pricing.PromotionTimeZone` and the `WithTimeZone` wiring in `cmd/api/wire_services.go` (search `promotionZone`).
- **Tests.**
  - Resolver precedence: store, then shop, then default.
  - Country defaults: US gives lb and Sunday; PL gives kg and Monday.
  - The migration test, and the admin config tests.

### PR-2212 notes

Calendar boundaries that are UTC or browser time today:

| Place | Today | Evidence |
| --- | --- | --- |
| Dashboard "today" | `time.Now().UTC().Truncate(24h)` | `internal/infrastructure/postgres/stats_repo.go:40` |
| OSS report range and default quarter | UTC midnight | `internal/interfaces/http/admin/oss_report_admin.go:79-84`, `internal/application/exporter/oss.go:194-204` |
| Promotion start/end | The admin appends `:00Z` to a `datetime-local` value, so "from 00:00" starts at 01:00 in Warsaw | `admin.js:7544-7552`, `7581-7587` |
| Scheduler | Process local time; `audit.retention` runs at `0 3 * * *` | `internal/infrastructure/cron/scheduler.go:47,90`, `internal/platform/runtime/audit_retention.go:16` |

The change:

- The dashboard and the OSS report use the shop time zone, or the admin's selected store when one is selected (`httpx.ResolveStoreScopeID`).
- Promotion start/end are entered and shown in the shop time zone: the admin sends local time without `Z`, and the server converts with the time zone.
- The scheduler runs in UTC explicitly, documented in the RUNBOOK.

### PR-2214 notes

Where the admin shows or takes kg today:

| Place | Evidence |
| --- | --- |
| Product weight field | `internal/interfaces/http/admin/dist/product_weight_field.js` |
| Variant rows | `admin.js:1482`, `admin.js:3096` |
| Rate tier table and form | `admin.js:10809-10827` |
| Server parsing (kg) | `internal/interfaces/http/shared/weight_field.go` |

The change:

- Product weights and rate tiers are shared by all stores, so the admin uses the **shop** `locale.weight_unit`, not a store's.
- The admin JS converts lb to grams (`Math.round(lb × 453.59237)`) and sends kg with 3 decimals. The API contract stays kg.
- Labels say the unit ("Weight (lb)", "Min lb").
- Node tests: a value converted and sent, then read back to the same display.

## Track C — One theme per store

| PR | What goes wrong today | Change | Status |
| --- | --- | --- | --- |
| PR-2220 | The server loads one theme, the default store's, for every store. Activating a theme for another store is saved but not used. See "PR-2220 notes". | One engine per store with an active theme, loaded at boot. The handler picks the request store's engine. See "PR-2220 notes". | done |

### PR-2220 notes

Evidence:

| What | Where |
| --- | --- |
| Boot loads the default store's theme | `cmd/api/wire_services.go:345-358` (`themeCatalog.Resolve` with the default store) |
| One engine for all requests | `cmd/api/wire_routes.go:518-526` |
| Activation reloads only the default store | `wire_routes.go:651-656` |
| Static files from the single engine's roots | `GET /static/{path...}`, `themefs.StaticHandler(sfHandler.ThemeStaticRoots, …)`, `wire_routes.go:597` |

The change:

- **Engines.** One engine per store with an active theme; a store without one uses the default store's engine. The handler picks the engine of `store.FromContext` (`internal/interfaces/http/storefront/storefront.go:390-426` holds the single engine today).
- **Activation.** Activating a theme for any store reloads that store's engine without a restart.
- **Static files.** Resolved from the request store's engine roots, using the same Host → store rule as `StoreMiddleware`.
- **Dev mode.** The theme watcher watches every loaded theme path.
- **Page cache.** It already varies by store (`fpcVary`, `full_page_cache.go:478`); check that activating a theme purges that store's pages.
- **Tests.**
  - Two stores on two hosts with two themes: each host renders its own theme and serves its own static file.
  - Activating a non-default store's theme takes effect without a restart.
  - A store without an activation uses the default store's theme.
- **Docs.** RUNBOOK (theme per store), `docs/guides/THEME_SLOTS.md`, C4 component (theme engine registry).

## Track D — Language packs (shopper-facing)

Today the storefront has no translation system for its own text: the wording is English in the theme templates (40 files, about 1,900 lines in `themes/default/templates/`), Go handlers (labels such as "Weight", flash and error text), storefront JS (`themes/default/static/js/*.js`, for example `password-toggle.js:37`) and email defaults (`notification/service.go`, `t.Register(...)`). PR-2121 added `theme.yaml` `storefront.messages` for account errors only. Phase 1 added a `translations` table (`migrations/031_create_translations.sql`) and `translation.Translator.T` (`internal/domain/translation/translator.go`); nothing calls `T` (the repo is opened in `cmd/api/wire_repos.go:328` with the comment "admin handlers not wired yet").

### Design (decided in PR-2200; change only with the owner)

- **msgid = English source text.** Same convention as PR-2121 `storefront.messages`. Templates stay readable, and a missing translation falls back to the English text. Placeholders are named: `{name}`, `{count}`.
- **Pack format.** YAML, like `theme.yaml` and config. One file per language, for example `pl.yaml`:

  ```yaml
  language: pl
  messages:
    "Add to cart": "Dodaj do koszyka"
    "{count} item":
      one: "{count} produkt"
      few: "{count} produkty"
      many: "{count} produktów"
      other: "{count} produktu"
  ```

  Plural categories follow CLDR (`golang.org/x/text/feature/plural`). The English source uses `one` and `other`.
- **Precedence**, highest first. Each layer misses through to the next:
  1. Merchant override in the database (the existing `translations` table).
  2. The active theme's `i18n/<lang>.yaml`.
  3. An installed pack from `i18n.packs_dir` (new config key, like `frontend.themes_dir`).
  4. The core pack embedded in the binary (`i18n/packs/*.yaml`, `go:embed`).
  5. The msgid itself.

  The language chain is `pl-PL` → `pl` → source.
- **Template functions.** `{{t "Add to cart"}}`, `{{t "Hello, {name}" "name" .FirstName}}`, `{{tn "{count} item" .Count}}`.
  - html/template binds functions at parse time and cannot `Clone` a template that has been executed. So the engine keeps an **unexecuted master** template set and builds one clone per language lazily, with `t`/`tn` bound to that language, cached for the engine's lifetime.
  - `Engine.Render` gains a language argument (today `Render(w, name, data)`, `internal/domain/theme/engine.go`).
  - Database overrides are looked up at call time (cached), so a clone does not need rebuilding when an override changes.
- **Output.** Translated text is escaped like any template string; a translation cannot inject HTML.

| PR | Change | Status |
| --- | --- | --- |
| PR-2230 | Store languages per Q1: which languages a store offers, and `LanguageMiddleware` choosing only among them. Suggested storage: `stores.extra_languages TEXT[]` next to `Language` (primary), edited on the store form (stores add/edit from PR-1970/PR-1971). Tests for the middleware order and fallback. | done |
| PR-2231 | Message catalog: `internal/domain/i18n` (or extend `translation`): `Catalog.Lookup(lang, msgid)`, `Plural(lang, msgid, n)`, the pack loader, precedence and language chain, plus `i18n.packs_dir` (config example, env override, `internal/platform/config` flatten map, DEPLOYMENT.md). Invalid pack → startup error naming the file and key. New guide `docs/guides/LANGUAGE_PACKS.md` (format, plurals, placeholders, install, precedence). | done |
| PR-2232 | Theme engine: `t` / `tn`, per-language template clones, `Render` with the request language. A storefront test renders the same page in two languages. Benchmark: render time with clones vs. today. | done |
| PR-2233 | CLI `shopanda i18n extract` (scan templates, Go `T(` calls and JS `t(` calls; write `i18n/packs/en.yaml` with every msgid) and `shopanda i18n check <pack>` (missing, unused, bad placeholders or plural forms). Root README (new CLI). | done |
| PR-2234 | Default theme templates use `t` / `tn` for every visible string, including `aria-label`, `title` and `placeholder`. A test fails if a template has visible English text outside `t` (simple text-node scan with an allow list). | done |
| PR-2235 | Storefront Go strings: product detail labels, flashes, checkout errors (`customerErrorText`), account messages. `theme.yaml` `storefront.messages` (PR-2121) becomes a theme-level override layer and keeps working; document it as superseded by `i18n/<lang>.yaml`. | done |
| PR-2236 | Storefront JS: the page carries the messages its scripts use as `<script type="application/json" id="i18n">`. A small `t()` helper in the theme JS, used by `password-toggle.js`, `pdp-gallery.js`, `pdp-assignment.js`, `pdp-reviews.js`, `listing-filters.js`, `range-filter.js`, `checkout-draft.js`. Node tests. | done |
| PR-2237 | Emails. Core default email templates use `t` in the email's language; the defaults are the `templates/emails` files built into the binary (owner: embed, drop the Go copies). Merchant email templates per store and locale (`email_template_repo.go`) still win. Split from the invoice part (owner). | done |
| PR-2237b | Invoice PDF labels ("Invoice #", "Subtotal:", "Qty", `invoicepdf/renderer.go`) from the pack in a label language sealed on the invoice at issue (owner: seal it; one column and migration; older invoices use the format locale's language). | done |
| PR-2238 | Core packs per Q5: complete `pl.yaml`. A unit test runs `i18n check` on every core pack (no missing msgids, valid plurals). | done |
| PR-2239 | Merchant overrides, backend (split, owner): override layer above theme packs and `theme.yaml` messages, backed by the `translations` table (plural forms as JSON, owner); admin API to list, save (checked like `i18n check`) and delete; saving purges the page cache for that language; serve and worker reload every 60 s (owner). Permission like other content settings. | done |
| PR-2239b | Admin screen **Storefront wording** (English UI) on the PR-2239 API: choose a language, list msgids with the pack value and an override field (one field per plural form), filter, save and reset. | planned |

## Order

1. PR-2200 (this plan). Ask Q1–Q5 when their PR comes up.
2. Track A in order: PR-2201 first (it fixes a live email bug and adds the formatter every later PR uses), then PR-2202, PR-2203, PR-2204, PR-2205.
3. Track B after PR-2201: PR-2210 first, then PR-2211 (needs PR-2203), PR-2212, PR-2213–PR-2215 in order, PR-2216.
4. Track C (PR-2220) at any time; it is independent.
5. Track D after PR-2201: PR-2230 → PR-2231 → PR-2232 → PR-2233 → PR-2234–PR-2236 in any order → PR-2237 (after PR-2211; same email files) → PR-2237b → PR-2238 → PR-2239 → PR-2239b.

## Done when

On one install, with two stores and their own domains:

| Store | Money | Date | Weight | Week | Wording |
| --- | --- | --- | --- | --- | --- |
| US (`en`, `US`, America/New_York) | `$1,234.50` | `12/15/2026` (store time zone) | `1.5 lb` | Sunday first | English |
| PL (`pl`, `PL`, Europe/Warsaw) | `1234,50 zł` (`12 345,00 zł`) | `15.12.2026` | `0,68 kg` | Monday first | Polish (core pack) |

- Each store shows its own theme.
- Order emails and invoices match their store.
- Admin entry follows the shop unit.
- JSON APIs, CSV and JSON-LD are unchanged.

## Not in this phase

| Item | Why not now |
| --- | --- |
| Admin translation | The admin is one script of about 17,000 lines with inline text; the biggest single piece of work. Owner chose a later phase. |
| Translatable category names, menus, attributes, shipping/payment method names, CMS blocks | Content translation covers only product name/description and CMS pages (`ContentTranslator`). A store in a second language still shows those in the source language. Next candidate after this phase. |
| Language prefixes in URLs, `hreflang` | SEO work; needs a URL scheme decision. |
| Plugin-provided storefront text | Plugins render slot HTML; a plugin message API is a separate design. |
| Length/volume units, currency conversion, right-to-left scripts | No product need yet. |
