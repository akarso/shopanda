# Design audit — baseline

Status: closed (PR-1330). Baseline from PR-1300; after shots in [`../after/1330/`](../after/1330/) under the same file names.

Captured 3 Dec 2026 from a throwaway `dev` server with the default theme and the admin SPA. Viewports: **1440×900** and **390×844**. Files live in [`../baseline/`](../baseline/) as `{name}-{width}.png`.

This audit reports what the current UI does. It does not pick a palette, a typeface, or a density. Those are D1–D9 in [VISUAL_REFRESH.md](VISUAL_REFRESH.md).

## Screenshots

| File prefix | Route | 1440 | 390 |
| --- | --- | --- | --- |
| `storefront-home` | `/` | yes | yes |
| `storefront-category` | `/categories/electronics` | yes | yes |
| `storefront-pdp` | `/products/wireless-mouse` | yes | yes |
| `storefront-cart` | `/cart` | yes | yes |
| `storefront-checkout-address` | `/checkout/address` | yes | yes |
| `storefront-checkout-shipping` | `/checkout/shipping` | yes | yes |
| `storefront-checkout-payment` | `/checkout/payment` | yes | yes |
| `storefront-checkout-confirm` | `/checkout/confirm` | yes | yes |
| `storefront-account-login` | `/account/login` | yes | yes |
| `storefront-account-register` | `/account/register` | yes | yes |
| `storefront-account-orders` | `/account/orders` | yes | yes |
| `storefront-account-profile` | `/account/profile` | yes | yes |
| `storefront-account-addresses` | `/account/addresses` | yes | yes |
| `storefront-account-preferences` | `/account/preferences` | yes | yes |
| `admin-dashboard` | `/admin/dashboard` | yes | yes |
| `admin-orders` | `/admin/orders` | yes | yes |
| `admin-order-detail` | `/admin/orders/{id}` | yes | yes |
| `admin-product-edit` | `/admin/products/{id}` | yes | yes |
| `admin-settings` | `/admin/settings` | yes | yes |
| `admin-media` | `/admin/media` | yes | yes |

`/checkout/confirm` is the post-place “Order Placed” page. The stepper’s Confirm step is that screen.

## How to read severity

| Severity | Meaning |
| --- | --- |
| high | The primary task is hidden, a destructive action looks primary, or a viewport makes the page unusable. |
| medium | Hierarchy, density, or consistency is weak. The page still works. |
| low | Polish. Safe to fold into the owning page PR. |

## Findings

