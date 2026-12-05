# Phase 16 — Visual refresh roadmap

## Strategy

* Audit and decide before touching CSS (Track A). Direction choices are asked with a recommendation, never assumed.
* Foundation (tokens, vendored assets) before any page work on each surface.
* Admin (Track B) and storefront (Track C) are independent after PR-1301 and can run in parallel.
* Each page PR ships before/after screenshots and keeps markup hooks stable.
* PR specs live under `prs/` (**PR-1300–1339**). Each PR is **`[oss]`**.
* Individual PR specs at this stage carry Summary / Why / Scope / Out of scope / Decisions / Follow-up. Validation and documentation sections are written when the PR is implemented.

## Tracks

| Track | Goal | PR range | Delivers |
| --- | --- | --- | --- |
| **A** | Audit + direction | PR-1300–1304 | Baseline screenshots, findings, maintainer-approved `DESIGN_DIRECTION.md` |
| **B** | Admin | PR-1310–1319 | Vendored Pico + tokens, shell/nav, tables, forms, dashboard/feedback, a11y + dark mode |
| **C** | Storefront default theme | PR-1320–1332 | Tokens + fonts, header/footer, home/PLP, PDP, cart/checkout, account, product details, listing ranges, redesign chrome/home/PDP, a11y/responsive |
| **D** | Closeout | PR-1330 | After screenshots, theme token reference, product docs |
| **E** | Theme extension seams | PR-1333–1336 | Partials and slots for PDP details, buy box, listing, home categories; page scripts in `static/js` |

Recommended order: **A** first (PR-1302 adds the redesign pass and D10–D14). Then **B 1310** and **C 1320** in parallel. Page PRs in each track in numeric order, with PR-1327 and PR-1328 before the storefront a11y pass. A11y passes (1315, 1326) last per track. **D** last.

```text
1300 → 1301 → 1302 ─┬─> 1310 → … → 1315 → 1316 → 1317 → 1318 → 1319 ─┐
                    │                                                    ├──> 1330
                    └─> 1320 → … → 1325 → 1327 → 1328 → 1329 → 1331 → 1332 → 1326 ─┘
```

## Coordination with Phase 15

Phase 15 adds admin pages and edits storefront header/footer. Avoid restyling the same markup twice:

| Phase 15 PR | Touches | Rule |
| --- | --- | --- |
| PR-1203, 1204, 1214, 1221, 1222 | New admin pages | Prefer landing **after 1310–1313** so they use the new form/table components. If they land first, 1312/1313 restyle them too. |
| PR-1223 | `_header.html`, logo/title/tagline | Land **before PR-1321**; 1321 styles the logo/tagline markup 1223 introduces. |
| PR-1231 | `_footer.html` identity + CMS links | Land **before PR-1321**, or 1321 restyles footer only and leaves structure to 1231. |

## Target outcome

When Phase 16 ships:

- Admin and storefront each have a documented token layer; no page uses literal colors
- Admin loads with **no CDN** requests (Pico, fonts, icons vendored)
- Admin lists, forms, settings, and dashboard share one set of components
- Default theme home, PLP, PDP, cart, checkout, and account follow one type scale and spacing rhythm
- Child themes can restyle by overriding a handful of documented variables in `custom.css`
- Both surfaces meet WCAG 2.2 AA for contrast, focus visibility, and keyboard use (per D9)
- Before/after screenshots exist for every touched route

## Track A — Audit + direction (PR-1300–1301)

| PR | Title | Short description |
| --- | --- | --- |
| PR-1300 | Design audit + baseline | Playwright baseline screenshots of admin and storefront routes; findings by severity; per-PR fix list. Docs only. **Done.** |
| PR-1301 | Design direction | Put decisions D1–D9 to the maintainer with recommendations and rendered swatches; record answers in `specs/DESIGN_DIRECTION.md`. Docs only. **Done.** |
| PR-1303 | Default flat rate currency | Found during the redesign audit: the core flat rate quotes in the order currency, so a fresh PLN install can check out. **Done.** |
| PR-1304 | Static assets skip the rate limiter | Found during the redesign audit: embedded admin files and theme `/static/` no longer spend the per-IP bucket, so admin reloads do not 429. **Done.** |

## Track B — Admin (PR-1310–1319)

