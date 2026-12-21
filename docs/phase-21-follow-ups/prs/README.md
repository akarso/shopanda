# Phase 21 — PR index

| PR | Status | Summary |
| --- | --- | --- |
| [PR-2100](PR-2100.md) | done | Phase plan: gaps FU01–FU30 from Phases 19 and 20, tracks A–F, open questions Q1–Q3 |
| [PR-2101](PR-2101.md) | done | Cart promotion limited to chosen lines: VAT base from those lines only (FU01) |
| [PR-2102](PR-2102.md) | done | Pending plugin payments expire; order fails and stock returns (FU02) |
| [PR-2103](PR-2103.md) | done | Staff settle or fail a pending payment by hand (FU03) |
| [PR-2104](PR-2104.md) | done | Admin full refund gives store credit back (FU04) |
| [PR-2105](PR-2105.md) | done | Shop time zone for promotion rules (FU05) |
| [PR-2106](PR-2106.md) | done | Manual payment instructions in the order email (FU06) |
| [PR-2110](PR-2110.md) | done | Admin users: all admins, not the first 50 customers (FU07) |
| [PR-2111](PR-2111.md) | done | Bulk attribute edit beyond the first page (FU08) |
| [PR-2112](PR-2112.md) | done | Server-side product search; upsell and cross-sell picker uses it (FU09, part 1) |
| [PR-2112b](PR-2112b.md) | done | Promotion rule editor: product condition values from server search (FU09, part 2) |
| [PR-2113](PR-2113.md) | done | Image picker paging and search (FU10) |
| [PR-2114](PR-2114.md) | done | Back-in-stock sign-ups list and export (FU11) |
| [PR-2115](PR-2115.md) | done | "Weight missing" filter on the product list (FU12) |
| [PR-2116](PR-2116.md) | done | Warning for free shipping without limits (FU13) |
| [PR-2117](PR-2117.md) | done | Rate tier weights in the admin number format (FU14) |
| [PR-2120](PR-2120.md) | done | Header menu save purges cached pages (FU15) |
| [PR-2121](PR-2121.md) | done | Account page errors in the shop language (FU16) |
| [PR-2122](PR-2122.md) | done | Submenu opens on touch tablets (FU17) |
| [PR-2123](PR-2123.md) | done | Subcategory not shown twice in the menu (FU18) |
| [PR-2124](PR-2124.md) | done | Media used in a gallery cannot vanish silently (FU19) |
| [PR-2125](PR-2125.md) | done | Back-in-stock emails in the sign-up store's language (FU20) |
| [PR-2130](PR-2130.md) | done | Weight in product CSV (FU21) |
| [PR-2131](PR-2131.md) | done | Gallery images in product CSV (FU22) |
| [PR-2132](PR-2132.md) | done | Related products, upsells, cross-sells in product CSV (FU23) |
| [PR-2133](PR-2133.md) | done | Attribute group Hidden flag in attribute CSV (FU24) |
| [PR-2140](PR-2140.md) | done | Checks against real Meilisearch, SMTP and full-page cache (FU26–FU28): 48 of 49 pass; the failure is PR-2141 |
| PR-2140b | planned | Checks against Stripe test mode (FU25) |
| [PR-2141](PR-2141.md) | done | "In stock only" filter works with the full-page cache on (found by PR-2140) |
| [PR-2145](PR-2145.md) | done | Drop `variants.weight` (FU29) |
| [PR-2146](PR-2146.md) | done | Drop zone free-shipping threshold and kg tier columns (FU30) |
| [PR-2150](PR-2150.md) | done | Product page tax note reads "incl. 23% VAT (23,00 zł)" with rate and amount on |
| [PR-2151](PR-2151.md) | done | Shared pager layout: Per page left, range centre, pages right; none on an empty list |
| [PR-2151b](PR-2151b.md) | done | Numbered pages, First and Last on the lists still on Previous/Next |
| [PR-2152](PR-2152.md) | done | 200 rows per page in admin grids |
| [PR-2153](PR-2153.md) | done | Space under hint paragraphs across admin (seen in the menu editor) |
| [PR-2154](PR-2154.md) | done | Category tree on the menu's Categories link; generated tree or hand-nested categories, not both |
| [PR-2155](PR-2155.md) | done | Shared admin form layout: fields in a grid, input widths by kind |
| [PR-2155b](PR-2155b.md) | done | Settings screens and catalog and content editors on the shared form layout; old two-column list removed |
| [PR-2155c](PR-2155c.md) | done | Every remaining admin form on the shared form layout; a test keeps new forms on it |
| [PR-2156](PR-2156.md) | done | Product page in titled sections: General, Attributes, Price and tax, Shipping, Media; then Variants, Stock rules, Categories, type sections, Extensions, Reviews |
| [PR-2157](PR-2157.md) | done | Attribute group per product: groups on every product or chosen per product, dropdown on the form, hidden values kept |
| [PR-2157b](PR-2157b.md) | done | Attribute group in Update attributes and product CSV; attribute CSV `group_per_product` |
| [PR-2158](PR-2158.md) | done | Related products search on the product page no longer types backwards |
| [PR-2159](PR-2159.md) | done | One square icon button with the same arrows across admin, with spacing |
| [PR-2159b](PR-2159b.md) | done | Sort direction marks in grid headers use the sprite arrows |
| [PR-2160](PR-2160.md) | done | Dead customer group copy removed from core; its tests move to the b2b plugin |
| PR-2161 | planned | `COMMERCIAL.md` draft: free core plus separate paid modules |
| [PR-2162](PR-2162.md) | done | `unit.sh` passes on `dev` again: gofmt on 25 files, gofmt step on tracked files only, seed copy re-synced |

A PR spec (`PR-<id>.md`) is written when the PR is done.
