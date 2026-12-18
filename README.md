# Shopanda

[![CI](https://github.com/akarso/shopanda/actions/workflows/ci.yml/badge.svg)](https://github.com/akarso/shopanda/actions/workflows/ci.yml)
[![Release](https://github.com/akarso/shopanda/actions/workflows/release.yml/badge.svg)](https://github.com/akarso/shopanda/actions/workflows/release.yml)

Shopanda is a **developer-first ecommerce engine** built with Go and PostgreSQL.

It is designed for teams that want a **lean, self-hosted commerce stack** with strong extensibility, minimal operational overhead, and a clean path for advanced customization.

## Why Shopanda

Traditional ecommerce platforms often trade flexibility for complexity. Shopanda aims for a different balance:

- **Fast and lightweight** — built to stay resource-efficient.
- **Self-hosted by default** — no SaaS lock-in.
- **Extensible without core hacks** — plugins, events, workflows, and pipelines.
- **PostgreSQL-first** — using the database heavily for search, queues, and core data operations.
- **Simple to operate** — runs as a single binary on straightforward infrastructure.
- **Built for technical teams** — enough power for serious commerce, without needing a large team to maintain it.

## What it is

- An event-driven ecommerce backend.
- A modular commerce core with plugin-based extensibility.
- A system designed around simple deployment and maintainability.
- A platform intended for technical teams, agencies, and self-hosted commerce projects.

## What it is not

- Not a SaaS platform.
- Not a low-code or no-code builder.
- Not enterprise bloatware.
- Not a framework that requires a large operational footprint.

## Core principles

Shopanda is being built around a few guiding principles:

1. **Performance first**  
   Keep the stack lean, avoid unnecessary overhead, and let PostgreSQL do more of the heavy lifting.

2. **Simple architecture**  
   Favor clear boundaries, predictable flows, and a single-binary deployment model.

3. **Extensibility without chaos**  
   Support customization through plugins and well-defined extension points instead of core modification.

4. **Operational minimalism**  
   Reduce infrastructure complexity and avoid requiring Kubernetes, microservices, or heavy background systems by default.

5. **Security through restraint**  
   Keep the core small and dependency-free where practical, so the default system stays easier to reason about and maintain.

## Core domains

Shopanda aims to provide a broad commerce foundation out of the box:

| Domain | Description |
|---|---|
| Catalog | Product types (simple, virtual, bundle, grouped, configurable, downloadable), variants, categories, collections, storefront visibility/purchasability |
| Pricing | Deterministic pricing pipeline with discounts, taxes, and fees |
| Taxes | Country-based VAT, inclusive and exclusive pricing modes |
| Promotions | Catalog rules, cart rules, coupons |
| Cart & Orders | Mutable cart flow with immutable order creation and inventory reservations |
| Inventory | Stock tracking per SKU and reservation handling |
| Returns (RMA) | Approve/reject/receive/refund workflow, tied to order and invoice state |
| Reviews | Customer product reviews with moderation |
| Customers & Auth | Email/password and token-based auth with plugin extension points |
| B2B / Wholesale | Customer groups, group pricing, quotes (commercial module) |
| Payments | Provider-agnostic payments with a manual default flow, Stripe core plugin |
| Shipping | Flat rate default with pluggable shipping providers |
| Invoicing | Immutable invoices, credit notes, PDF export |
| Search | PostgreSQL full-text search by default, with optional search engine plugins; advanced filters and attribute-driven facets |
| Navigation | Layered/mega-menu category navigation for storefront discovery |
| CMS | Simple content pages with routing |
| Media | Local storage by default, CDN-ready design |
| Custom Attributes | Extension field registry for attaching typed custom data to core entities without forking core |
| Background Jobs | PostgreSQL-backed job queue and cron scheduler, with admin API, CLI, and GUI for list, retry, cancel, and schedule control |
| Cache | Tag-based invalidation and optional full-page cache; Postgres UNLOGGED by default |
| Integrations | Inbound REST + GraphQL for integrators, outbound webhooks, CSV import/export hooks, plugin SDK |
| Admin | Schema-driven forms and grids |
| SEO | Structured data, sitemap generation, canonical URLs |
| Multi-Store | Store contexts with scoped pricing and tax rules |
| Localization | Translations for system and content, multi-language support |
| Legal | GDPR consent, data export/delete, Omnibus price indication, WEEE/EPR/GPSR product fields |
| Mailer | Async email delivery with pluggable providers |

## Architecture

Shopanda follows a layered architecture:

```text
interfaces → application → domain
                 ↓
           infrastructure
```

Extensibility is built around four mechanisms:

- **Events** — async and sync reactions to system changes.
- **Pipelines** — deterministic transformations such as pricing.
- **Workflows** — ordered, stateful flows such as checkout.
- **Composition pipelines** — API response building for views such as PDP and PLP.

## Extension model (three tiers)

Shopanda separates **core**, **core plugins**, and **external plugins**. All three use the same in-process `plugin.Plugin` contract; what differs is who ships the code and how it is enabled.

```text
┌─────────────────────────────────────────────────────────────┐
│  Tier 1 — Core (always on)                                  │
│  Domain · application · Postgres repos · default adapters     │
│  Postgres search/cache/queue · manual pay · local storage   │
└─────────────────────────────────────────────────────────────┘
                              │
┌─────────────────────────────────────────────────────────────┐
│  Tier 2 — Core plugins (shipped in repo, config-gated)    │
│  Meilisearch · Redis cache/queue · RabbitMQ · Stripe · S3   │
│  Registered via plugins/core; one backend per resource slot │
└─────────────────────────────────────────────────────────────┘
                              │
┌─────────────────────────────────────────────────────────────┐
│  Tier 3 — External plugins (author-owned)                   │
│  Custom pricing/checkout steps · events · permissions       │
│  Compile-time register in cmd/api/register_plugins.go       │
└─────────────────────────────────────────────────────────────┘
```

| Tier | Location | Enabled by | Typical use |
| --- | --- | --- | --- |
| **Core** | `internal/` | always | Commerce engine, default Postgres stack |
| **Core plugin** | `plugins/core/` | config driver switches (`search.engine`, `cache.driver`, `queue.driver`, etc.) | Optional backends shipped with the repo |
| **External plugin** | e.g. `plugins/example/` or your own module | compile-time import + config flag | Custom business rules without forking core |
| **B2B module (commercial)** | `plugins/b2b/` | compile-time import + license key | Wholesale, groups, quotes — see [Commercial licensing](docs/COMMERCIAL.md) |

```go
type Plugin interface {
    Name() string
    Init(app *App) error
}
```

Extension mechanisms (events, pricing/checkout/composition pipelines, permissions, plugin CLI, public HTTP routes) are wired through `PluginRegistry` at startup. Plugins register at **compile time** via `register_plugins.go` — there is no runtime `.so` discovery. See [PLUGINS.md](PLUGINS.md#deferred-capabilities) for why `.so` loading stays deferred.

See [Developer Guide](docs/guides/DEVELOPER.md) for how to enable core plugins and add an external plugin. Reference implementation: [`plugins/example/`](plugins/example/).

**Product sites** (own git remote, optional CI): [Building a product site](docs/guides/PRODUCT_SITES.md) · `bash scripts/product-init.sh --slug myproduct` · portable checks via `make check` / [`scripts/ci/`](scripts/ci/) · sample pipelines in [`ci-samples/`](ci-samples/) (opt-in; local/FTP needs none).

**Not yet supported:** `.so` dynamic loading, plugin marketplace, plugin hot reload. Theme templates reload in `SHOPANDA_DEV_MODE`.

Phases 1–11, 14, and 15 are shipped. Phase 12 is **shipped, with open follow-ups**: tax-domain sign-off (Phase 12 PR-1092) remains planned and is not a code change. Digital-rate mirror, Settings → Tax, and bundle tax through an exploded parent are merged (Phase 12 PR-1089–1091 and PR-1093). Phase 13 uses PR-1089–1092 for other work. Phase 13 PR-1093 is a different change from Phase 12 PR-1093 (exploded-bundle parent tax). The product page selects a bound variant for a configurable product (Phase 12 PR-1094). Phase 13 PR-1094 is a different change. Phase 12 PR-1096 is still open: a kit that becomes separate ticket lines will let the shopper choose Assign later or one owned card for each required ticket, and a kit that stays one order line will stay Assign later only. Phase 13 PR-1096 is a different change. `import:bundle-components` attempts to purge that kit's full-page cache and exits non-zero if a kit page delete does not finish (Phase 12 PR-1097). Phase 13 (plugin-owned schema and on-demand jobs) is done (PR-1084–1096); the Phase 13 site-ready gate was met at PR-1084–1089. Phase 15 is store identity, appearance, and the email-template editor. Phase 16 (visual refresh of the admin and the default theme, with a storefront dark scheme) is done. Phase 17 (product packaging and the public SDK) has tracks A–E done; external module publish and the fork-to-module guide remain. Phase 18 (vouchers) is done. Phase 19 (correctness fixes from the 2026-12 audit: order close-out, charged amount, refunds, access control, background jobs) and Phase 20 (payment and shipping methods managed in admin) are done. Phase 21 (follow-ups from Phases 19 and 20) is done except the Stripe test-mode checks and one full-page cache fix. Phase 22 (shopper-facing internationalization: locale formats, time zones, weight units, a theme per store, language packs) is in progress. Working notes live on the `dev` branch under `docs/phase-*` — see [docs/README.md](docs/README.md).

## Default stack

Shopanda uses a minimal default stack (Tier 1 only — no optional services required):

| Component | Default | Optional core plugin |
| --- | --- | --- |
| **Language** | Go | — |
| **Database** | PostgreSQL | — |
| **Queue** | PostgreSQL job queue | Redis or RabbitMQ (`queue.driver`) |
| **Search** | PostgreSQL full-text (tsvector) | Meilisearch (`search.engine`) |
| **Cache** | PostgreSQL UNLOGGED table + optional full-page cache | Redis (`cache.driver`) |
| **Storage** | Local filesystem | S3-compatible (`storage.driver`) |
| **Payments** | Manual (offline) | Stripe (`payment.stripe.enabled`) |
| **Email** | SMTP + async jobs | — |
| **Cron** | In-process scheduler | — |
| **Storefront** | SSR templates | — |
| **Data exchange** | CSV import/export | — |

Enable optional backends via YAML or environment variables — see [Deployment Guide](docs/guides/DEPLOYMENT.md) and `configs/config.example.yaml`.

## Project status

Shopanda has shipped phases 1–11, 14, and 15. Phase 14 is storefront authoring. Phase 15 is store identity, appearance, and transactional email templates. Phase 12 (catalog types and composition) is **shipped, with open follow-ups**: tax-domain sign-off (Phase 12 PR-1092) remains planned and is not a code change. Digital-rate mirror, Settings → Tax, and bundle tax through an exploded parent are merged (Phase 12 PR-1089–1091 and PR-1093). Phase 13 uses PR-1089–1092 for other work. Phase 13 PR-1093 is a different change from Phase 12 PR-1093 (exploded-bundle parent tax). The product page selects a bound variant for a configurable product (Phase 12 PR-1094). Phase 13 PR-1094 is a different change. Phase 12 PR-1096 is still open: a kit that becomes separate ticket lines will let the shopper choose Assign later or one owned card for each required ticket, and a kit that stays one order line will stay Assign later only. Phase 13 PR-1096 is a different change. `import:bundle-components` attempts to purge that kit's full-page cache and exits non-zero if a kit page delete does not finish (Phase 12 PR-1097). Phase 13 (plugin-owned schema and on-demand jobs) is done (PR-1084–1096); the Phase 13 site-ready gate was met at PR-1084–1089. Phase 16 (visual refresh of the admin and the default theme, with a storefront dark scheme) is done. Phase 17 (product packaging and the public SDK) has tracks A–E done; external module publish and the fork-to-module guide remain. Phase 18 (vouchers) is done. Phase 19 (correctness fixes from the 2026-12 audit: order close-out, charged amount, refunds, access control, background jobs) and Phase 20 (payment and shipping methods managed in admin) are done. Phase 21 (follow-ups from Phases 19 and 20) is done except the Stripe test-mode checks and one full-page cache fix. Phase 22 (shopper-facing internationalization: locale formats, time zones, weight units, a theme per store, language packs) is in progress. The commerce core, merchant admin, EU compliance, a three-tier plugin/extension platform, an integrator platform (REST + GraphQL + webhooks + import/export hooks), merchant discovery (navigation, advanced search), and operator surfaces for jobs, search, and cache are all built and in use. Phase 10 was a dedicated hardening pass — CI, security defaults, ops safety net, and an architecture cleanup — run against an external tech audit rather than added by the team building the features.

| Phase | Focus | Status |
| --- | --- | --- |
| 1 | Core commerce engine | Shipped |
| 2 | Merchant-ready surfaces | Shipped |
| 3 | Hardening & guest checkout | Shipped |
| 4 | Product-complete | Shipped |
| 5 | Mature commerce (returns, EU compliance, webhooks, platform plugins) | Shipped |
| 6 | Merchant-complete admin | Shipped |
| 7 | Customization platform (extension fields, hooks/slots, assets, GraphQL) | Shipped |
| 8 | Integrator platform (ports, import pipelines, inbound/outbound integration, plugin SDK) | Shipped |
| 9 | Integrator backlog cleanup + merchant discovery (navigation, advanced search) | Shipped |
| 10 | Platform excellence (CI, security hardening, ops, architecture refactor) | Shipped — one integration-test item open, gated on CI running against real Postgres |
| 11 | Jobs, search & cache admin reachability + full-page cache | Shipped |
| 12 | Product types & composition | **Shipped, with open follow-ups** — tax-domain sign-off (Phase 12 PR-1092) remains planned and is not a code change. Digital-rate mirror, Settings → Tax, and bundle tax through an exploded parent are merged (Phase 12 PR-1089–1091 and PR-1093). Phase 13 uses PR-1089–1092 for other work. Phase 13 PR-1093 is a different change from Phase 12 PR-1093 (exploded-bundle parent tax). The product page selects a bound variant for a configurable product (Phase 12 PR-1094). Phase 13 PR-1094 is a different change. Phase 12 PR-1096 is still open: a kit that becomes separate ticket lines will let the shopper choose Assign later or one owned card for each required ticket, and a kit that stays one order line will stay Assign later only. Phase 13 PR-1096 is a different change. `import:bundle-components` attempts to purge that kit's full-page cache and exits non-zero if a kit page delete does not finish (Phase 12 PR-1097) |
| 13 | Plugin runtime (owned schema + on-demand sync jobs) | **Done** — Phase 13 site-ready gate met (PR-1084–1089); Track C through PR-1096 |
| 14 | Storefront authoring | Shipped |
| 15 | Store identity, appearance, and email templates | Shipped |
| 16 | Visual refresh of admin and the default theme | Planned (PR-1300–1330) |
| 17 | Product packaging, consumer CI, and the public SDK | Tracks A–E done. External module publish and the fork-to-module guide (E2–E4) remain |
| 18 | Vouchers (issued code, PDF, staff redemption) | Done (PR-1800–1806) |

Full breakdown with PR-level detail: [Development history](#development-history).

The long-term goal remains a commerce engine that is:

- fast,
- easy to self-host,
- easy to extend,
- and simple enough that teams do not need an army of developers to run it.

## Quick start

```bash
git clone https://github.com/akarso/shopanda.git
cd shopanda
./install.sh
# or: cp .env.example .env
go build -o app ./cmd/api
./app setup
./app dev
```

`./install.sh` is an interactive helper that writes a complete `.env` file. If you prefer to edit configuration manually, skip it and copy `.env.example` yourself.

For a complete operator-focused setup, including Docker, health checks, and environment variables, see [docs/guides/DEPLOYMENT.md](docs/guides/DEPLOYMENT.md).

### CLI commands

| Command | Description |
|---|---|
| `help` (`--help`, `-h`) | Show built-in command help; works without a valid config (plugin commands are listed only when config loads) |
| `setup` | Run first-time setup (connectivity check, migrations, seed) |
| `migrate` | Run database schema migrations |
| `dev` | Start HTTP server with embedded worker and scheduler (local development) |
| `serve` | Start the HTTP server with embedded worker (default) |
| `worker` | Start the background job worker |
| `scheduler` | Start the cron scheduler |
| `seed` | Run seed data framework |
| `search:reindex` | Re-index all products in the search engine — enqueues a `search.reindex` job and returns immediately; add `--wait` to block until the worker finishes it |
| `search:reindex-runs:reconcile <run-id> --reason=<text>` | Manually flip a reindex run stuck `processing` to `failed`, for a run the automatic reconciliation sweep can't safely judge on its own |
| `config:export` | Export configuration to stdout as YAML |
| `config:import <file.yaml>` | Import configuration from YAML |
| `import:products <file.csv>` | Bulk import products from CSV |
| `export:products <file.csv>` | Export products and variants to CSV |
| `import:bundle-components <file.csv>` | Add or update bundle component links (`parent_slug,component_slug,quantity,required`) |
| `export:bundle-components <file.csv>` | Export bundle component links to CSV |
| `import:grouped-members <file.csv>` | Add grouped member links (`parent_slug,member_slug`) |
| `export:grouped-members <file.csv>` | Export grouped member links to CSV |
| `import:linked-eligible-parents <file.csv>` | Add linked eligibility parent allowlist (`child_slug,parent_slug`) |
| `export:linked-eligible-parents <file.csv>` | Export linked eligibility parent allowlist to CSV |
| `import:linked-eligible-categories <file.csv>` | Add linked eligibility category rules (`child_slug,category_slug`) |
| `export:linked-eligible-categories <file.csv>` | Export linked eligibility category rules to CSV |
| `import:downloadable-files <file.csv>` | Add downloadable file attachment metadata (`product_slug,asset_id,position,label`) |
| `export:downloadable-files <file.csv>` | Export downloadable file attachment metadata to CSV |
| `import:downloadable-grant-settings <file.csv>` | Set per-product download grant overrides (`product_slug,expiry_days,download_limit`) |
| `export:downloadable-grant-settings <file.csv>` | Export per-product download grant overrides to CSV |
| `import:catalog <file.csv>` | Import categories, products, variants, stock, prices and the category link from one CSV (`products_full.csv`) |
| `import:stock <file.csv>` | Import stock quantities from CSV |
| `export:stock <file.csv>` | Export stock quantities to CSV |
| `import:customers <file.csv>` | Import customers from CSV |
| `export:customers <file.csv>` | Export customers to CSV |
| `import:attributes <file.csv>` | Import attribute & group definitions from CSV |
| `export:attributes <file.csv>` | Export attribute & group definitions to CSV |
| `import:categories <file.csv>` | Import category tree from CSV |
| `export:categories <file.csv>` | Export category tree to CSV |
| `import:prices <file.csv>` | Import prices from CSV |
| `export:prices <file.csv>` | Export prices to CSV |
| `export:epr <file.csv>` | Export EPR packaging metadata (`--include-empty`) |
| `export:oss <file.csv>` | Export OSS/IOSS tax report (`--summary`, `--from=YYYY-MM-DD`, `--to=YYYY-MM-DD`; whole days in the shop time zone) |
| `jobs:list` | List background jobs (`--type=X`, `--status=Y`, `--limit=N`, `--offset=N`, `--json`) |
| `jobs:show <id>` | Show a job's full detail (`--json`) |
| `jobs:retry <id>` | Retry a failed job (full try budget again; `attempts` keep counting) |
| `jobs:requeue <id> [--min-age=5m` / `--terminal --force]` | Requeue processing (min-age), or keep-attempts terminal re-pend (`--terminal --force` for exhausted failed / done / cancelled; bare `--terminal` rare); OnRequeued; postgres; API ungated |
| `jobs:cancel <id>` | Cancel a pending job |
| `cache:stats` | Show cache occupancy (`--json`) |
| `cache:clear` | Clear cache (`--prefix=<p>`, `--tag=<t>`, `--key=<k>`, or `--all`) |
| `cache:purge-url` | Purge full-page cache keys for a storefront path |
| `i18n extract` | Write every msgid used by `t`/`tn` (templates, JS) and `T`/`Tn` (Go) to `i18n/packs/en.yaml` (`-templates`, `-js`, `-go`, `-out`); no config or database needed |
| `i18n check <pack.yaml>` | Compare a language pack with `en.yaml`: missing/unused messages (warnings), wrong placeholders or plural forms (errors; `-strict` fails on warnings too) |
| `schedule:list` | List registered scheduled tasks (`--json`) |
| `schedule:trigger <name>` | Trigger a scheduled task immediately |
| `schedule:enable <name>` | Re-enable a scheduled task |
| `schedule:disable <name>` | Disable a scheduled task |
| `plugins report` | Print registered extension points and ports (`--json`) |
| `admin:create --email <e> [--name <n>]` | Create an admin; password prompted without echo, or one line with `--password-stdin` |
| `admin:set-password --email <e>` | Set an admin's password (ends older sessions); `--password-stdin` for scripts |
| `admin:disable --email <e>` | Disable an admin and end its sessions (not the last active admin) |

Run `./app help` for the live command list from the current binary.

## Documentation

Index: [`docs/README.md`](docs/README.md). Product guides live in [`docs/guides/`](docs/guides/). Working history (phase roadmaps, PR specs) lives on the `dev` branch under `docs/phase-*`.

### Guides

- [Merchant Guide](docs/guides/MERCHANT.md) — day-to-day store operations, admin UI, orders, and catalog workflows
- [Deployment Guide](docs/guides/DEPLOYMENT.md) — Docker, GHCR releases (`sha-<commit>` / digest pins), bare metal, TLS, backups, and monitoring
- [Developer Guide](docs/guides/DEVELOPER.md) — three-tier plugin model, extension points, events, pipelines, and API integration
- [Runtime Modes](docs/guides/RUNTIME_MODES.md) — dev vs production process layout (`serve`, `worker`, `scheduler`, `app dev`)
- [EU Compliance](docs/guides/COMPLIANCE_EU.md) — Omnibus, WEEE, EPR, GPSR mapping
- [Integrator Platform](docs/guides/INTEGRATOR_PLATFORM.md) — ports, CSV/ERP seams, precedence
- [Theme author guide](docs/guides/THEME_SLOTS.md) — child themes, slots, `theme:init`
- [Language packs](docs/guides/LANGUAGE_PACKS.md) — shop wording per language, plurals, install
- [Headless storefront](docs/guides/HEADLESS.md) — REST client notes + [`examples/headless-vanilla`](examples/headless-vanilla)
- [Extension Points](docs/guides/EXTENSION_POINTS.md) — which mechanism to use (events, hooks, pipelines, workflows, registries)
- [Plugin Composition](docs/guides/PLUGIN_COMPOSITION.md) — multi-plugin ordering and precedence
- [Plugin Authoring Guide](PLUGINS.md) — core vs external boundaries, extension mechanisms, deferred capabilities
- [Runbook](RUNBOOK.md) — incident response, probes, and operator troubleshooting

### Reference

- [Commercial Licensing](docs/COMMERCIAL.md) — open core (GPL) vs paid B2B module
- [C4 Context Diagram](docs/diagrams/c4-context.md) — system context
- [C4 Container Diagram](docs/diagrams/c4-container.md) — runtime containers
- [C4 Component Diagram](docs/diagrams/c4-component.md) — major component boundaries
- [C4 Code Diagram](docs/diagrams/c4-code.md) — code-level structure

### Working history

Phase roadmaps, PR specs, and historical design dumps stay on the `dev` branch under `docs/phase-*`. They are stripped when promoting to `main`; old `main` bookmarks under that prefix 404 by design.

## License

See [LICENSE](LICENSE).