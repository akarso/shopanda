# Phase 21 — Roadmap

All PRs target `dev`. Branch `pr-21-<num>-<slug>`. One gap per PR. A PR that changes behaviour ships a test that fails before the change.

Gaps are numbered FU01–FU30. "Source" is the PR spec that recorded the gap. Gaps a later PR closed are left out. Rows with "Evidence" were checked in the code at `dev` `7e4cbf03`; the rest come from the spec and are re-checked when their PR starts.

## Open questions

Asked before the PR that needs the answer starts.

| ID | Question | Needed by |
| --- | --- | --- |
| Q1 | How long may a plugin payment stay pending before its order fails and its stock returns? Same 24 h as the payment window of Phase 19 D1, or a setting per method? **Answered:** the same 24 h for every method. | PR-2102 |
| Q2 | Which time zone do promotion rules use: one shop setting (default `Europe/Warsaw`) or one per store? **Answered:** one shop setting, default `Europe/Warsaw`. | PR-2105 |
| Q3 | Deleting a media file used in a product gallery: refuse with the list of products, or remove it from the galleries? **Answered:** refuse with the list of products. | PR-2124 |
| Q4 | When a product's attribute group is changed (PR-2157), what happens to values of attributes the new group does not have: keep them hidden (they come back if the group is changed back, and stay in CSV and the API), or clear them on save? **Answered:** keep them hidden. Switching back to a group shows the values set before. | PR-2157 |
| Q5 | Once a product has chosen an attribute group (PR-2157), which groups does its form show? **Answered:** the groups on every product plus the chosen one. A group gets an **On every product** tick (Basic, EPR, GPSR and WEEE stay on every product); the dropdown picks one of the other groups. No group chosen shows every group. | PR-2157 |

## Track A — Money and orders (first)

| PR | Gap | Source | What goes wrong today | Status |
| --- | --- | --- | --- | --- |
| PR-2101 | FU01 | PR-1981 | A cart promotion limited to chosen lines computes its discount from those lines, but the discount split spreads it over every line for the VAT base. With mixed VAT rates the tax is wrong. Evidence: `CartDiscountSplitStep` splits by value over all lines. | [done](prs/PR-2101.md) |
| PR-2102 | FU02 | PR-2009 | A plugin payment whose provider never calls back stays pending for ever; its order and stock stay held. No job expires it. | [done](prs/PR-2102.md) |
| PR-2103 | FU03 | PR-2009 | Staff cannot settle or fail a pending payment by hand. Payments of a plugin method that was renamed or removed can never be settled. | [done](prs/PR-2103.md) |
| PR-2104 | FU04 | PR-1929, Phase 19 D10 | The admin full refund outside returns sends the whole amount to the card; store credit used on the order is not given back. | [done](prs/PR-2104.md) |
| PR-2105 | FU05 | PR-1981 | Promotion rule conditions on date, weekday and time of day use UTC. A rule "from midnight" starts at 01:00 Polish time in winter. Evidence: `rc.Now.UTC()` in `builtin_conditions.go`; no shop time zone setting exists. | [done](prs/PR-2105.md) |
| PR-2106 | FU06 | Phase 20 PLAN.md | Manual payment instructions (bank transfer details) are shown on the payment step and the confirmation page, not in the order email. | [done](prs/PR-2106.md) |

## Track B — Admin lists and hints