| Surface | Route | Issue | Severity | Owning PR |
| --- | --- | --- | --- | --- |
| Admin | all `/admin/*` | Pico v2 is loaded from `cdn.jsdelivr.net` in `admin/dist/index.html`. The admin look is the stock Pico theme plus local overrides. | high | PR-1310 |
| Admin | all `/admin/*` | No admin token layer. `admin.css` (~586 lines) carries 40 hex literals beside Pico’s own variables. | medium | PR-1310 |
| Admin | all `/admin/*` at 390 | The sidebar stays open and takes roughly half the width. The header store/language/currency controls wrap and clip. The dashboard title breaks mid-word (“Dashboa / rd”). Orders and the dashboard table show the ID column and clip the rest. Settings copy collides with the sidebar. | high | PR-1311 |
| Admin | `/admin/orders`, `/admin/dashboard` | Row identity is the full UUID. Order status is a yellow “Pending” chip; payment status on the same row is plain lowercase “pending”. The date wraps to two lines. Customer is often blank. | medium | PR-1312 |
| Admin | `/admin/orders/{id}` | Update, Mark shipped, and Cancel shipment are the same full-width primary button. Cancel is permanent and looks like the main action. | high | PR-1313 |
| Admin | `/admin/products/{id}`, `/admin/settings` | Product edit is one long form with a repeated full-width “Save Product”. Settings is three equal columns (Store, Email, Media) with a “Global” badge on individual fields and three separate save buttons. The scope explanation is a dense banner paragraph. | medium | PR-1313 |
| Admin | `/admin/dashboard` | Four stat cards have equal weight (Orders Today 0, Revenue 0.00, Total Products 3, Low Stock 0). Recent orders repeat the raw-id table. | medium | PR-1314 |
| Admin | `/admin/media` | Empty library is a small dashed drop zone and the line “No media uploaded yet.” At 390 the drop zone sits in the sliver beside the open sidebar. | low | PR-1314 |
| Admin | all `/admin/*` | No dark scheme in the captured UI (`data-theme="light"` only). Focus treatment is Pico’s default. Primary button computed style is white on `rgb(1, 114, 173)` (5.23:1, passes WCAG 2.2 AA for normal text). Body text `rgb(55, 60, 68)` on white is 11.10:1. | medium | PR-1315 |
| Storefront | `themes/default/static/css/style.css` | Display type repeats `"Iowan Old Style", "Palatino Linotype", serif` five times. Body is `"Avenir Next", "Segoe UI", sans-serif`. Mono is `"SFMono-Regular", Consolas, monospace`. None of these faces are loaded by the theme. | medium | PR-1320 |
| Storefront | `style.css` | Outside `:root`, 21 hex uses (6 unique: `#fff` ×14, `#d7b39e` ×2, `#f4e6db` ×2, `#fbf7f2`, `#234b2d`, `#912f2f`) and 20 `rgb()` / `rgba()` calls. Spacing is 52 `px` values and 145 `rem` values across ~1110 lines. | medium | PR-1320 |
| Storefront | accent text on page background | `--accent #b5542f` on `--bg #f6f0e8` is **4.34:1**. That fails WCAG 2.2 AA for normal text (4.5:1) and passes large text (3:1). Eyebrow labels (CHECKOUT, CATEGORY, BASKET) use this pair. White on accent is 4.91:1 (passes AA). White on `--accent-deep #8f3416` is 7.86:1. Text `#1e1b18` on background is 15.14:1. Muted `#645b52` on background is 5.87:1 and on `--panel-strong #fffaf2` is 6.39:1. | medium | PR-1320 |
| Storefront | every page header | The cart summary panel is visible at rest, next to the Cart button, including “Your cart is empty.” At 390 it sits above search and pushes the page title below a tall stack: account, cart button, cart panel, search, then two pill rows. Signed-in pages add a second account card (name, Profile, Orders, Security, Log out) plus the Account button. | high | PR-1321 |
| Storefront | header nav | Home / Products / Account and Clothing / Electronics are the same pill style, so pages and categories read as one list. The footer repeats Home, Categories, Account under the store name and “© 2026”. | medium | PR-1321 |
| Storefront | `/` | The home page is implementer proof copy: “BASE STOREFRONT THEME”, “What shipped in PR-224”, “Bundled CSS pipeline”. A shopper landing here does not see products. | high | PR-1322 |
| Storefront | `/categories/electronics` | The response is an empty catalog (“Showing 0 product(s)”). Grid / List and four sort pills still render above the empty card. At 390 each control is its own full-width pill. The empty copy itself is clear. | medium | PR-1322 |
| Storefront | `/products/wireless-mouse` | The buy card leads with a tinted block that repeats the product name. There is no photo. HTML has no `.product-detail-card__price` (`product.html` prints it only when `CartForm.PriceText` is set). Meta chips show slug, store, currency, country, and “Composition blocks 1”. “Back to home” is a primary button beside “Add to cart”. | high | PR-1323 |
| Storefront | `/checkout/*` | At 390 the four stepper pills stack full width before the form. Shipping shows the code `FLAT_RATE` under the label. Payment copy talks about server rendering and client-side orchestration. Confirm shows the full order UUID, and the line title is the variant name “Black” with the SKU underneath. After place, the header still shows the same cart. | medium | PR-1324 |
| Storefront | `/account/*` | Signed-in pages keep the header Account button and add a six-pill section nav (Orders, Returns, Profile, Addresses, Preferences, Security). At 390 those pills become a stack of full-width buttons above a short form or an empty line. | medium | PR-1325 |
| Storefront | `style.css` focus | Visible `:focus` rules are `.skip-link:focus` and `.search-suggest-list a:focus`. Buttons, fields, and nav pills have no dedicated focus ring in the theme CSS. | high | PR-1326 |

