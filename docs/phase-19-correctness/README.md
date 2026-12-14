# Phase 19 — Correctness fixes

A December 2026 audit found that the checkout-to-payment path loses money and stock: orders never reach `paid`, sold stock returns to the shelf, discounts and shipping are not charged correctly, and a resubmitted checkout makes a second order. It also found refund, access-control and background-job defects.

This phase fixes them. It does not add merchant features.

- Findings: [`AUDIT.md`](AUDIT.md)
- Tracks, decisions and order: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**Done.** Tracks A–F fix every audit finding except F39 and F40 (deferred). Track G (pain points, PR-1966–1999) is done. PR-1960–1965, PR-1973 and PR-1989 are done and are not audit findings. Gaps the PR specs left open, F39 and F40 are tracked in Phase 21 (`docs/phase-21-follow-ups/`, PR-2100).

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 10 | Platform excellence (audit-driven hardening) | Shipped |
| Phase 18 | Vouchers | Shipped |
| **Phase 19** | Correctness fixes from the 2026-12 audit | Done |
| Phase 21 | Follow-ups from Phases 19 and 20 | Planned |
