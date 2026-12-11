# Phase 19 — Correctness fixes

A December 2026 audit found that the checkout-to-payment path loses money and stock: orders never reach `paid`, sold stock returns to the shelf, discounts and shipping are not charged correctly, and a resubmitted checkout makes a second order. It also found refund, access-control and background-job defects.

This phase fixes them. It does not add merchant features.

- Findings: [`AUDIT.md`](AUDIT.md)
- Tracks, decisions and order: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**Active.** Track A (order close-out, PR-1900–1904), Track B (charged amount, PR-1909–1917) and Track C (payments and refunds, PR-1919–1929) are done. Track D (access control, PR-1930–1939) is done. Track E (background work, PR-1940–1949) is done. Track F (stock, cart, plugins, PR-1950–1959) is done with this PR; every audit finding is fixed except F39 and F40 (deferred). Track G (pain points, PR-1966–1993) records operator observations and stays planned until a batch is ready to fix. PR-1960 (public local media URLs), PR-1961 (header menu picker), PR-1962 (ICO favicons), PR-1963 (category images), PR-1964 (checkout countries follow shipping zones), PR-1965 (checkout draft kept in the tab), PR-1973 (the cart page is not cached by the browser), and PR-1989 (installer asks the server questions and the storefront defaults on) are done and are not audit findings.

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 10 | Platform excellence (audit-driven hardening) | Shipped |
| Phase 18 | Vouchers | Shipped |
| **Phase 19** | Correctness fixes from the 2026-12 audit | Active |
