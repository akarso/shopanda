# Phase 16 — Visual refresh

Give the admin and the default storefront theme a deliberate, consistent look. Same stack (Pico + plain CSS + vanilla JS in admin; Go templates + htmx + plain CSS in `themes/default`). No new build pipeline, no framework swap.

## Why this phase

Phases 6–15 made the admin and storefront functionally complete. Visual quality never had its own track:

| Gap | Today | Impact |
| --- | --- | --- |
| Admin identity | Stock Pico v2 from a CDN + ~480 lines of overrides | Looks like a default template; CDN is a runtime dependency |
| Admin consistency | ~12k lines of `admin.js` render HTML ad hoc (`settings-scope-note`, `stat-card`, `chip`, `badge`, inline styles) | Same concept looks different page to page |
| Admin density | Pico defaults tuned for content sites | Tables and forms waste space; long settings pages |
| Storefront tokens | `style.css` has ~14 tokens but ~1,100 lines with repeated font stacks and literal values | Child themes cannot restyle by overriding a few variables |
| Storefront polish | Header/PLP/PDP/checkout styled once, never reviewed as a whole | Uneven hierarchy, spacing, and responsive behavior |
| Accessibility | Never audited | Contrast, focus, and keyboard gaps unknown |

## Design principles

- **Ask, then build.** Every visual direction choice is put to the maintainer with a recommendation (PR-1301). Nothing aesthetic is decided silently inside an implementation PR.
- **Tokens first.** Each surface gets a token layer (color roles, type scale, spacing, radius, shadow) before any page is restyled. Pages consume tokens; no new literal colors.
- **Same stack.** Plain CSS, no preprocessor, no npm. Admin stays an embedded SPA (`go:embed dist/*`). Storefront stays theme files on disk.
- **No CDN at runtime.** Pico, fonts, and icons are vendored and served from the binary / theme `static/`.
- **Markup contracts stay stable.** `data-*` hooks, IDs, and classes used by `admin.js`, the `*_test.js` suites, Go handler tests, and child themes are kept or migrated in the same PR.
- **Child themes keep working.** `themes/_starter` and any `parent: ../default` theme must render without edits; new tokens are additive.
- **One surface area per PR.** Reviewable in ~10–20 minutes with before/after screenshots.

See [`ROADMAP.md`](ROADMAP.md), [`specs/VISUAL_REFRESH.md`](specs/VISUAL_REFRESH.md), and [`prs/`](prs/).

## Status

**Done.** PR-1300–1304, PR-1310–1319, PR-1320–1332, and PR-1330 are complete. Track E (theme extension seams, PR-1333–1336) adds partials and slots; PR-1333–1336 are done. PR-1313’s spec keeps its note about composition and visibility markup. Range **PR-1300–1339**. Before/after: `baseline/` vs `after/1330/`; findings closed in `specs/DESIGN_AUDIT.md`.

### Backlog (next phase)

- Home page “New in” products (home handler query + full-page-cache tags).
- Product edit split into sections or tabs; a richer empty state for Media.
- One Apply for all listing filters; an active-filter count on the phone Filters button.
- Cart line thumbnails (cart items need an image URL); a −/+ quantity stepper.
- Themed 404 page; a title on CMS pages.
- Guest email on the admin order list (list API field).
- Dashboard “Revenue today” mixes currencies; `/api/v1/admin/customer-groups` 404 on every admin load.
- Remove the legacy storefront token aliases (deprecated in THEME_SLOTS).
- Card-level slots (badges on each product card) need a design for card context.

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 6 | Merchant-complete admin SPA | Shipped |
| Phase 7 Track F / 14 | Theme inheritance, slots, `theme:init`, headless | Shipped |
| Phase 15 | Store identity, email templates admin, Appearance (themes, logo, tagline) | Shipped — see coordination in ROADMAP |
| **Phase 16** | Visual refresh: admin + default theme | **Done** — PR-1330 |
