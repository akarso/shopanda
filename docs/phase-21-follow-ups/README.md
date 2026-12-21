# Phase 21 — Follow-ups from Phases 19 and 20

Phases 19 (correctness) and 20 (payment and shipping methods in admin) are done. Their PR specs list gaps they left on purpose: a risk noted and not fixed, a list capped at one page, a column missing from CSV, a check not run against a real service. This phase collects those gaps in one place and fixes the ones worth fixing.

Sources are the "Not done / risks" and "Known gaps" sections of the Phase 19 and 20 PR specs. Gaps a later PR already closed are left out. Five gaps were checked in the code at `dev` `7e4cbf03`; the rest are re-checked when their PR starts.

- Gaps, tracks and order: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**In progress.** Tracks A–D, F and G are done. In Track E, PR-2140 ran the Meilisearch, SMTP and full-page cache checks; its one failure is fixed in PR-2141 (done). The Stripe checks (PR-2140b) need a Stripe test account. Track G holds the shop owner's pain points of 2026-12-18: PR-2150 (tax note wording), PR-2151 (pager layout), PR-2151b (numbered pages on every list), PR-2152 (200 rows per page), PR-2153 (hint spacing), PR-2158 (related products search typing backwards), PR-2159 (icon buttons), PR-2159b (sort marks), PR-2154 (menu category tree), PR-2155 (admin form layout, product page), PR-2155b (settings screens and editors on the form layout), PR-2156 (product form sections), PR-2157 (attribute group per product) and PR-2157b (attribute group in bulk edit and CSV) and PR-2155c (the remaining admin forms) are done. Track H reviews the free / paid split: PR-2160 (dead customer group code out of core) is done; PR-2161 (`COMMERCIAL.md` draft with separate paid modules) is planned. Track I: PR-2162 (`unit.sh` passes on `dev` again) is done. Per-PR status: [`prs/README.md`](prs/README.md).

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 19 | Correctness fixes from the 2026-12 audit | Done |
| Phase 20 | Payment and shipping methods in admin | Done |
| **Phase 21** | Follow-ups from Phases 19 and 20 | In progress |