## Admin class inventory

Counts are from `internal/interfaces/http/admin/dist/admin.js` at the baseline commit. “Class token” is a token inside a static `class="..."`. Concatenated markup is counted separately.

| Name | Static class token | Notes |
| --- | --- | --- |
| `settings-scope-note` | 61 | Scope explanation under settings fields. |
| `stat-card` | 12 | Dashboard figures. Wrapper `stats-cards` appears 3 times. |
| `chip` | 7 | Row actions (reindex, job actions), separate from `badge`. |
| `badge` | 23 | Plus 26 script concatenations of `badge badge-` for status. |
| `admin-form-hint` | 19 | Field help. A separate `hint` token appears 9 times. |
| `settings-scope-badge` | 9 | Global / store / translatable markers. |
| `settings-scope-banner` | 8 | Page-level scope paragraph. |
| `settings-grid` | 9 | Multi-column settings layout. |
| inline `style="` | 52 attributes | One-off layout and color in the render strings. |

110 distinct static `class="..."` strings. The same idea (status, hint, scope) is spelled more than one way.

## Storefront literal inventory

`:root` in `themes/default/static/css/style.css` defines `--bg #f6f0e8`, `--panel`, `--panel-strong #fffaf2`, `--text #1e1b18`, `--muted #645b52`, `--border`, `--accent #b5542f`, `--accent-deep #8f3416`, `--accent-soft #f1d2bc`, and three radii (24px, 16px, 999px).

The inventories in the findings table are the rest of the file: font stacks, hex outside `:root`, `rgb()` / `rgba()`, `px`, and `rem`.

## Capture notes

These are conditions of the screenshots. They are product or fixture facts, and this PR leaves them alone.

- Storefront was enabled for the capture (`SHOPANDA_FRONTEND_ENABLED=true`). The example config leaves it off.
- The seeded catalog is PLN. The built-in flat-rate provider prices in USD, so shipping returned “No shipping rates are available” until the throwaway database had `prices.currency` and `stores.currency` set to USD. The shipping and payment shots depend on that.
- Guest checkout placed the confirm-page orders. The signed-in account (`account-1440@example.com` / `account-390@example.com`) is a different customer, so “You have not placed any orders yet.” matches that account.
- Account pages after login required `customers.email_verified_at` on the throwaway row. With it null, `/account/orders` redirects to login.
- `/categories/electronics` rendered zero products while `/products/wireless-mouse` returned the seeded mouse. The category shots are the empty state the server sent.
- The default in-process rate limit (10 tokens/s, burst 20) answered 429 for `/admin/admin.js` after the storefront walk, so the login form never mounted. The admin shots were taken after the throwaway server was restarted with a higher local limit. That limit is a capture setting.

## What later PRs close

| PR | Closes |
| --- | --- |
| PR-1301 | Direction (D1–D9). This file does not choose. |
| PR-1310 | Vendored Pico, admin tokens, drop the hex fallbacks. |
| PR-1311 | Shell, sidebar collapse, header context switcher, 390 layout. |
| PR-1312 | Table density, order identity, one status treatment. |
| PR-1313 | Form sections, scope notes, save actions, destructive buttons. |
| PR-1314 | Dashboard hierarchy, empty and loading states. |
| PR-1315 | Admin focus, contrast pass, admin dark scheme. D7 also chose a storefront dark scheme, owned by PR-1326. |
| PR-1320 | Storefront tokens, loaded fonts, literal colors, accent contrast. |
| PR-1321 | Header cart panel, nav vs categories, footer. |
| PR-1322 | Home content, listing toolbar on an empty result. |
| PR-1323 | PDP media, price, meta chips, primary action. |
| PR-1324 | Checkout stepper, rate/payment presentation, confirm line title. |
| PR-1325 | Account header and section nav, especially at 390. |
| PR-1326 | Storefront focus rings, then a responsive pass on the pages above. |
| PR-1330 | After screenshots against this baseline. Mark each row fixed or deferred. |

