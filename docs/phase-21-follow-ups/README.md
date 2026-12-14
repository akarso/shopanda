# Phase 21 — Follow-ups from Phases 19 and 20

Phases 19 (correctness) and 20 (payment and shipping methods in admin) are done. Their PR specs list gaps they left on purpose: a risk noted and not fixed, a list capped at one page, a column missing from CSV, a check not run against a real service. This phase collects those gaps in one place and fixes the ones worth fixing.

Sources are the "Not done / risks" and "Known gaps" sections of the Phase 19 and 20 PR specs. Gaps a later PR already closed are left out. Five gaps were checked in the code at `dev` `7e4cbf03`; the rest are re-checked when their PR starts.

- Gaps, tracks and order: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**In progress.** Track A is open. PR-2106 puts the current manual payment instructions in the order confirmation email. PR-2102 waits for Q1, PR-2105 for Q2, and PR-2103 waits for PR-2102.

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 19 | Correctness fixes from the 2026-12 audit | Done |
| Phase 20 | Payment and shipping methods in admin | Done |
| **Phase 21** | Follow-ups from Phases 19 and 20 | In progress |