| PR | Title | Short description |
| --- | --- | --- |
| PR-1310 | Admin foundation | Vendor Pico v2; token layer mapped onto Pico vars; type scale; icon sprite (if D8). Logo flex is the only layout change. **Done.** |
| PR-1311 | Admin shell + navigation | Header, sidebar groups, active state, context switcher, mobile collapse. **Done.** |
| PR-1312 | Admin lists + tables | Table density, toolbars/filters, pagination, status badges/chips, empty states. **Done.** |
| PR-1313 | Admin forms + settings | Field groups, hints, scope badges/notes, validation states, save bar. **Merged.** Spec stays in progress until composition and visibility markup land. |
| PR-1314 | Admin dashboard + feedback | Stat cards, alerts/toasts, loading states, confirm dialogs. **Done.** |
| PR-1315 | Admin accessibility + dark mode | Contrast, focus rings, keyboard nav, landmarks; admin dark scheme (D7 chose both surfaces; storefront dark is PR-1326). **Done.** |
| PR-1316 | Admin density | D10: 14px UI text, 36px controls, action in the title row, breadcrumb back links, no “Global” chips. **Done.** |
| PR-1317 | Admin shell | D11/D12: light top bar, one scope switcher, sidebar collapses to an icon rail, collapsible groups, 641–850px overlap fixed, drawer focus verified. **Done.** |
| PR-1318 | Admin lists | Table surface, inline toolbar, sticky header, short IDs, Guest marker, local dates, sideways scroll under 1024px. **Done.** |
| PR-1319 | Admin order detail + dashboard | Two-column order detail with grouped cards and aligned totals; uniform stat tiles. **Done.** |

## Track C — Storefront default theme (PR-1320–1328)

| PR | Title | Short description |
| --- | --- | --- |
| PR-1320 | Storefront foundation | Two-layer tokens with legacy aliases; self-hosted Newsreader; literal colors in `style.css` point at the tokens. **Done.** |
| PR-1321 | Header, nav, footer | Closed cart and account disclosures; menu disclosure under 640px; text nav vs labeled categories. **Done.** |
| PR-1322 | Home + listing | `home.html`, `category.html`, `product_list.html`, product card. **Done.** |
| PR-1323 | Product page | `product.html`: gallery, price block, variant/options, add-to-cart, details. **Done.** |
| PR-1324 | Cart + checkout | `cart.html`, `checkout_*.html`: step indicator, summary, forms. **Done.** |
| PR-1325 | Account area | `account_*.html`, `_account_nav.html`. **Done.** |
| PR-1326 | Storefront accessibility + responsive | Contrast, focus, keyboard, 390px/900px breakpoints, `page.html`, storefront dark scheme (D7). **Done.** |
| PR-1327 | Product details | Description, specifications, and reviews under the buy box. **Done.** |
| PR-1328 | Listing ranges | Price first, then a min/max for number attributes. **Done.** |
| PR-1329 | Storefront chrome | D13: header band with search and icon links, nav row with a Categories menu, 4px controls, footer columns, skip link fix. **Done.** |
| PR-1331 | Home + listing | Open hero and category tiles, borderless cards with the D14 placeholder, filter column / “Filters” panel, sort menu. **Done.** |
| PR-1332 | Product, cart, checkout | Gallery + sticky buy box, open detail sections, numbered steps, non-stretching summary. **Done.** |

## Track D — Closeout (PR-1330)

| PR | Title | Short description |
| --- | --- | --- |
| PR-1330 | Closeout | After screenshots vs PR-1300 baseline; token reference in THEME_SLOTS; MERCHANT/DEVELOPER/RUNBOOK notes. **Done.** |

## Track E — Theme extension seams (PR-1333–1336)

Make the default theme easier to extend: smaller partials a child theme can override alone, page scripts in `static/js`, and slots where plugins asked for them. No visual change.

| PR | Title | Short description |
| --- | --- | --- |
| PR-1333 | PDP details partial | `_product_details.html` and the `pdp.details` slot. **Done.** |
| PR-1334 | PDP buy box partials | `_product_offer.html`, `_product_buy_form.html`; assignment and review scripts move to `static/js`; `static_url` template function. **Done.** |
| PR-1335 | Listing partials | `_listing_toolbar.html`, `_pagination.html`, `_breadcrumbs.html`; `plp.filters` and `plp.results` slots; range filter script to `static/js`. **Done.** |
| PR-1336 | Home categories + override guide | `_home_categories.html` and the `home.categories` slot; “which file to override” table in THEME_SLOTS. **Done.** |

## Out of scope (phase)

| Item | Why |
| --- | --- |
| React / Tailwind / bundler for admin | Rewrite, not a refresh; AGENTS.md small-PR rule |
| Second shipped storefront theme | Later phase; this restyles `default` |
| Color / typography admin UI | Phase 15 non-goal stands; tokens live in CSS |
| Email templates / invoice PDF styling | Phase 15 Track B owns email layout |
| New backend data for layouts | Visual only |
| `examples/headless-vanilla` | Example, not product |

## Licensing

All PRs **`[oss]`** (GPL v3). Vendored assets must be GPL-compatible (Pico MIT, Lucide ISC, OFL fonts).