## Closeout (PR-1330)

After shots: [`../after/1330/`](../after/1330/), same `{name}-{width}.png` names as the baseline, captured 5 Dec 2026 from a local build of `dev` plus the open Phase 16 stacks (admin PR-1316–1319, storefront PR-1329–1332 and PR-1326, PR-1304). Capture conditions that differ from the baseline: shipping in PLN works without a USD workaround (PR-1303); the default rate limit stayed on (PR-1304); seed products were assigned to Clothing and Electronics in the local database so category pages are not empty; guest checkout and a newly registered, verified customer for the account pages.

| # | Surface | Finding (short) | Status | Fixed by |
| --- | --- | --- | --- | --- |
| 1 | Admin | Pico from a CDN | fixed | PR-1310 |
| 2 | Admin | No token layer, 40 hex literals | fixed | PR-1310 |
| 3 | Admin 390 | Sidebar open, header clipped, title broken | fixed | PR-1311, PR-1317 |
| 4 | Admin lists | Full UUIDs, two status styles, wrapped dates, blank customer | fixed | PR-1312, PR-1318 (short refs, Guest, local dates) |
| 5 | Order detail | Destructive cancel looks primary | fixed | PR-1313, PR-1319 (two columns, grouped panels) |
| 6 | Product edit, settings | One long form, Global badges, dense scope banner | partly | PR-1313, PR-1316 (compact controls, Global chip hidden). Product edit is still one long form: deferred |
| 7 | Dashboard | Stats with no hierarchy | fixed | PR-1314, PR-1319 (even tiles, accent on the primary pair) |
| 8 | Media | Small empty state | partly | PR-1316 fixed the unreadable file-picker label; the empty state is unchanged: deferred |
| 9 | Admin | No dark scheme, Pico default focus | fixed | PR-1315 |
| 10 | Storefront | Font stacks not loaded | fixed | PR-1320 |
| 11 | Storefront | Literal colors and spacing | fixed | PR-1320 |
| 12 | Storefront | Accent contrast 4.34:1 | fixed | PR-1320 (S3 ink) |
| 13 | Header | Cart panel always open, tall phone header | fixed | PR-1321, PR-1329 |
| 14 | Header nav | Pages and categories look alike | fixed | PR-1321, PR-1329 (Categories menu) |
| 15 | Home | Implementer copy, no products | partly | PR-1322, PR-1331. Products on the home page need a backend query: deferred |
| 16 | Category | Toolbar on an empty result | fixed | PR-1322, PR-1331 |
| 17 | PDP | Name tile, missing price, meta chips | fixed | PR-1323, PR-1327, PR-1332 |
| 18 | Checkout | Stacked steps, method code, implementer copy | fixed | PR-1324, PR-1332 |
| 19 | Account | Pill nav stack at 390 | fixed | PR-1325 |
| 20 | Storefront | No focus rings | fixed | PR-1320, PR-1326 |

The second pass ([REDESIGN_AUDIT.md](REDESIGN_AUDIT.md)) is closed the same way: A1–A10 fixed by PR-1316–1319, except A6’s guest email (the list API has no email); S1–S10 fixed by PR-1329, PR-1331, PR-1332, PR-1326, except one Apply for all filters and cart thumbnails; S11 stays D14 (placeholder, no demo photos).
