# Theme Author Guide — Slots & Inheritance

How to customize the Shopanda storefront theme while keeping **plugin injection points** intact.

Audience: theme authors, integrators  
Status: guide (Track F, PR-711–715)

Related:

- [Plugin Authoring Guide](../../PLUGINS.md) — slot registration from the plugin side
- [Extension API (Stable v0)](EXTENSION_API.md) — anchor constants in `pkg/extapi`
- [Multi-Plugin Composition](PLUGIN_COMPOSITION.md) — combining multiple plugin renderers
- Reference plugin: [plugins/slotsdemo](../../plugins/slotsdemo/README.md)

SSR theme architecture notes from the original v0 dump live on the `dev` branch under `docs/phase-1-core/specs/THEME_SYSTEM.md` (not on `main`).

---

## Core rule

**Themes own structure; plugins inject.**

Plugins register HTML renderers against **named anchors** declared in your templates. If you remove or rename an anchor, plugin output is silently skipped — there is no auto-injection or layout merge tree (no Magento `layout.xml`).

When you customize markup:

- preserve standard anchor names, or document replacements for plugin authors
- keep `{{slot_container}}` / `{{slot}}` markers in the same logical region (header, PDP info column, cart summary, etc.)
- put global CSS/JS in the **plugin asset manifest**, not slot renderers

---

## Theme layout

Appearance activates a child of `frontend.themes_dir` (default `themes`) for a store. Each store renders its own active theme, templates and `/static/` files, chosen by the store the host resolves (PR-2220). A store without an activation uses the default store's theme. `frontend.theme_path` (default `themes/default`) is the fallback when the default store has no activation.

Create a child theme without copying templates:

```bash
./shopanda theme:init my-store
# writes next to frontend.theme_path, or ./themes/<name> when theme_path is unset
# name must match [a-z0-9][a-z0-9_-]*
```

`theme:init` writes next to `frontend.theme_path` and does not read `frontend.themes_dir`. It creates the directory and does not activate it. If that directory is not a child of the catalog root, move it there and keep `parent` pointed at the real default theme, then activate it for a store. `../default` names a sibling of the theme directory. After an activation, changing `theme_path` does not change the live engine.

Or copy [`themes/_starter`](../../themes/_starter).

```text
themes/my-store/
  theme.yaml
  templates/
    layout.html          # page shell (required)
    _header.html         # layout partial (optional)
    _nav.html
    _footer.html
    product.html         # page templates
    cart.html
    ...
  static/
    css/
    js/
```

### `theme.yaml`

Minimum metadata:

```yaml
name: my-store
version: "0.1.0"
```

Optional **parent** for inheritance (see below):

```yaml
name: my-store
version: "0.1.0"
parent: ../default
```

Storefront URLs and nav items can also live under `storefront:` — see `themes/default/theme.yaml`.

### Account page messages (PR-2121)