| PR | Gap | Source | What goes wrong today | Status |
| --- | --- | --- | --- | --- |
| PR-2110 | FU07 | PR-1997 | Admin users lists the first 50 customers filtered to admin roles; in a shop with more customers some admins are not shown. Evidence: `admin.js` asks `/admin/customers?offset=0&limit=50`. | [done](prs/PR-2110.md) |
| PR-2111 | FU08 | PR-1985 | Bulk attribute edit selects only the 20 rows on the first page of the product list. | [done](prs/PR-2111.md) |
| PR-2112 | FU09 | PR-1981b, PR-1980 | Product pickers load products into the browser: the promotion rule editor the first 100, upsell and cross-sell search the newest 1000. No server-side search. | [done](prs/PR-2112.md) — search API and upsell/cross-sell |
| PR-2112b | FU09 | PR-1981b | Promotion rule editor still offers only the first 100 products as product condition values. Uses the PR-2112 search. | [done](prs/PR-2112b.md) |
| PR-2113 | FU10 | PR-1974 | The image picker lists the first 100 media files; no paging or search. | [done](prs/PR-2113.md) |
| PR-2114 | FU11 | PR-1984 | No admin list or CSV export of back-in-stock sign-ups (also needed for a GDPR request). | [done](prs/PR-2114.md) |
| PR-2115 | FU12 | PR-1992 | No "weight missing" filter or column on the product list. | [done](prs/PR-2115.md) |
| PR-2116 | FU13 | PR-2010 | Free shipping with no minimum and no country limit is free for everyone; the admin gives no warning. | [done](prs/PR-2116.md) |
| PR-2117 | FU14 | PR-2011 | The rate tier table shows raw kg from the API (`1.25`), not in the admin's number format. | [done](prs/PR-2117.md) |

## Track C — Storefront and email

| PR | Gap | Source | What goes wrong today | Status |
| --- | --- | --- | --- | --- |
| PR-2120 | FU15 | PR-1977 | Saving the header menu does not purge cached pages; with the full-page cache on, shoppers see the old menu until the cache expires. Evidence: `MenuSaveTag` returns a tag for `footer` only. | [done](prs/PR-2120.md) |
| PR-2121 | FU16 | PR-1998 | Error messages on account pages (sign-in, register, addresses, returns) are English, lower-case server texts, in a Polish shop. | [done](prs/PR-2121.md) |
| PR-2122 | FU17 | PR-1977 | On a touch tablet wider than 640 px a tap on a menu parent opens the link; the submenu never opens. | [done](prs/PR-2122.md) |
| PR-2123 | FU18 | PR-1977 | A subcategory shown by the menu's category tree and also added by hand under the same item appears twice. | [done](prs/PR-2123.md) |
| PR-2124 | FU19 | PR-1990 | Deleting a media file used in a product gallery is allowed; the product page then shows a broken image (Q3). | [done](prs/PR-2124.md) |
| PR-2125 | FU20 | PR-1984 | Back-in-stock emails always use the default store's language and branding, not the store the shopper signed up in. | [done](prs/PR-2125.md) |

## Track D — CSV import and export

| PR | Gap | Source | What goes wrong today | Status |
| --- | --- | --- | --- | --- |
| PR-2130 | FU21 | PR-1992 | Product CSV has no weight columns. An unknown `weight_kg` column would today become an attribute. | [done](prs/PR-2130.md) |
| PR-2131 | FU22 | PR-1990 | Product CSV does not carry gallery images. | [done](prs/PR-2131.md) |
| PR-2132 | FU23 | PR-1980 | Product CSV does not carry related products, upsells or cross-sells. | [done](prs/PR-2132.md) |
| PR-2133 | FU24 | PR-1993 | Attribute CSV does not carry the group's Hidden flag; an attribute import resets it to shown. | [done](prs/PR-2133.md) |

## Track E — Checks against real services (no code)

Phase 19 and 20 code that talks to an outside service was tested with fakes only. PR-2140 is a run log: each check, how it was run, and the result. A failure becomes its own fix PR. The Stripe checks (FU25) need a Stripe test account and webhook forwarding, so they are PR-2140b; PR-2140 ran FU26–FU28 against local containers.

| PR | Gap | Source | Check | Status |
| --- | --- | --- | --- | --- |
| PR-2140b | FU25 | PR-1917, PR-1921, PR-1922, PR-1926, PR-1929 | Stripe test mode on staging: card payment, 3-D Secure return, webhook, late payment, return refund split between card and store credit, refund retry. | planned |
| PR-2140 | FU26 | PR-1955, PR-1983 | Meilisearch: full reindex; price, in-stock and hidden zero-stock filters. | [done](prs/PR-2140.md); "In stock only" failed with the full-page cache on (both engines), fixed in [PR-2141](prs/PR-2141.md) |
| PR-2140 | FU27 | PR-1984 | SMTP: back-in-stock confirm, notify and unsubscribe emails delivered and their links working. | [done](prs/PR-2140.md) |
| PR-2140 | FU28 | PR-1983, PR-1977 | Full-page cache on: purges after stock, product and menu changes. | [done](prs/PR-2140.md) |
| PR-2141 | — | PR-1983b, PR-2140 | With the full-page cache on, the cache drops `in_stock` from the request, so "In stock only" does nothing and a shop default of on cannot be turned off. Add it to the listing query allowlist. | [done](prs/PR-2141.md) |

