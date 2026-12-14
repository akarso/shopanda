# Phase 20 — Roadmap

All PRs target `dev`. Branch `pr-20-<num>-<slug>`. Details per PR: [`PLAN.md`](PLAN.md).

## Tracks

| Track | PRs | Outcome |
| --- | --- | --- |
| A — Foundation | PR-2000, PR-2001, PR-2002 | Settings table and resolver; open method codes; methods register with a settings schema (shipping and payment) |
| B — Checkout | PR-2003 (shipping), PR-2004 (payment) | Checkout shows only enabled, allowed methods in admin order with admin titles; refuses the rest |
| C — Admin | PR-2005 (API), PR-2006 (shipping UI), PR-2007 (payment UI) | Merchant switches and configures methods per store |
| D — Plugins | PR-2008, PR-2009 | Plugins add shipping and payment methods through `pkg/pluginsdk`, incl. async payments |
| E — Core shipping methods | PR-2010 (approved 2026-12-10), PR-2011 (shipping by weight from zone tiers) | Free shipping method, flat rate per item; weight-based table rate follows in its own PR |

## Order and dependencies

| PR | Title | Depends on | Status |
| --- | --- | --- | --- |
| [PR-2000](prs/PR-2000.md) | Method settings storage (domain, migration 138, Postgres repo) | — | done |
| [PR-2001](prs/PR-2001.md) | Open shipping and payment method codes (migration 139) | PR-2000 | done |
| [PR-2002](prs/PR-2002.md) | Methods register with a settings schema; flat rate amount from settings; per-method refunds | PR-2001 | done |
| [PR-2003](prs/PR-2003.md) | Checkout follows shipping method settings | PR-2002 | done |
| [PR-2004](prs/PR-2004.md) | Checkout follows payment method settings | PR-2003 | done |
| [PR-2005](prs/PR-2005.md) | Admin API for method settings | PR-2002 | done |
| [PR-2006](prs/PR-2006.md) | Admin UI: shipping methods | PR-2005 | done |
| [PR-2007](prs/PR-2007.md) | Admin UI: payment methods | PR-2006 | done |
| [PR-2008](prs/PR-2008.md) | SDK: plugin shipping and payment methods | PR-2004 | done |
| [PR-2009](prs/PR-2009.md) | SDK: payment settle port for async plugin payments | PR-2008 | done |
| [PR-2010](prs/PR-2010.md) | Core shipping methods: free shipping, flat rate per item | PR-2003 | done |
| [PR-2011](prs/PR-2011.md) | Shipping by weight from zone rate tiers | PR-2010, phase 19 PR-1992 | done |

Parallel work: after PR-2002, Track B (PR-2003 → PR-2004) and Track C (PR-2005 → PR-2006 → PR-2007) can run side by side; they touch different files except `cmd/api/wire_*.go` (merge carefully).

Merchant-visible milestone: PR-2003 + PR-2005 + PR-2006 = shipping methods fully manageable; PR-2004 + PR-2007 = payment methods.

## Decisions (2026-12-05)

- New table `checkout_method_settings`, per-field store inheritance.
- Secrets stay in env vars; admin shows only "set / missing".
- New phase 20 (phase 19 adds no merchant features).
- Method codes open to plugins in this series, incl. async payments (PR-2009).
- Manual payment instructions on the payment step and the order confirmation page; order email later.

## Risks

- Migration numbers 138/139: re-check `migrations/` on `dev` before each PR; phase 19 may add migrations.
- `cmd/api/wire_services.go` / `wire_routes.go` are hot files across phases; rebase often.
- Known failing test on `dev`: `internal/application/cart` `TestService_UpdateItemQuantity_DynamicBundleLeaf_StampedLine_EmptyRequest` (not ours).