> **Superseded by `i18n/<lang>.yaml` (PR-2235).** `storefront.messages` keeps working, but only in the store's primary language: it has no language of its own. For other languages, and for new themes, put the wording in the theme's [language files](#theme-language-files-i18nlangyaml-pr-2235).

Errors on account pages (sign-in, register, profile, password, email change, addresses, preferences, order claim, return request) come from the server in English. Without a theme entry they are shown as a sentence: `password must be at least 8 characters` → “Password must be at least 8 characters.” To show the shop's own wording, map the text under `storefront.messages`:

```yaml
storefront:
  messages:
    "password must be at least 8 characters": "Hasło musi mieć co najmniej 8 znaków."
    "Sorry, something went wrong. Please try again later.": "Coś poszło nie tak. Spróbuj ponownie później."
```

| Rule | Behavior |
| --- | --- |
| Key | The English text as shown or as the server writes it; case, surrounding spaces and a final full stop are ignored |
| Value | Shown as written; an empty value is ignored |
| Missing entry | English sentence |
| Text with a value inside (an id, a number from input) | Matches only that exact text |
| Inheritance | Only the active theme's `theme.yaml`; a child theme does not inherit its parent's `messages` |
| Language | Only when the request is in the store's primary language (PR-2235); other languages read the packs |
| Scope | Every storefront text that comes from Go: server errors, flashes, labels, checkout notices (PR-2235) |

### Theme language files: `i18n/<lang>.yaml` (PR-2235)

A theme may ship language packs in its own `i18n/` directory, in the [pack format](LANGUAGE_PACKS.md#file-format):

```text
themes/my-shop/
  theme.yaml
  i18n/
    pl.yaml      # language: pl
```

| Rule | Behavior |
| --- | --- |
| Covers | `t` / `tn` in the theme's templates and every storefront text from Go |
| Precedence | Above installed and core packs, below `storefront.messages` in the primary language |
| Inheritance | A child theme's files win over its parent's, message by message |
| Errors | An invalid file fails the theme load (startup or activation), naming the file |
| Reload | Read when the theme is loaded (startup or activation) |

### Translated text: `t` and `tn` (PR-2232)

Write visible text through `t`, and text with a count through `tn`. The first argument is the English text (the msgid); it is shown when no language pack has a translation.

```html
<button>{{ t "Add to cart" }}</button>
<p>{{ t "Hello, {name}" "name" .Customer.FirstName }}</p>
<span>{{ tn "{count} item" .Cart.ItemCount }}</span>
```

| Rule | Behavior |
| --- | --- |
| Language | The request language (the store's languages, PR-2230) |
| Placeholders | `t` takes name, value pairs after the msgid; `tn` fills `{count}` itself and takes more pairs after the count. An unknown `{name}` stays as written |
| Count | Any Go integer; a string or float is a render error |
| Wrong arguments | An odd number of name/value arguments, or a name that is not a string, fails the render (the page is a 500) |
| Output | Plain text, escaped like any template value: a translation cannot add HTML |
| Translations | [Language packs](LANGUAGE_PACKS.md) |

The default theme writes every visible string through `t` / `tn`, including `aria-label`, `title`, `placeholder` and `alt` (PR-2234); a test fails on English text outside `t`. A child theme that overrides a template should do the same, or its text stays English in every language. Write a whole sentence with placeholders (`{{ t "Signed in as {email}" "email" .Email }}`), not fragments around markup: translated text is escaped, so it cannot contain tags. After changing text in a template, run `shopanda i18n extract` to update `i18n/packs/en.yaml` ([tooling](LANGUAGE_PACKS.md#tooling-i18n-extract-and-i18n-check)).

---

## Theme inheritance

Child themes extend a parent without copying every template.

| Rule | Behavior |
| --- | --- |
| `parent:` | Relative path from child theme root (e.g. `../default`) |
| Override | Child file with the **same filename** wins |
| Inherit | Parent templates used when child has no matching file |
| Partials | Same child-wins rule for `_*.html` partials |
| Boundary | Parent must resolve inside the themes tree (no absolute paths) |
| Static | `/static/*` falls back to parent `static/` when the child file is missing |

### Example: footer-only override

```text
themes/
  default/          # parent — full template set + slot markers
  my-store/
    theme.yaml        # parent: ../default
    templates/
      _footer.html    # only override footer; header, nav, pages inherited
```

The engine merges the inheritance chain at load time. Parent slot markers in non-overridden templates remain available to plugins.

Test fixtures: `internal/domain/theme/testdata/child_partial_footer/` (child replaces `_footer.html` only).

### When to use inheritance

| Goal | Approach |
| --- | --- |
| Tweak footer legal links | Child `_footer.html` only |
| New PDP layout | Child `product.html` — **keep `pdp.*` anchors** |
| PDP details as tabs or accordion | Child `_product_details.html` only — keep `pdp.details` and the section heading ids |
| Restyle the buy box | Child `_product_offer.html` and/or `_product_buy_form.html` — keep the `data-assignment-*` hooks and the `pdp-assignment.js` tag |
| Full rebrand | Child theme with `parent: ../default`; override partials incrementally |
| Unrelated greenfield theme | New theme directory; declare your own anchors and document them |

---

## Which file do I override?

Start from the smallest file. A child theme copies only what it changes; everything else, including slot markers and page scripts, comes from the parent.

| I want to… | Override in the child theme | Keep |
| --- | --- | --- |
| Change colors, fonts, radii | `static/css/custom.css` (tokens, see [Design tokens](#design-tokens-default-theme)) | Dark values in both dark selectors |
| Add a banner above the header | Nothing: a plugin on `layout.header` | — |
| Change the header bar | `_header.html` | `layout.header`, the `data-scheme-toggle` button, cart fragments |
| Change navigation or the category menu | `_nav.html` | `layout.nav`, `layout.category_nav`, the `site-nav-disclosure` details (on narrow screens its summary is the hamburger; keep "Menu" in it as `sr-only` text, shown when the theme has no icon sprite) |
| Change the footer | `_footer.html` | `layout.footer` |
| Change the home hero | `home.html` (hero section) | `home.hero` |
| Change the home category tiles | `_home_categories.html` | `home.categories`, `id="home-categories-label"` |
| Restyle product cards | `_product_card.html` (used by listings and carousels) | Product link, price, badges |
| Change the listing sort / view controls | `_listing_toolbar.html` | `plp.toolbar`, the sort and view URLs |
| Change the filter column | `_listing_filters.html` (`.Filters`: groups with `Name` and chip `Values` — `Label`, `Count`, `URL`, `Selected` — or a `Range` form; a chip with `Count` 0 has no count to print, such as the **In stock only** chip while off, PR-1983b) | `plp.filters`, `data-range-filter` hooks, the `range-filter.js` tag |
| Rebuild a listing page | `product_list.html`, `category.html` | `.listing-layout` inside `main#content`, `data-listing-summary` on the result count, the `listing-filters.js` tag; the `.listing-filters`, `.listing-toolbar`, `.pagination`, `.category-subnav` classes on the controls that update in place |
| Change pagination or breadcrumbs | `_pagination.html`, `_breadcrumbs.html` | `aria-current` on the current item |
| Change price and stock on the product page | `_product_offer.html` | `.product-detail-card__price` for Omnibus tests and plugins |
| Change the add-to-cart form | `_product_buy_form.html` | `data-assignment-*`, `#product-cart-status` (a `status-message`, see [Messages](#messages)), the `pdp-assignment.js` tag |
| Show product details as tabs | `_product_details.html` | `pdp.details`, section heading ids, the `pdp-reviews.js` tag |
| Rebuild the whole product page | `product.html` | `pdp.gallery`, `pdp.info`, `pdp.actions`, `pdp.details`, `layout.yaml` block names |
| Move or restyle similar products | `product.html` (`.SimilarProducts`, a list of product cards; empty when the shop switch is off or nothing qualifies) | `#similar-products-title`, `.product-recommendations` |
| Move, restyle or hide product documents | `_product_details.html` (`.Documents`: `Title`, `URL`, `Size`; empty when the product lists none, PR-1962c2) | `#product-documents-label`, `.product-documents` |
| Move or restyle upsells / cross-sells | `product.html` (`.Upsells`), `cart.html` (`.CrossSells`); product cards, empty when the switch is off or nothing qualifies | `#upsell-products-title`, `#cross-sell-products-title`, `.product-recommendations` |
| Change cart, checkout, or account pages | The page template (`cart.html`, `checkout_*.html`, `account_*.html`) | Their slot containers, form field names, the `checkout-draft.js` tag on checkout steps, and the `password-toggle.js` tag on account pages with a password field |
| Ship your own page script | `static/js/<name>.js`, loaded with `static_url` | CSP nonce on the tag |

Not covered by slots yet: content inside each product card (badges per card) needs a card-level context and is a later change.

**Money text.** Every `…Text` price field (`PriceText`, `TotalText`, `SubtotalText`, `CostText`, line `UnitPriceText` …) arrives formatted for the request store's language and country, with the currency's own decimals: `$1,234.50`, `1234,50 zł`, `¥1,235` (PR-2202). Print it as is. The Omnibus `price_indication` block keeps its machine values (`lowest_30d_price`, `current_price`, `currency`, as in the JSON API) and adds `lowest_30d_text` and `current_text` for display; product cards have `OmnibusText`. Filter `<input>` values stay machine format: dot, no grouping, the currency's decimals (`12.99` EUR, `1235` JPY, `1.234` KWD; PR-2205). `DateText` fields (account orders and returns) are formatted the same way, with the day taken in the store time zone (PR-2211): `12/15/2026` (en-US), `15/12/2026` (other English regions), `15.12.2026` (pl, de), ISO `2026-12-15` otherwise (PR-2203).

**Tax note (PR-1913d).** The product page has `TaxDetails` with `TaxRateText` ("incl. 23% VAT"), `PriceNetText` ("100,00 zł net") and `TaxAmountText` ("VAT 23,00 zł"), formatted and translated, each empty when its Settings → Tax switch is off (a price range gets the rate only). With the rate and the amount both on, `TaxRateText` is the one phrase "incl. 23% VAT (23,00 zł)" and `TaxAmountText` is empty (PR-2150), so a theme that prints all three fields does not repeat "VAT". Print them near `PriceText`; the default theme puts them in `<p class="product-detail-card__tax">` under the price. `PriceText` and the Omnibus block are already gross. Product cards have `TaxRateText` (PR-1913h), with `PriceText`, `OmnibusLowest30d` and `OmnibusText` already gross; the default theme prints it next to the price (`.product-card__tax`). Cart, mini cart and checkout lines (`UnitPriceText`, `LineTotalText`) and `Summary.SubtotalText` are gross (PR-1913i). `Summary.ShowTaxBreakdown` with `DiscountText` (empty without a discount), `NetText`, `TaxRows` (`Label` "VAT 23%", `AmountText`) and `TotalText` (products, without shipping) is the breakdown; the default theme prints it with `{{ template "_summary_tax.html" .Summary }}`.

## Layout partials

`layout.html` is the HTML shell. Large regions are split into **`_*.html` partials** so you can override one region without forking the whole layout.

Default theme split:

| Partial | Contains | Key anchors |
| --- | --- | --- |
| `layout.html` | `<head>`, `<body>`, main wrapper | `layout.head`, `layout.body_start`, `layout.main`, `layout.body_end` |
| `_header.html` | Brand bar, search, account/cart widgets | `layout.header` (container) |
| `_nav.html` | Primary navigation. Category links are menu items. `.Layout.Nav` children include a category item's subcategories, or every category under the **Categories** link (`/categories`), when **Show category tree** is on (max 3 levels); the default theme opens nested lists on hover or focus; on a touch screen from 641px the first tap on a top-level parent adds `is-submenu-open` to its `<li>` (and `aria-expanded="true"` to the link) and a second tap follows the link (`nav-disclosure.js`). A theme that keeps the script styles `li.is-submenu-open > ul` like `:hover`. | `layout.nav`, `layout.category_nav` |
| `_footer.html` | Site footer | `layout.footer` (container) |
| `_home_categories.html` | Home page category tiles. An image from category meta `image_url` is cropped to the tile. | `home.categories` (container) |
| `_listing_toolbar.html` | Listing view toggle and sort menu | `plp.toolbar` (container) |
| `_listing_filters.html` | Listing filter column | `plp.filters` (container) |
| `_pagination.html` | Listing pagination | — |
| `_breadcrumbs.html` | Breadcrumb trail from `.Breadcrumbs` | — |
| `_product_offer.html` | Product name, price, stock | inside `pdp.info` |
| `_product_buy_form.html` | Add-to-cart form, options, linked-card choice | inside `pdp.actions` |
| `_product_details.html` | Product description, specifications, documents, reviews | `pdp.details` (container) |

`layout.html` includes partials with:

```html
{{ template "_header.html" . }}
...
{{ template "_footer.html" . }}
```

**Convention:** files named `_something.html` are partials — registered in the layout template set, not as standalone page routes.

### Layout branding fields (Site Identity)

SSR fills `StorefrontLayoutData` from Appearance → Site Identity. Child themes that override `_header.html` / `layout.html` / `_footer.html` should consume these fields (or deliberately omit them):

| Field | Use |
| --- | --- |
| `.Layout.SiteName` | Visible brand name (Site Identity title when set, else store name / theme name) |
| `.Layout.Tagline` | Optional subtitle; omit markup when empty |
| `.Layout.LogoURL` | Logo `<img src>`; keep an “S” (or similar) mark when empty. Root-relative `/media/...` is valid |
| `.Layout.FaviconURL` | `<link rel="icon" href>` when set |
| `.Layout.FaviconType` | Optional MIME for the favicon link (`image/svg+xml`, …) |
| `.Layout.Footer` | Resolved footer menu (`Label`, `URL`, `Children`). Omit the legal column when empty. Inactive page targets are already dropped |
| `.Layout.LegalName` | Store identity legal name. Omit when empty |
| `.Layout.StoreAddress` | General address, one line (`line1, line2, region, postcode city, country`) |
| `.Layout.StorePhone` | Store phone |
| `.Layout.TaxIDLine` | Imprint-public tax IDs (`NIP: …`). Other types stay off the footer |
| `.Layout.EmailGeneral` | General contact email |
| `.Layout.StoreHours` | Opening hours |
| `.Layout.Locale.FirstDayOfWeek` | First day of the week for the request store (PR-2216): `monday`, `sunday` or `saturday`. The store's `locale.first_day_of_week`, else the shop one, else the store country's default (CLDR: `sunday` for US, `saturday` for some Middle East countries, else `monday`). Use it to start a calendar or a weekday list. With the full-page cache on, a changed setting shows on cached pages after their TTL or a cache clear |

Do not hardcode marketing taglines or fake Legal/Privacy labels. Logo `alt` should be empty when `SiteName` is already visible text in the same link. The default `_footer.html` keeps the WEEE producer line next to the copyright.

---

## Slot markers

Two template forms declare anchors.

### `slot_container` (recommended)

Wrap a block of markup. The engine expands it to `before` / `prepend` / `append` / `after` placements automatically.

```html
{{slot_container "layout.footer"}}
<footer class="site-footer">
    ...
</footer>
{{/slot_container}}
```

When the inner content is a **single root element**, placements attach around that element (see `_nav.html` in the default theme for explicit `slot` usage on the same anchor).

### Explicit `slot`

Fine-grained control inside a region:

```html
{{slot . "layout.nav" "before"}}
<nav>...</nav>
{{slot . "layout.nav" "after"}}
```

Placements (same for all anchors):

| Placement | Position |
| --- | --- |
| `before` | Immediately before the container / element |
| `prepend` | Inside container, before theme content |
| `append` | Inside container, after theme content |
| `after` | Immediately after the container / element |

Plugins choose a placement when registering (`extapi.PlacementAppend`, etc.). Multiple plugins on the same anchor+placement run in **priority** order (lower number first).

### Nested `slot_container`

Nested blocks are supported — the preprocessor matches opening/closing pairs by depth (inner containers expand first):

```html
{{slot_container "pdp.info"}}
<section class="pdp-info">
  {{slot_container "pdp.actions"}}
  <div class="pdp-actions">...</div>
  {{/slot_container}}
</section>
{{/slot_container}}
```

For fine-grained control inside a single region, explicit `{{slot . "anchor" "placement"}}` markers still work and compose with containers.

### `layout.yaml` block ordering

Reorder **named blocks within a fixed container** without forking the whole template. Cross-container moves are not supported.

**`layout.yaml`** (optional, inherits like templates via theme `parent:`):

```yaml
version: "1"
containers:
  pdp.info:
    blocks:
      - meta
      - description
      - composition
      - detail_grid
      - actions
```

**Template markers** inside the container region:

```html
{{layout_blocks "pdp.info"}}
{{block "meta"}}...{{/block}}
{{block "description"}}...{{/block}}
{{/layout_blocks}}
```

At load time the engine strips markers and emits blocks in `layout.yaml` order. Blocks omitted from config keep their template order after configured blocks. Unknown config entries are ignored.

Default theme: [`themes/default/layout.yaml`](../../themes/default/layout.yaml) + [`product.html`](../../themes/default/templates/product.html).

---

## Standard anchor catalog

Canonical names live in `internal/application/slots/catalog.go` (`slots.StandardAnchors()`). Custom themes should **preserve these names** unless you intentionally fork the plugin ecosystem.

| Anchor | Page / region | Typical use |
| --- | --- | --- |
| `layout.head` | `<head>` end | Meta tags, inline snippets |
| `layout.body_start` | Start of `<body>` | Body-open widgets |
| `layout.header` | Site header | Announcement bar, trust badges |
| `layout.nav` | Primary nav | Extra nav links |
| `layout.category_nav` | Beside the primary nav | Category promos. The default theme does not list every category here. |
| `layout.main` | Main content wrapper | Page-level banners |
| `layout.footer` | Site footer | Legal, payment icons |
| `layout.body_end` | End of `<body>` | Deferred scripts (prefer asset manifest) |
| `home.hero` | Home hero | Campaign hero |
| `home.categories` | Home category tiles (`_home_categories.html`) | Featured category promos |
| `pdp.gallery` | PDP media | Badges on image |
| `pdp.info` | PDP info column | Attributes, eco labels |
| `pdp.actions` | PDP add-to-cart | Extra buttons, financing |
| `pdp.details` | PDP details sections (`_product_details.html`) | Extra sections such as shipping and returns, size guide |
| `plp.toolbar` | Category / PLP | Sort/filter plugins |
| `plp.filters` | Listing filter column (`_listing_filters.html`, when filters exist) | Extra filters, promos beside the grid |
| `plp.results` | Listing results (grid, empty state, pagination) | Banners above the grid, recommendations below |
| `cart.items` | Cart line table | Per-line upsells |
| `cart.summary` | Cart aside | Shipping estimator |
| `checkout.progress` | Checkout steps | Step indicators |
| `checkout.panel` | Checkout form | Extra fields |

The payment template receives eligible `.PaymentMethods` with their configured labels and instruction paragraphs. The confirmation template can render `.Confirmation.PaymentInstructions` as escaped text for manual payments.
| `checkout.summary` | Checkout aside | Order summary widgets |
| `account.nav` | Signed-in account | Section nav extras |

**Default theme files to copy from:** `themes/default/templates/` — especially `layout.html`, `_header.html`, `_nav.html`, `_footer.html`, `product.html`, `cart.html`, `home.html`, `checkout_*.html`, `_account_nav.html`.

Stable constants for plugin authors: `pkg/extapi` (`extapi.SlotLayoutFooter`, `extapi.SlotPDPInfo`, …).

---

## Coordinating with plugins

### Preserve anchors when redesigning

If you change PDP markup but keep the same anchors, existing plugins keep working:

```html
{{slot_container "pdp.info"}}
<div class="my-pdp-info">
    <!-- your structure -->
    {{slot . "pdp.actions" "append"}}
</div>
{{/slot_container}}
```

If you rename `pdp.info` → `product.sidebar`, plugins registering on `pdp.info` will not render until plugin authors update — treat renames as a **breaking theme change**.

### Design tokens (default theme)

The default theme’s colors, type, spacing, and radii are CSS custom properties on `:root` in `static/css/style.css` (Phase 16). A child theme restyles by overriding a few of them in its own `static/css/custom.css`, which loads after `style.css`:

```css
/* themes/<child>/static/css/custom.css */
:root {
    --accent: #1f3a5f;          /* button fill, focus ring partner */
    --accent-contrast: #ffffff; /* label on --accent */
    --font-display: "Fraunces", Georgia, serif;
}
```

| Token | Light | Use |
| --- | --- | --- |
| `--surface` | `#f7f4ef` | Page background |
| `--surface-raised` | `#fffcf8` | Header band, cards that group a task, popovers, fields |
| `--surface-muted` | `#efeae3` | Hover fills, sort menu active row |
| `--text` | `#1a1814` | Body text |
| `--text-muted` | `#5e584f` | Secondary text, labels, footer links |
| `--border` | `#8a7b70` | Control outlines (3:1 boundary) |
| `--border-subtle` | `#e2dbd1` | Decorative rules only (header line, section breaks, list separators) |
| `--accent` / `--accent-contrast` | `#1a1814` / `#ffffff` | Primary button fill and its label |
| `--accent-soft` | `#efeae3` | Image placeholders, category tiles |
| `--focus-ring` | `#1a1814` | `:focus-visible` outline |
| `--danger`, `--warning`, `--success` (+ `-soft`) | `#9f2d2d`, `#a14a00`, `#1d6b3a` (soft `#f8e1e1`, `#fdebd8`, `#dcefe2`) | Messages, status text and badge fills; each strong colour passes 4.5:1 on its soft fill and on the surfaces |
| `--font-display` / `--font-sans` | Newsreader / system UI | Headings, prices / body and controls |
| `--font-size-xs` … `--font-size-2xl` | 0.75–2.25rem | Type scale |
| `--space-1` … `--space-8` | 4–64px | Spacing scale |
| `--radius-control` / `--radius-surface` / `--radius-chip` | 4px / 8px / 999px | Buttons and fields / cards and media / chips and badges |
| `--shadow-popover` | `0 8px 24px rgb(0 0 0 / 0.12)` | Menus, mini-cart, dialogs |

**Dark scheme.** The same roles are redefined for `prefers-color-scheme: dark` (unless the visitor chose light) and for `:root[data-theme="dark"]` (the header toggle; stored in `localStorage` as `shopanda-theme`). A child theme that changes a light color should set the dark value in both blocks too:

```css
@media (prefers-color-scheme: dark) {
    :root:not([data-theme="light"]) { --accent: #9cc3ff; --accent-contrast: #0b1b33; }
}
:root[data-theme="dark"] { --accent: #9cc3ff; --accent-contrast: #0b1b33; }
```

**Legacy aliases (deprecated).** `--bg`, `--panel`, `--panel-strong`, `--muted`, `--accent-deep`, `--shadow`, `--radius-lg`, `--radius-md`, and `--radius-sm` still resolve to the tokens above so older child themes keep working. `--radius-sm` is the pill radius, not a control radius. Use the semantic names in new themes; the aliases are scheduled for removal in a later phase.

### Messages

A message says what it is by colour, and its text says it too: green for information and success, orange for a warning, red for an error. Each has a 2px border in the strong colour on the soft fill.

| Class | Kind |
| --- | --- |
| `account-notice`, `checkout-form__success` | Success (server-rendered) |
| `checkout-form__error` | Error (server-rendered) |
| `status-message` + `data-kind="success"`, `"info"`, `"warning"` or `"error"` | A line a script fills in |

A `status-message` with no text takes no space. Scripts set `data-kind` when they write the text and remove it when they clear it: `pdp-reviews.js` (review form), `pdp-assignment.js` (owned-card list), the add-to-cart form's htmx handlers (`#product-cart-status`). The layout's claim notice is a warning. A child theme that overrides one of these templates should keep the class, so its messages keep their colour. The default theme's pairs are tested in light and in both dark blocks. A child theme that overrides these tokens should keep 4.5:1 (nothing checks its colours).

### Page scripts and `static_url`

Page behavior ships as files under `static/js/` (for example `pdp-assignment.js`, `pdp-reviews.js`, `checkout-draft.js`), not inline `<script>` blocks, so overriding a template does not copy or lose logic. Load them with the `static_url` template function, which returns a content-versioned URL and falls back to the parent theme’s file:

```html
<script src="{{ static_url "js/pdp-reviews.js" }}"{{ if .Layout.CSPEnabled }} nonce="{{ .Layout.CSPNonce }}"{{ end }} defer></script>
```

`/static/*` is served with a one-year cache outside dev mode, so always use `static_url` for theme files you reference from templates; a plain `/static/...` path would keep serving the old file after an upgrade. A child theme can replace a script by shipping a file with the same path.

### Script text: `t()` in theme JS (PR-2236)

Visible text that a script writes (labels, `aria-label`, status lines) goes through `t('…')` with the English text as msgid, like `t` in templates. Each default-theme script has its own small wrapper, so it still shows English when the helper is missing:

```js
function t(msgid, values) {
    return typeof ShopandaI18n !== "undefined" ? ShopandaI18n.t(msgid, values) : msgid;
}
button.textContent = t("Show password");
status.textContent = t("Image {n} of {total}", { n: 2, total: 5 });
```

| Rule | Behavior |
| --- | --- |
| Which texts | When the theme loads, the server reads every `t('…')` with a quoted msgid in `static/**/*.js` of the theme and its parents (not `*.min.js`) |
| On the page | `layout.html` prints `<script type="application/json" id="i18n">{{ script_messages }}</script>` and loads `static_url "js/i18n.js"` before other scripts. Only texts with a translation in the page language are listed, so an English page carries `{}` |
| Placeholders | `{name}` filled from the values object; an unknown one stays as written |
| Plurals | No `tn` in scripts yet: write a sentence that does not depend on a count |
| A child `layout.html` | Must keep both lines, or its scripts show English |
| Text in a template's inline JS | Use template `t`: `"{{ t "Payment could not be confirmed." }}"` inside a `<script>` string is escaped for JS. In an `hx-on` attribute put the text in a `data-` attribute (`data-added-text="{{ t "Added to cart." }}"`) and read it with `getAttribute`, because `hx-on` values are not escaped as JS |
| Plugin assets | Not scanned; plugin JS brings its own wording |
| Reload | Script texts are read when the theme loads (startup or activation) |

### CSS and JavaScript

| Need | Use |
| --- | --- |
| Plugin-owned global assets | `app.Assets(name).Register(manifest)` — route-gated CSS/JS in layout head/footer |
| Small HTML fragment (static per render) | Slot renderer |
| Always-live per-request HTML (cart, CSRF, greeting) | `{{fragment "name"}}` — see [DEVELOPER.md — Fragments (ESI-equivalent)](DEVELOPER.md#fragments-esi-equivalent) |
| Theme-owned styling | `static/css/` in your theme |

**Slots vs fragments:** slots are resolved when the page (or FPC miss) renders — plugin output can be stored inside a full-page cache entry. Fragments are htmx holes that always hit `/fragments/…` with `Cache-Control: no-store` after the shell loads. Use slots for catalog/plugin chrome; use fragments for session, cart, CSRF, or other shopper-private bits.

Same-origin configurator JS that must reach SSR `/cart` should use `/storefront/cart/items` (POST/PUT/DELETE; see [HEADLESS.md](HEADLESS.md#same-origin-storefront-js-hybrid)), not the headless `/api/v1/carts` routes. That JSON body cannot buy an optioned configurable: it accepts only `variant_id`, and a bare variant id is refused while options exist. Use the HTML form `POST /cart/add`.

### Verify during development

With dev mode enabled, the slot registry warns when a plugin registers an anchor **not declared** in the active theme (`slots.registration.unmarked_anchor`).

At startup, the API warns when the theme declares anchors **outside the standard catalog** (`slots.theme.unknown_anchor`). Custom anchor names are allowed but should be documented for plugin authors.

For CI or theme authoring guardrails, enable strict validation:

```yaml
frontend:
  strict_slot_markers: true
```

Or `SHOPANDA_FRONTEND_STRICT_SLOT_MARKERS=true` — startup fails with `theme: unknown slot anchors: ...` when non-catalog anchors are present.

Inspect registrations at runtime:

- `GET /api/v1/admin/extensions/slots` (requires `extensions.read`)

Response includes the standard catalog plus registered handlers per anchor.

---

## Checklist for a new child theme

1. Run `./shopanda theme:init my-store` (or create `themes/my-store/theme.yaml` with `parent: ../default`). The command writes next to `frontend.theme_path`. It creates the directory and does not activate it.
2. If that directory is not under `frontend.themes_dir`, move it there and keep `parent` pointed at the real default theme. `../default` names a sibling of the theme directory. Activate it for the store that should use it. `frontend.theme_path` is the fallback only when the default store has no activation. Parent `static/` is inherited; override `static/css/custom.css` for CSS.
3. Override only the templates/partials you need (`_footer.html`, `product.html`, …).
4. In every overridden file, **keep or intentionally replace** slot markers from the parent.
5. Run the API in dev mode and enable a reference plugin (`plugins.slotsdemo.enabled: true`) to confirm DOM injection.
6. Compare declared anchors: inherited theme scan uses the same rules as production (`themeapp.DeclaredAnchorsFromDir`).

---

## What is out of scope

| Approach | Status |
| --- | --- |
| Magento-style `layout.xml` merge | Not supported |
| Plugin-driven DOM reordering | Not supported — themes own structure |
| `layout.yaml` block reorder (PR-716) | Shipped — `layout_blocks` + `layout.yaml` |
| Strict CI validation of unknown anchors (PR-720) | Shipped — `frontend.strict_slot_markers` |
| Nested `slot_container` fix (PR-717) | Shipped — depth-aware preprocessor |

---

## Further reading

- Plugin slot registration: [PLUGINS.md § UI slots](../../PLUGINS.md)
- Stable v0 contracts: [EXTENSION_API.md](EXTENSION_API.md)
