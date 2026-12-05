# Redesign audit — second pass

Status: done (PR-1302). Findings only. Decisions are D10–D14 in [DESIGN_DIRECTION.md](DESIGN_DIRECTION.md).

Captured 5 Dec 2026 on `dev` after PR-1328, from a local server with the seed data plus six guest orders. Viewports 1440, 800, and 390. Files: [`../baseline/1302/`](../baseline/1302/). The category and product findings also use `after/1327/` and `after/1328/` (`/categories/audio`, `/products/demo-audio-01`).

Phase 16 so far fixed tokens, color, type, contrast, and keyboard paths. This pass looks at what is left: size, density, structure, and how much chrome each page carries.

## Admin

| # | Route | Finding | Severity | Owning PR |
| --- | --- | --- | --- | --- |
| A1 | every page | Controls are Pico’s defaults: inputs, selects, and buttons about 50px tall with 16px text. Primary buttons (“New Product”, “Save Store”) read as marketing CTAs. | high | PR-1316 |
| A2 | lists | The page action sits on its own row under the title. “Back to orders” is a plain link under the H2. | medium | PR-1316 |
| A3 | every page | The sidebar has about 40 links at 40px each, ten groups always open, and no way to collapse it on desktop. It scrolls further than most pages. | high | PR-1317 |
| A4 | every page | The header is a solid accent bar with three separate selects (store, language, currency). From 641px to 850px the logo text overlaps the store select. | high | PR-1317 |
| A5 | 390 | After closing the drawer with the scrim or by navigating, focus is lost (PR-1311 review). | medium | PR-1317 |
| A6 | orders, products | Tables sit on the page without a surface or toolbar. The status filter is a full-size form above the table. The ID column is a truncated UUID; Customer is empty for guests. Dates are ISO (`2026-12-05T10:39:34Z` on detail). | medium | PR-1318 |
| A7 | 800, 390 | Wide tables cut columns (Date, Action, Status) with no visible scroll affordance. | medium | PR-1318 |
| A8 | order detail | One long card of “Label: value” paragraphs. Totals are left-aligned prose. Status, customer, shipping, and payment are not grouped. | high | PR-1319 |
| A9 | dashboard | Stat cards carry an inner header with a rule; figures render at two sizes (6 and the revenue large, 3 and 0 small); cards have different widths. | medium | PR-1319 |
| A10 | product edit | A “Global” / “Translatable” chip on every field. | low | PR-1316 |

## Storefront

| # | Route | Finding | Severity | Owning PR |
| --- | --- | --- | --- | --- |
| S1 | every page | Boxes in boxes: the header, hero, listing header, filters, product, details, and cart each sit in a bordered card; the cart is a card inside a card. | high | PR-1329, PR-1331, PR-1332 |
| S2 | every page | Pill buttons everywhere (Search, Cart, Grid/List, sort, pagination), although `--radius-control` is 4px. Sort and view toggles weigh the same as Checkout. | high | PR-1329 |
| S3 | header | Account sits above Cart, “Cart preview” is a third button, Search is a full button. At 390 the header is about 45% of the first screen. Fourteen categories wrap to two rows of links. | high | PR-1329 |
| S4 | every page | The skip link peeks out at the top left (`top: -3rem` is less than its height). | medium | PR-1329 |
| S5 | footer | Three loose items, uneven alignment. | low | PR-1329 |
| S6 | home | Store name, one button, two links. No products. | high | PR-1331 |
| S7 | cards | Without an image the card repeats the product name on a grey tile, so the name shows twice. | medium | PR-1331 |
| S8 | category | Filters stack above the grid at full width: about 600px before the first product at 1440, about 1300px at 390 (header + title + sort + filters). Range inputs use browser styling, each range has its own Apply, six chip groups are always open, and the breadcrumb sits between the title card and the filters. | high | PR-1331 |
| S9 | product | No gallery column; the quantity field is a 260px pill. Description, Specifications, and Reviews are three more full-width cards; the spec table runs 1100px with a 200px label column. No breadcrumb. | high | PR-1332 |
| S10 | checkout | Steps are four button-like boxes. The order summary stretches to the form’s height, spacing its rows far apart. The country select keeps browser styling. | medium | PR-1332 |
| S11 | demo data | The seed has no product images, so every page relies on placeholders. | medium | D14 |

## Not visual, found in the same run

- Fresh install could not check out in PLN (flat rate fixed to USD) — fixed in PR-1303.
- Admin static files spent the rate-limit bucket; reloads returned 429 and a blank admin — fixed in PR-1304.
- The dashboard “Revenue today” sums orders in different currencies under the store currency. Open.
- The admin requests `/api/v1/admin/customer-groups` on every load and gets 404. Open.
