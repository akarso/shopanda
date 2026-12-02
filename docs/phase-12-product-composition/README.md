# Phase 12 — Product Types & Composition

Give the catalog a real product-type model (simple, virtual, bundle, grouped, configurable, downloadable), a proper multi-axis visibility/purchasability model, and two product-to-product relationship mechanisms — catalog-time composition (bundle/grouped) and a many-to-many "linked child" relationship with instance-level assignment, the mechanism a parent "card" + child "ticket" catalog needs.

## Why this phase

A conversation about a concrete use case — a sellable "card" product (simple or virtual) that free-standing "ticket" products get assigned to, where a ticket must not be independently sellable or visible until it's assigned — surfaced that the current catalog model can't express it, and exposed several gaps along the way that matter beyond that one use case:

- **No product-type concept at all.** `catalog.Product` has only a lifecycle `Status` (draft/active/archived); there's no simple/virtual/bundle/grouped/configurable/downloadable distinction anywhere in the domain, API, or admin.
- **No product-to-product relationship** other than `Variant` (SKU/attribute variation of one product, not a separate sellable product) and category assignment. Nothing lets one product reference another as a component, a sibling, or a dependency.
- **Visibility/purchasability was barely enforced before Track B.** Core product reads and cart add historically applied **no status filter** — draft/archived products were publicly readable and addable. PR-1054 closed that gap (active-only storefront reads + cart/checkout gates). The remaining Track B work is a four-axis visibility/purchasability model (PR-1055+), not a single `Status` flag.
- **Zero-price products can't be created.** `pricing.NewPrice` rejects any amount that isn't strictly positive — a card that should be sellable at 0 hits a validation error before there's even a visibility question to answer.

This phase closes all four gaps as one coherent piece of work: the type field and visibility model are the foundation everything else (bundle, grouped, linked, downloadable) is built on, not four independent patches.

## Design principles carried through every track

- **Two API surfaces, not one filtered-by-convention surface.** Admin API stays unrestricted (sees every product regardless of status/visibility, as today). Public/storefront-facing reads — REST and GraphQL alike — enforce visibility and purchasability consistently; in a headless deployment this API *is* the storefront, so there's nothing to "ignore" the visibility model for.
- **Visibility is four independent axes, not one flag.** `VisibleInCatalog`, `VisibleInSearch`, `VisibleIndividually` (direct PDP access), and `Purchasable` are computed independently from a default rule (see Track B), with an explicit `VisibilityMode: auto | visible | hidden` override per axis for the cases the default rule gets wrong for a specific merchant.
- **Catalog-time composition and instance-time assignment are different mechanisms, not one generalized "relationship" type.** Bundle/grouped (Track C) are merchant-defined at catalog time and identical for every buyer. Linked products (Track D) are a many-to-many catalog-time *eligibility* relationship plus a separate, instance-level assignment record created at order/fulfillment time — a ticket product isn't "in a bundle with" a specific card, it becomes eligible for assignment to *any* compatible card, and a specific purchased ticket gets bound to a specific purchased card afterward.
- **Extend the existing pricing/stock/tax/returns pipelines, don't fork them.** Bundle pricing rollup goes through the existing pricing pipeline; bundle/linked-child returns go through the existing Returns/RMA domain at line-item granularity; digital-goods tax handling extends the existing EU compliance module. No parallel systems.
- **GraphQL gets the same read parity REST gets, because it already does.** `plugins/core/graphql` already exposes product queries (Phase 7 Track E's "same operation via admin REST, GraphQL, and plugin registration" precedent) — extending its schema with the new fields is a schema addition, not new infrastructure. This is a different question from Phase 11's "REST only for the new jobs/cache/scheduler admin endpoints" decision — that was about *new admin surfaces* with no existing GraphQL presence; this is about the *product catalog*, which already has one.

See [`ROADMAP.md`](ROADMAP.md) for the full track breakdown, sequencing, and PR specs under [`prs/`](prs/).

## Status

**PR-1083 closed the original list** (PR-1048–1083). **PR-1084** is a follow-up: public catalog offers for price and on-hand availability. **PR-1085** lets the default product page sell a flagged product after the shopper chooses Assign later or an owned card. **PR-1086** adds CSV for per-product download grant overrides (`import:downloadable-grant-settings` / `export:downloadable-grant-settings`). **PR-1087** shows that same choice on an unflagged bundle when a required leaf has `requires_linked_parent`. The request uses the bundle product id. One flagged leaf may name an owned card. Two or more required flagged leaves are Assign later only: the page hides the owned card, and add, checkout, and order creation refuse `assignment_parent_unit_id`. An optional leaf does not ask for a choice. `import:bundle-components` still does not publish `ProductUpdated` or purge the kit full-page cache, so a cached kit page can keep the old form until TTL or a manual purge. **PR-1088** stores configurable options and values. Admin can list and replace them. The parent is still sold as it is today: there is no storefront selector and no variant binding. Remaining caveats: VAT sign-off for digital VAT (PR-1076) is still open; the configurable selector and variant binding remain; assignment units stay on Sales → Assignments (order-tied; no CSV).

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 11 | Jobs, search & cache — admin reachability + full-page cache | Shipped (PR-1027–1049 under `docs/phase-11-jobs-search-cache/prs/` — different work from Phase 12’s PR-1048/1049) |
| **Phase 12** | Product types & composition — type model, visibility, bundle/grouped, linked products & assignment, downloadable | **Engineering complete (with caveats)** — PR-1088 stores configurable options in admin HTTP; the storefront selector and variant binding remain; PR-1087 stamps one required flagged bundle leaf; two or more such leaves are Assign later only; `import:bundle-components` does not refresh the kit page cache; VAT sign-off and assignment CSV remain; ids collide with Phase 11 — use phase folder |
| Phase 13 | Plugin-owned migrations + on-demand sync jobs | Done — [phase-13-plugin-runtime](../phase-13-plugin-runtime/README.md) |
