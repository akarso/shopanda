# Documentation

Shopanda splits **product docs** from **working history**. Git will not keep a folder on `dev` only unless promotion strips it — see `scripts/promote-dev-to-main.sh`. After a promote, `docs/phase-*` does not exist on `main`; old bookmarks under that prefix 404 by design.

## Product docs (ship on `main`)

These must stay complete on a clone of `main`. A default-branch checkout has to be operable and understandable.

| Path | Audience |
| --- | --- |
| [README.md](../README.md), [PLUGINS.md](../PLUGINS.md), [RUNBOOK.md](../RUNBOOK.md) | Operators, integrators, plugin authors |
| [guides/](guides/) | Merchant, deployment, developer, theme, headless, extension |
| [diagrams/](diagrams/) | Current C4 (context → container → component → code) |
| [COMMERCIAL.md](COMMERCIAL.md) | Open core and paid modules (draft) |
| [GOVULN_BASELINE.md](GOVULN_BASELINE.md) | CI fail-closed vuln exceptions |
| [PRODUCT_OWNED.md](PRODUCT_OWNED.md) | Product-owned vs upstream-hook path manifest |

Do **not** nest living operator or CI artifacts under `docs/phase-*`.

Product-fork runbooks (CI samples, upstream upgrade) live under [`runbooks/`](runbooks/) when present on this branch; promote keeps product guides, not phase history.

## Working history (`dev` only)

Phase folders, PR specs, in-progress roadmaps, and historical design dumps live under `docs/phase-*` on the `dev` branch. Check out `dev` to read them. Product guides name those paths in prose; they are not markdown links, because the href would 404 on `main`.

Phase 20 covers payment and shipping method settings in `docs/phase-20-checkout-methods/` on `dev`. Phase 21 collects the follow-ups Phases 19 and 20 left open in `docs/phase-21-follow-ups/` on `dev`. Phase 22 plans shopper-facing internationalization (locale formats, regional settings, a theme per store, language packs) in `docs/phase-22-internationalization/` on `dev`.

PRs targeting `dev` still write a PR spec and update the phase index/roadmap. PRs targeting `main` (hotfixes and promotes) update product docs only — they must not add `docs/phase-*`.

`dev` → `main` is never a raw merge. Use `scripts/promote-dev-to-main.sh`. The script force-removes every `docs/phase-*` path, including modify/delete conflicts from later promotes. If `dev` is already in `main` and those paths are still tracked, it dies — it is not a recovery tool; do not raw-merge and then re-run. `CI / docs-policy` replays the promote. `CI / docs-main` fails if those paths are tracked on `main`. Require `docs-main` on `main` only — not on `dev`.

## Guides

- [Building a product site](guides/PRODUCT_SITES.md) — product fork, portable checks, optional CI samples
- [Plugin runtime contract](guides/PLUGIN_RUNTIME_CONTRACT.md) — Migrator + `integration.sync.{slug}.*`
- [Merchant Guide](guides/MERCHANT.md)
- [Deployment Guide](guides/DEPLOYMENT.md)
- [Developer Guide](guides/DEVELOPER.md)
- [Runtime Modes](guides/RUNTIME_MODES.md)
- [EU Compliance](guides/COMPLIANCE_EU.md)
- [Integrator Platform](guides/INTEGRATOR_PLATFORM.md)
- [Theme author guide](guides/THEME_SLOTS.md)
- [Language packs](guides/LANGUAGE_PACKS.md) — shop wording per language, plurals, install
- [Headless storefront](guides/HEADLESS.md)
- [Extension Points](guides/EXTENSION_POINTS.md)
- [Plugin Composition](guides/PLUGIN_COMPOSITION.md)
- [Extension API](guides/EXTENSION_API.md)
