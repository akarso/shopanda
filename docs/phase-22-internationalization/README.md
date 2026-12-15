# Phase 22 — Internationalization (shopper-facing)

Shopanda can run several stores from one install, each with its own domain, currency, country and language. What a shopper sees is still mostly fixed to one region:

- Prices show as `EUR 12.99` with a dot and 2 decimals everywhere.
- Dates are ISO in UTC.
- Weight is in kg.
- The storefront wording is English text inside the theme's templates.

A US store needs `$1,234.50`, `12/15/2026` in a US time zone, weight in lb and English wording. A Polish store next to it needs `1234,50 zł` (`12 345,00 zł` from five digits, per CLDR), `15.12.2026`, Europe/Warsaw, kg and Polish wording. This phase makes that possible.

- Tracks, PRs and order: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Goals

- Money, numbers and dates formatted for each store's locale, in every place a shopper reads them: storefront, emails, invoice PDF.
- A shop time zone and a time zone per store, used for shopper-facing dates and for calendar boundaries ("today", report ranges, promotion schedules).
- Weight shown and entered in kg or lb.
- A first day of the week per store.
- One theme per store, served at the same time.
- Language packs: storefront wording, storefront JS, emails and invoice labels come from a per-language message file. A merchant can change single phrases.

## Non-goals

- Translating the admin. The admin stays English; a later phase.
- New translatable content: category names, menus, attributes and shipping/payment method names (see "Not in this phase" in the roadmap).
- Language prefixes in URLs, `hreflang`, right-to-left scripts.
- Currency conversion between stores.

## Status

**In progress.** PR-2200 is the plan; Track A: PR-2201 (locale formatter, email money) PR-2202 (storefront and invoice PDF money) PR-2203 (dates), PR-2204 (admin money decimals) and PR-2205 (machine price decimals) are done, so Track A is complete. Track B: PR-2210 (regional settings) PR-2211 (dates in the store time zone) PR-2212 (calendar boundaries), PR-2213 (storefront weight), PR-2214 (admin weight unit), PR-2215 (CSV weight in lb) and PR-2216 (first day of the week) are done, so Track B is complete. Track C: PR-2220 (one theme per store) is done. Track D: PR-2230 (store languages) PR-2231 (message catalog) PR-2232 (theme `t` / `tn`) PR-2233 (`i18n extract` / `check`) PR-2234 (default theme text) PR-2235 (storefront Go strings, theme `i18n/<lang>.yaml`) PR-2236 (storefront JS text) PR-2237 (emails) PR-2237b (invoice labels) PR-2238 (core packs: English, Polish) PR-2239 (merchant wording overrides, API) and PR-2239b (Storefront wording screen) are done, so Track D is complete. Every planned PR is done; still open is the "Done when" check on one install with a US and a PL store. Per-PR status: [`prs/README.md`](prs/README.md).

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 21 | Follow-ups from Phases 19 and 20 | Done except Track E (staging checks) |
| **Phase 22** | Internationalization (shopper-facing) | In progress |
| Later | Admin translation; translatable categories, menus, attributes, method names | Not planned yet |