Kafka, RabbitMQ and SQS (PR-1941–PR-1943) are checked only by a shop that uses them.

## Track F — Database cleanup

| PR | Gap | Source | Change | Status |
| --- | --- | --- | --- | --- |
| PR-2145 | FU29 | PR-1992 | Drop `variants.weight` (kg), kept for rolling deploys; weight lives in grams. | [done](prs/PR-2145.md) |
| PR-2146 | FU30 | PR-2010, PR-2011 | Drop `free_shipping_threshold` on shipping zones and the kg tier columns; free shipping is its own method and tiers are in grams. | [done](prs/PR-2146.md) |

Track F runs after a promote to `main` has shipped the code that stopped reading those columns.

## Track G — Merchant pain points (2026-12-18)

Reported by the shop owner on the live shop. No gap number; each PR fixes one report.

| PR | Report | Change | Status |
| --- | --- | --- | --- |
| PR-2150 | With Show tax rate and Show tax amount on, the product page reads "zawiera 23% VAT VAT 35,34 zł". | One phrase, "zawiera 23% VAT (35,34 zł)"; the amount alone stays "VAT 35,34 zł". | [done](prs/PR-2150.md) |
| PR-2151 | Orders has the full pager (numbered pages, First, Last, Per page), but everything sits in one cluster in the middle, with "No orders" among the buttons. | Shared pager (PR-1918h) laid out in three zones: Per page on the left, the row range in the middle, the page buttons on the right; it wraps on narrow screens. An empty list shows no pager (the table already says there is nothing). Every list on the shared pager gets it. | [done](prs/PR-2151.md) |
| PR-2151b | Products and a few other lists page with Previous/Next only. | The shared pager, with Per page, on Products, Customers, Bulk prices, Inventory and the product and media pickers. | [done](prs/PR-2151b.md) |
| PR-2152 | Grids offer 20, 50 or 100 rows per page. | Add 200 to the page size choice; admin list endpoints accept a limit up to 200. | [done](prs/PR-2152.md) |
| PR-2153 | Content → Navigation, menu edit page: the hint paragraph in the Menu structure column has no space below it; other hints across admin have the same gap. | Cause: `.admin-form-hint` and `.hint` set `margin: 0`, and PR-1906e gave the gap back to `settings-scope-note` paragraphs only. One rule for every hint paragraph, whatever its hint class: a bottom margin, none when it is the last child; hints in table cells and the grid-form exceptions keep 0. | [done](prs/PR-2153.md) |
| PR-2154 | The "Categories" link in a menu cannot show the category tree, and a category item can mix its generated subcategories with ones added by hand. | A **Show category tree** checkbox on the Categories link (all categories as a tree under it) as well as on category items. A link shows either the generated tree or the items nested by hand, never both: with nested items the checkbox is disabled, and with it on nothing can be nested. Under a Categories link or a category item, only categories can be nested by hand; anything else is refused with an error message (in the editor and on save). Menus saved before with both keep the PR-2123 merge on the storefront until they are saved again (owner's choice). | [done](prs/PR-2154.md) |
| PR-2155 | Admin forms put every input and dropdown at full page width, one after another, on the product page and elsewhere. | One shared form layout in the admin CSS: fields flow in a grid (columns with a minimum and maximum width that scale between them), and each input is capped by kind (short codes, numbers and prices narrow; names and URLs about 40 characters; long text about 75). Applied to every form on the product page; the other admin forms follow in PR-2155b. | [done](prs/PR-2155.md) |
| PR-2155b | The settings screens and the other admin forms (attribute, category, page, block, promotion, coupon editors and the like) still put fields at full width or in the older fixed two columns. | Move them onto `.admin-form` (PR-2155) screen by screen, with a field and its hint in one `.admin-field`; drop the old two-column selector list once it is empty. Titled panels with an inline `margin-top: 2rem` (customer, page, category products) take `.admin-section` (PR-2156). | [done](prs/PR-2155b.md) |
| PR-2155c | The remaining admin forms still put fields at full width: order status and shipments, shipping zones and rates, customer and customer group, store credit, stores, webhooks, extension fields, the account, cache, search reindex, site identity, tax rules, vouchers and assignments. | Split from PR-2155b to keep each review short. Same steps: `.admin-form`, `.admin-field` for a field and its hint, `.admin-form-actions` for the Save row. | [done](prs/PR-2155c.md) |
| PR-2156 | The product form's order looks random. | Sections with headings and separators: Basics (type, SKU, name, status, the default attributes), Attributes (group and its attributes), Price and tax, Weight and shipping, Variants, Stock rules, Categories, Media, type sections (bundle, grouped, linked), Extensions, Reviews. Fields move; none change. Uses the PR-2155 layout. Built as General (not "Basics", beside the Basic group), Attributes, Price and tax, Shipping, Media inside the form (Media is saved by Save Product), then Variants, Stock rules, Categories, the type sections, Extensions, Reviews. | [done](prs/PR-2156.md) |
| PR-2157 | A product cannot be given its attribute group; every product shows the attributes of every group. | Each product stores its attribute group (database change). A group is on every product (default) or one a product chooses ("On every product" unticked, Q5). An **Attribute group** section after General has the dropdown and shows only the chosen group; the groups on every product stay under Attributes. No group chosen shows every group, as before. Values of hidden groups are kept and come back (Q4). The admin API carries `attribute_group`. | [done](prs/PR-2157.md) |
| PR-2157b | The attribute group can only be set one product at a time, on its form. | **Update attributes** sets the attribute group on the selected products; product CSV gets an `attribute_group` column (create-only like `tax_class`) and attribute CSV a `group_per_product` column (a file without it keeps each group's choice). | done |
| PR-2158 | Product page, Upsells and Cross-sells: the "Add a product" search types backwards ("dupa" becomes "apud"). | Typing and search answers redraw only the results, so the search box keeps its text, cursor and focus. | [done](prs/PR-2158.md) |
| PR-2159 | Arrow buttons look different from screen to screen: text arrows under Upsells, Cross-sells and product documents, icons in the category tree. On Catalog → Categories the row buttons are not square and touch each other. | One icon button for the whole admin: an icon from the admin sprite (`icons.svg`), square, two sizes, colour only from the button kind (plain, primary, danger), a gap between neighbours. Reorder buttons on related products, product documents, attribute options and the category and menu trees use it. Arrows inside link text ("Open … →") stay text. The size follows the control height (36px, 28px in tables): the row buttons were 28 wide and 36 tall because the text button min-height beat the icon button rule. | [done](prs/PR-2159.md) |
| PR-2159b | The sort direction mark in grid headers is a text arrow (" ↑" / " ↓"), unlike the icon buttons. | The same sprite arrows (`ShopandaAdminIcons.svg`, hidden from screen readers; `aria-sort` already names the direction) in the sort header of every admin grid (about 19 grid modules). Split from PR-2159 to keep that PR small. | [done](prs/PR-2159b.md) |

## Track H — Open core and paid modules (2026-12-19)

Review of the free (GPL) / paid (B2B) split. No gap number; each PR fixes one finding.

| PR | Finding | Change | Status |
| --- | --- | --- | --- |
| PR-2160 | Core still has `internal/domain/customergroup` (`Group`, `GroupPrice` and their repository ports). Since PR-1552 the b2b plugin keeps its own copies in `plugins/b2b/groups` and `plugins/b2b/pricing`; only the core package's own tests use it. B2B code in the GPL tree blurs the line `docs/COMMERCIAL.md` draws. | Delete the core package. Its tests move to the plugin, which had none for `NewGroup`, `Group.Update` or `NewGroupPrice`. | [done](prs/PR-2160.md) |
| PR-2161 | `docs/COMMERCIAL.md` sells one paid bundle named B2B, and so has nowhere for paid features that are not B2B (subscriptions, loyalty, a warehouse system). It also puts every customer group feature behind B2B, though small shops want simple segments too, and the README calls quotes shipped when they are planned. | Draft: free core plus separately licensed modules (B2B, Subscriptions, Loyalty, WMS, Connectors), the core ports each module needs first, and the open questions on licensing. Product doc only; no code. | planned |

## Track I — Repo checks (2026-12-21)

| PR | Finding | Change | Status |
| --- | --- | --- | --- |
| PR-2162 | `bash scripts/ci/unit.sh` fails on `dev` at its gofmt step: 25 tracked Go files are not gofmt-formatted (the promote of 2026-12-20 found it). The step also lists untracked trees such as `.claude/worktrees/`, and with gofmt failing first nobody saw that `seed/scripts-ci/integration.sh` had drifted from `scripts/ci`. | `gofmt -w` on the 25 files (layout only); the gofmt step reads tracked files only (`git ls-files`, `gofmt -l .` outside git); seed copy re-synced. | [done](prs/PR-2162.md) |

## Deferred (not planned)

| Gap | Source | Why not now |
| --- | --- | --- |
| F39 | Phase 19 D3 | An admin without TOTP cannot log in while `security.admin_mfa_required` is on. Needs forced enrollment and an enrollment screen: a feature. Workaround in RUNBOOK. |
| F40 | Phase 19 D16 | Kafka and RabbitMQ lose the attempt count when a worker dies mid-job. Needs quorum queues or a Kafka design. |
| — | Phase 20 PLAN.md | Store pickup with addresses; secrets stored encrypted in the database. |
| — | Phase 19 PR-1918b | Customer groups (b2b plugin) keep loading the first 100 groups with a filter in the browser, not the grid standard. Few groups per shop; the plugin can adopt the grid module when one shop has more. |

## Known and accepted

Recorded so they are not found again. No PR unless something changes.

- Login code tries are counted per process, so N replicas allow N × 5 tries; a pending login token is reusable for its 5 minutes (PR-1932).
- A guessed order id tells whether the order exists (404 vs 422), not its status (PR-1999).
- Checkout does not run the cart hook `cart.recalculate.before`; no plugin in the repo uses it (PR-1911).
- Two returns of one order refunded at the same moment can be off by one minor unit between card and store credit (PR-1929).
- Returns filed on guest orders before PR-1933 are visible to admin only (PR-1933).
- Images uploaded before PR-1991 get responsive sizes only after a new upload (PR-1991).
- Inclusive tax mode (plugin only) keeps the F04 note (PR-1917, PR-1926).
- The storefront shows every amount with 2 decimals (JPY, KWD) (PR-1988).

## Order

1. PR-2100 (this plan).
2. Track A. PR-2101 and PR-2104 do not depend on any question. PR-2102 waits for Q1, PR-2105 for Q2. PR-2103 after PR-2102.
3. Track E alongside Track A: it needs staging, not code.
4. Tracks B, C and D in any order; each PR is independent. PR-2124 waits for Q3.
5. Track F after the next promote to `main`.
6. Track G in order: PR-2150, PR-2151, PR-2151b, then PR-2152 (it adds the size to the pager PR-2151b puts on every list). PR-2153 and PR-2154 are independent of them and of each other. PR-2155 (shared form layout, done), then PR-2156 (product form sections, done), then PR-2157 (attribute group per product, done), then PR-2157b (attribute group in bulk edit and CSV, done); PR-2155b (settings screens and editors, done), then PR-2155c (the remaining forms, done). PR-2159 (icon buttons) is independent; PR-2159b (sort marks) follows it (both done).
7. Track H: PR-2160 (done), then PR-2161, stacked on it.
8. Track I: PR-2162 (done), independent of the others.
