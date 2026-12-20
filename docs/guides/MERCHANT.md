# Merchant Guide

This guide is for store operators who manage products, orders, and day-to-day storefront operations after Shopanda has already been installed.

If you are responsible for installing or hosting the application itself, handle deployment and server setup before working through this guide.

## Getting Started

### Open the admin area

1. Open `/admin` in your browser.
2. Sign in with the seeded admin account:
   - email: `admin@example.com`
   - password: the value you set in `SHOPANDA_SEED_ADMIN_PASSWORD` before running `app setup` or `app seed`, if you chose to seed the default admin user
3. After login, Shopanda opens the dashboard.

Hints that send you to another screen ("set under Settings → Localization") are links to it, unless your account cannot open that screen (PR-1906b). Buttons that delete, remove or revoke something already saved are white on red, and most ask for confirmation first (PR-1906). A Remove inside a form you are still editing (menu items, promotion tiers, gallery images, related products) is a normal button: nothing changes until you save the form.

If login fails, confirm that:

- the application has been migrated and seeded
- the admin user was created during seeding
- the password in your environment matches the one used when the seed ran

### Understand the dashboard

The dashboard at `/admin/dashboard` gives a quick operational snapshot:

- orders placed today
- revenue today
- total products
- low stock count
- recent orders with status and date

"Today" starts at midnight in the shop time zone, or in the selected store's time zone when a store is selected (**Settings → Localization → Regional settings**, PR-2212). The counts cover all stores.

Use it as a daily start page. If low stock rises or recent orders begin to fail or stall, move straight into the Products or Orders sections.

### Admin map

Every major screen in the embedded admin SPA is listed below. Use the **Route** column to jump directly when you know the URL.

| Area | Screen | Route | Notes |
| --- | --- | --- | --- |
| — | Dashboard | `/admin/dashboard` | Daily snapshot |
| Sales | Orders | `/admin/orders` | List, detail, status updates |
| Sales | Returns | `/admin/sales/returns` | RMA workflow (PR-502) |
| Sales | Transactions | `/admin/sales/transactions` | Payment ledger (PR-504) |
| Catalog | Products | `/admin/products` | Create, edit, variants, media |
| Catalog | Categories | `/admin/catalog/categories` | Tree + product assignment (PR-631) |
| Sales | Assignments | `/admin/sales/assignments` | Card/ticket unit assignment lookup + assign/revoke (PR-1073) |
| Catalog | Attributes | `/admin/catalog/attributes` | Attribute groups + product fields |
| Catalog | Bulk Prices | `/admin/catalog/prices` | Paged price grid with one Save (PR-630, PR-1972b) |
| Catalog | Reviews | `/admin/catalog/reviews` | Paged review grid with batch approve and reject (PR-1918c); moderation (PR-640) |
| Customers | Customers | `/admin/customers` | Paged customer grid with batch status and verification (PR-1997b); profile + store credit panel |
| Customers | Groups | `/admin/customers/groups` | **B2B license required** (PR-610) |
| Marketing | Promotions | `/admin/marketing/promotions` | Guided templates, rules editor (PR-1981b) + advanced JSON (PR-642) |
| Marketing | Coupons | `/admin/marketing/coupons` | Coupon codes |
| Marketing | Vouchers | `/admin/marketing/vouchers` | Issued codes (PDF / staff redeem) |
| Marketing | Abandoned Cart | `/admin/marketing/abandoned-cart` | Recovery email settings (PR-641) |
| Marketing | Recommendations | `/admin/marketing/recommendations` | Similar products, upsells, and cross-sells on/off (PR-1979, PR-1980) |
| Content | Pages | `/admin/content/pages` | CMS pages |
| Content | Email Templates | `/admin/content/email-templates` | Default-store override for order confirmation, shipment, invoice, and cart recovery. Password reset, claim, and voucher stay view-only |
| Content | Storefront Wording | `/admin/content/wording` | Your own text for any storefront, email or invoice text, per store language (PR-2239b) |
| Content | Navigation | `/admin/content/navigation` | Menu builder (PR-600) |
| Content | Blocks | `/admin/content/blocks` | Reusable blocks (PR-601) |
| Content | Home Blocks | `/admin/content/home-blocks` | Homepage placements (PR-602) — linked from Blocks grid |
| Content | Media | `/admin/media` | Asset library |
| Operations | Inventory | `/admin/operations/inventory` | Paged stock grid with one Save (PR-1972c) |
| Operations | Shipping | `/admin/operations/shipping` | Zones, rates, EU compliance toggles (PR-524) |
| Operations | Payments | `/admin/operations/payments` | Currency display defaults |
| Operations | Jobs | `/admin/operations/jobs` | Background job list, retry/cancel (PR-1031) |
| Operations | Schedules | `/admin/operations/schedules` | Recurring task list, trigger/enable/disable (PR-1031) |
| Operations | Search | `/admin/operations/search` | Trigger/track search reindexing, run history (PR-1038) |
| Operations | Cache | `/admin/operations/cache` | Cache stats, FPC hit rates, and clear (prefix/tag/key/all) (PR-1043, PR-1047) |
| Settings | General | `/admin/settings` | Email (SMTP), media |
| Settings | Store Information | `/admin/settings/store-information` | Legal name, phone, hours, contact emails, tax IDs |
| Settings | Store Addresses | `/admin/settings/store-addresses` | General, invoice, shipping origin, returns |
| Settings | Inventory | `/admin/settings/inventory` | Backorders (PR-1982) |
| Settings | Localization | `/admin/settings/localization` | Currency + store languages |
| Settings | Users & Roles | `/admin/settings/users` | Admin users (PR-520) |
| Settings | Audit Log | `/admin/settings/audit` | Admin action history |
| Settings | Extension Fields | `/admin/settings/extension-fields` | Custom field definitions (PR-866); variant values on product edit (PR-867) |
| Appearance | Themes | `/admin/appearance/themes` | Activate a theme for the header store. This process reloads only when that store is the default |
| Appearance | Site Identity | `/admin/appearance/site-identity` | Title, tagline, logo, favicon. An empty title keeps the store name |
| Store | Stores | `/admin/store` | Each store's name, web address, country, languages, currency (the old Domains, Languages and Currencies screens open this) |
| Integrations | Integrations | `/admin/integrations` | SMTP/media/plugin summary |
| Integrations | Webhooks | `/admin/integrations/webhooks` | Outbound endpoints (PR-620) — linked from Integrations |
| Integrations | Inbound Idempotency | `/admin/integrations/idempotency` | ERP callback dedupe keys (PR-864) — linked from Integrations |
| Account | Account | `/admin/account` | Your admin profile (header link) |

Use the **Store / Language / Currency** switcher in the admin header when a screen is scope-sensitive (catalog, settings, bulk prices, store credit).

## Manage Products

**Product list:** `/admin/products` shows SKU, Name, Slug, Type, Status, Created and Updated. The SKU cell shows the first variant's SKU, linked to the product; a product with more variants shows "+N more" (hover for the first SKUs), one without variants "—". (PR-1958).

### Create a product

1. Open `/admin/products`.
2. Select **New Product**.
3. Fill in the product form fields shown on screen, including **Type** (Simple, Virtual, Bundle, Grouped, Configurable, Downloadable). Virtual and downloadable products do not require physical shipping. Choosing **Bundle** shows pricing mode, stock mode, and explode order lines. Explode order lines can be turned on only when both modes are dynamic. Choosing **Grouped** shows a members panel after the product is saved. Linked eligibility is on the product edit form (PR-1073). A **Downloadable** product must have at least one file attached before it can be set to Active (and cannot be purchased without a file — including as a required component of a bundle). After save, the **Downloadable files** section lists attachments, uploads with Private download on, and optional grant expiry/limit overrides. Replacing a file asks whether to allow **global retarget** — grants move by asset (not this product only); shared files refuse unless you confirm. Customers download via their account (post-purchase grants). Support can list/revoke/re-issue grants on the order detail and customer detail pages.
   The product page is in titled sections (PR-2156). The form that **Save Product** saves comes first:
   - **General**: name, slug, description, type, status, requires linked parent;
   - **Attribute group**: the group the product belongs to and its attributes (see **Attribute group per product**); shown once a group can be chosen;
   - **Attributes**: one box per attribute group on every product;
   - **Price and tax**: the tax class (prices are set on each variant);
   - **Shipping**: the weight;
   - **Media**: the featured image and the gallery.

   After **Save Product**, the parts that save on their own: **Variants**, **Stock rules**, **Categories**, then the sections for the product type (visibility, bundle or grouped members, linked eligibility, downloadable files, voucher settings), **Related products**, **Documents**, **Extensions** and **Reviews**.
4. Save the product. On edit, changing **Type** asks for confirmation: it can alter shipping behavior and which type-specific panels apply. Bundle components and grouped members are edited after that type is saved: changing a product to bundle or grouped and saving opens that picker. The section lists the components (or members) already added. For a bundle component you can change the quantity and the required flag there, and each change saves at once. **Remove** takes the product out. Under the list, **Add components** (or **Add members**) is a product grid with SKU and name filters and pages. It shows only simple, virtual and downloadable products, and the products already added are marked and cannot be ticked. Tick products on any page and click **Add selected**. A new component starts at quantity 1 and required (PR-1947). Those links are not edited from the variant grid.

The product form is schema-driven, so the exact fields can vary by deployment. Use the fields your store exposes rather than assuming every catalog uses the same product structure.

**Bulk composition CSV (optional):** operators with shell access can import and export the same links. Import adds or updates rows. A row missing from the file is not deleted. Product CSV does not change `pricing_mode`, `stock_mode`, `explode_order_lines`, `status`, or the four visibility mode columns (`visibility_catalog` / `visibility_search` / `visibility_individually` / `visibility_purchasable`) on a product that already exists — a mismatch skips the slug (and any new SKUs for that slug). Empty cells on create mean fixed / fixed / false / draft / auto×4. New exports always carry those tokens; older files without the columns still import. Tokens are lowercase and case-sensitive (`HIDDEN` / `ACTIVE` are rejected). Downloadable cannot be created as `active` via product CSV — import as draft, `import:downloadable-files`, then activate in admin. Per-product download grant overrides use `import:downloadable-grant-settings` / `export:downloadable-grant-settings` (`product_slug,expiry_days,download_limit`). An empty cell clears that stored override back to the global default. Both cells empty still store a row that uses the global default. A product missing from the file is left as it is. One bad row (unknown slug, a product that is not downloadable, or a number outside the allowed range) saves nothing from that file, and the command exits non-zero. The same slug twice in one file keeps the later row. Changing a product away from Downloadable, or back to Downloadable, clears the override with that save. Delete the override from the product form. Already issued downloads keep their expiry and limit; the next purchase uses the new values. An export of a product with no slug exits non-zero and does not write the file. Assignment units have no CSV — use Sales → Assignments.

```bash
app export:bundle-components bundle-components.csv
app import:bundle-components bundle-components.csv
app export:grouped-members grouped-members.csv
app import:grouped-members grouped-members.csv
app export:downloadable-grant-settings grant-settings.csv
app import:downloadable-grant-settings grant-settings.csv
```

### Product weight

The product form has a **Weight** box in its **Shipping** section (PR-1992, PR-2156):

- **This item has weight** — on for physical items. Turn it off for downloads, services and other items without weight: weight-based shipping then skips the product. Virtual and downloadable products are always skipped. A new product starts with it on, except virtual and downloadable products.
- **Weight (kg)** — type it with a comma or a dot, e.g. `1,25` or `1.25` (up to 3 decimals, stored in whole grams). Leave it empty to clear it. When the shop **Weight unit** under **Settings → Localization → Regional settings** is pounds, the field reads **Weight (lb)** and takes pounds, up to 2 decimals (PR-2214); the shop stores the converted grams, so `1.5` lb shows back as `1.5`. The shop setting counts here, not a store's, because a product weight is shared by every store.
- With the box on and no weight, the form shows **Weight missing**. Shipping then gets the cart weight as "unknown" instead of zero.
- A variant can have its own weight in the **Variants** table (in the shop unit, same format). Empty means "use the product weight".
- When a weight is entered, the product page lists it under **Specifications** in the store's weight unit and number format (PR-2213): `1.25 kg`, `1,25 kg` for Polish, or with **Weight unit** set to pounds under **Settings → Localization → Regional settings**, `1.5 lb` (up to 2 decimals) and whole ounces under 1 lb, e.g. `8 oz`. The admin uses the shop unit (see above).

After the upgrade, existing physical products have the box on and no weight, so they show **Weight missing** until you fill it in. Variant weights entered before stay (converted to grams). Product CSV carries the weight too (see **Product CSV** below): `has_weight`, `weight_kg` and `variant_weight_kg`, set when a product is created.

To find them, tick **Only products missing a weight** above the **Products** list. It lists the products shipping cannot weigh: **This item has weight** on, not virtual or downloadable, no product weight, and either no variants yet or at least one variant without its own weight. A product with no product weight but a weight on every variant is not listed, though its form still shows **Weight missing**. Paging and bulk selection work as usual with the filter on.

**Tax class (PR-1913e):** in the **Price and tax** section, the product form has a **Tax class** select. **Shop default (…)** names the default class from Settings → Tax. The other options are Standard, Reduced, Zero and Digital, each with the rate it gives in the store's country. Pick Reduced for books, food or other goods taxed at a lower rate. The product's own class wins over its type: a downloadable product set to Reduced is taxed Reduced, and a bundle with its own class does not take the class from its components. The product page, cards, cart, checkout and orders all use it. Saving a product without touching the select keeps its class. To set it on many products at once, use **Update attributes** in the product list; new products from a CSV import take it from the `tax_class` column (PR-1913j).

### Add or update variants

Variants are managed on the product edit page.

1. Open an existing product.
2. Scroll to the **Variants** section.
3. Add a new variant with SKU, name, and an optional weight in the shop unit, kg or lb (empty = the product weight).
4. Update existing variant rows as needed.

Use variants for sellable options such as size, pack size, or material when each option needs its own SKU or stock tracking.

### Set prices

**In admin:** open **Catalog → Bulk Prices** at `/admin/catalog/prices` to edit prices in a grid for the active store and currency (PR-1972b):

- Type in the **SKU** or **Product** filter above the grid to narrow the list (it updates as you type; Product also matches the variant name). Page with the pager below the table: **Per page** (20, 50, 100 or 200) on the left, the row count in the middle, and **First**, **Previous**, the page numbers, **Next** and **Last** on the right (PR-2151b).
- Prices are whole numbers in the smallest currency unit (for example 1999 = 19.99). The Scope column says whether the row has a store override, the global price, or no price yet (with the global fallback when there is one).
- Change any prices on the page. A changed price is highlighted and marked **Unsaved**; **↺** or Escape puts back the price that was loaded. Leaving a price empty, or typing 0 over a non-zero price, also puts it back (a 0 stays on a row that had 0 or no price).
- The bar under the grid counts the unsaved changes. **Save changes** saves them all at once; if one price cannot be saved (for example a grouped product, which has no price of its own), nothing is saved and that row shows why. **Discard** drops the changes.
- With unsaved changes, changing page, page size or filter asks you to save or discard first (or stay). Leaving the screen or switching the store also asks.

**Bulk CSV (optional):** operators with shell access can still use CLI export/import for large migrations:

```bash
app export:prices prices.csv
app import:prices prices.csv
```

Use price export before large edits so you have a clean rollback file.

### Upload images and assign a featured image

1. Open `/admin/media`.
2. Upload images with the file picker or drag-and-drop.
3. Return to a product edit page.
4. In **Featured Image**, choose an asset from the media library.
5. Optional: in **Gallery Images**, add more pictures with **Add From Library**. **Earlier**/**Later** set the order, **Remove** takes one out. Save the product.

The product page shows the featured image first, then the gallery images as thumbnails. Clicking the large image opens it full screen: click or tap to zoom 2x, drag to move, pinch on touch, arrows or swipe for the next picture, Esc to close. A product with only a featured image looks as before.

A media file used as a featured or gallery image cannot be deleted from `/admin/media`: **Delete** names the products that use it (up to 10). Remove it from those products first, then delete it. The same goes for a file that a store uses as its logo or favicon (Site Identity), or that a hero block shows (picked from the library, or the file's exact URL typed in): the message names the store or the block. Category images and images inside page or block text are not checked: deleting such a file breaks the picture there. Product CSV carries both too (`image_url` and `gallery_images`, see **Product CSV** below). Upload the pictures to the media library first, then put their URLs in the CSV.

**Product documents** (PR-1962c2): manuals, datasheets, safety sheets or certificates shown on the product page under **Documents**, after the specifications. Open a saved product, go to **Documents**, click **+ Add document** and pick a PDF in the **Select Document** dialog (or upload one there with **Upload new**). Each row has a **Title**; leave it empty to show the file name. When your stores use more than one language, **Title per language** sets a title for each; a language without one uses the **Title**. Use the arrows to set the order, **×** to remove one, then **Save documents**. Up to 20 per product. Product CSV carries the list for new products (`documents`, see **Product CSV** below). Each link opens the PDF in a new tab and shows its size ("PDF, 1.2 MB"). A PDF that a product lists cannot be deleted from `/admin/media`: the message names the products; remove it from them first. Deleting a product removes its list.

**Size shown in the store** (under the featured image, the category image, and the hero block image) picks which stored size the storefront uses:

- **Auto** (default): the browser picks the best stored size for the screen (small, medium, large, or the original).
- **Small / Medium / Large**: always that size.
- **Full size**: always the original file.

The hero block's **Choose From Library** keeps the link to the media file so Auto can work; a typed Image URL is shown as it is. Gallery images always use Auto. The Site Identity logo and images inside page text are shown as uploaded.

The media library lists 20 files a page (50, 100 or 200 with **Per page**), newest first. Type at least two letters of a file name in **Name** to narrow the list; **Type** keeps images, PDFs or ZIP files. Click **Name**, **Size** or **Uploaded** to sort, and again to reverse. The filters and page stay in the address, so a reload or a shared link opens the same view. Each row shows a thumbnail (images only), the name, type, size and upload date, with **Preview** and **Copy URL**.

To delete many files, tick them (the ticks stay when you change page or filter; the header box ticks the whole page) and click **Delete selected**, then confirm. Only unused files can go: if any ticked file is in use (by a product, a downloadable product, a store logo or favicon, a hero block, a product's documents, or a customer's download link), nothing is deleted and the message names each file and why. Untick those, or free them first, and try again. Staff who can only view media see the list without ticks.

**SVG files** (logos, icons; PR-1962b) are accepted up to 1 MB. The shop keeps a cleaned copy, not your file: scripts, links to other sites, embedded pictures and pages, animations, `<style>` blocks and editor data (Inkscape, Illustrator) are taken out, and the file is renamed to `.svg`. Shapes, gradients, clip paths, masks, simple filters, text and inline `style="…"` colours stay. A file that would have nothing left to show, or that declares a DOCTYPE, is refused with a message. Colours set through a `<style>` block with classes are lost: in Illustrator export with **Styling: Presentation Attributes** (Figma and Inkscape write attributes already). SVG files get no thumbnails; they scale to any size. Most email programs cannot show SVG, so emails show the store name instead of an SVG logo: pick a PNG logo if you want it in emails. A file that is not an SVG but is named `.svg` is refused.

**PDF documents** (manuals, size charts, certificates; PR-1962c) are accepted up to 20 MB (your host can change this). They are kept as uploaded, renamed to `.pdf`, and get no thumbnail. **Copy URL** gives a link that opens the PDF in the browser under its file name; paste it into a page or block link, or list it on a product (see **Product documents** below). A PDF cannot be a product image, logo or favicon: the **Select Image** dialog lists only images. A file that is not a PDF but is named `.pdf` is refused.

You do not have to visit `/admin/media` first. The **Select Image** dialog (opened by **Choose From Library** on products and categories, and **Choose from media** on Site Identity) has **Upload new**: pick one file, and after the upload it is selected right away. It accepts the image types of the Media screen and the server checks it the same way; a PDF uploaded there is saved to the library but not selected. Files uploaded there also appear in the media library.

The dialog shows 24 files at a time, newest first, with **First**, **Previous**, the page numbers, **Next** and **Last** to reach older ones (PR-2151b). Type part of a file name in **Search file names** and press Enter (or **Search**) to narrow the list; capital letters do not matter. Clear the box and search again to see all files.

### Organize products into categories

1. Open **Catalog → Categories** at `/admin/catalog/categories`.
2. Create or edit categories in the tree. **Image** picks a media-library file. The home page category tile crops it to the tile (`object-fit: cover`). The URL is stored as `image_url` in the category meta.
   - **Arrange the tree:** drag a category by its handle (⋮). Drop it on the top or bottom edge of another category to place it before or after; drop it on the middle to make it a subcategory. The arrow buttons do the same from the keyboard: up, down, right (**Move in**, under the category above) and left (**Move out**, after its parent); hover one to see its name. **Edit** opens the category; the red × deletes it after you confirm. Each move is saved at once; the storefront menu and category pages follow the new order.
3. On a product edit page, use the **Categories** checkbox tree to assign the product.
4. To put many products in a category, open the category (**Edit**). Under **Products**, **In this category** lists its products and **Add products** lists the others. Each list has a **SKU** and a **Name** filter (the list updates as you type), pages of 20, 50, 100 or 200, and a checkbox per row; the header checkbox ticks the whole page. Ticks stay while you change page or filter, and "N selected" counts them. **Assign selected** adds the ticked products to the category; **Remove selected** takes them out. A product that could not be changed stays ticked, so you can try again (PR-1918).

For very large catalog migrations, CSV workflows remain available.

**On the storefront:** with the **PostgreSQL** search engine (default), category pages and the product listing show clickable category facet chips when search returns facet counts. Shoppers can refine by category without leaving the catalog (PR-900). Choosing a category, as a facet chip or a sub-category chip, opens that category page and keeps the selected filters, sort, and view (PR-1976). With JavaScript, a filter click updates the product list without reloading the page; the address bar shows the same link, the filter panel and the groups the shopper opened stay open, and Back returns to the previous filters (PR-1978). The first filter group, **Availability**, has an **In stock only** chip (PR-1983b): it lists only products shoppers can buy now — stock above zero, or stock not tracked (see **Products without stock tracking**). Products that sell only on backorder are left out. It is off by default, adds `in_stock=1` to the address, works with both search engines, and shows the number of results while on. It is left out of a listing with no products. **Settings → Inventory → “In stock only” filter** (PR-1983c) can hide it or start every listing with it on (see **Products with no stock**). The next filter is a price range when the current result set has more than one price (`price_min` and `price_max` are the major-unit bounds). A number attribute flagged for layered navigation uses the same minimum and maximum control (`range_min_<code>` and `range_max_<code>`). Other flagged attributes show facet chips (e.g. color, size) via `?attr_<code>=<value>` on PostgreSQL and Meilisearch (PR-904, PR-906). The header search box shows product name suggestions while typing (PR-901). On `/search`, attributes flagged for advanced search appear as additional filter chips on both engines (PR-905). PostgreSQL picks up discovery-flag changes on the next request. **Meilisearch** syncs filterable fields when you change flags in admin (PR-907) or import attributes via CSV (PR-908); reindex products so facet counts reflect existing catalog data.

### Basic attribute group

`app setup` (and `app seed` on an existing shop) adds an optional attribute group **Basic**: Brand (select; add your brands as its options), EAN / GTIN, Manufacturer part number, Country of origin, Length / Width / Height (cm), Warranty (months), Condition (new / used). No field is required and nothing in the shop depends on them. It is offered once: if you edit, rename or delete the group or its attributes, a later `app seed` leaves them as they are. To filter the catalog by brand, tick **Use in layered navigation** on Brand (PR-1993).

The product form shows attribute fields in one section per attribute group, in the group's order; attributes in no group are under **Other attributes**.

**Attribute group per product (PR-2157).** A group is either on every product (the default, and every group that existed before) or one a product chooses. On **Catalog → Attributes → (group)**, untick **On every product** to make it a group a product chooses, for example Apparel (size, material) or Electronics (voltage). The groups list shows which is which in **Shown on**. On the product page, **Attribute group** lists the groups a product chooses:
- choose one and only its attributes show under it; the other groups a product chooses are hidden;
- **None: show every group** shows them all, as before (new and existing products start here);
- the groups on every product (Basic, EPR, GPSR, WEEE) always show under **Attributes**.

Values of a hidden group are kept: switching back to its group shows them again, and the storefront product page, CSV and API still carry them. A required attribute in a hidden group does not stop **Save Product**. If a product's group is deleted, or put back on every product, the product keeps it (marked "no longer a group to choose") and shows every group until you pick another. An attribute in a group on every product always shows there, even if a chosen group lists it too; an attribute in two groups a product chooses shows under the first of them (by code). **Update attributes** sets the group on many products at once, and product CSV sets it on new products (`attribute_group`, see below; PR-2157b). Attribute CSV carries each group's choice as `group_per_product` (`true` = a group a product chooses, `false` = on every product); a file without that column, or a blank cell, keeps the current choice. On **Catalog → Attributes → (group)**, **Hide on product form** folds the group away on the product form; its values are kept when the product is saved. Attribute CSV (`export:attributes` / `import:attributes`) carries it as `group_hidden` (`true` / `false`, PR-2133); a file without that column, or a blank cell, keeps each group's current setting. An optional select now offers an empty choice (—), so saving a product no longer stores the first option by accident. A select may be created without options and accepts no value until you add some. **Option labels (PR-1948):** each select option has a **value** (what products store and what filter links use; it may contain commas) and a **label** shoppers see, optionally one per store language (`pl`, `de`, …). The shop shows the label in the visitor's language, else the default label, else the value: on the product page, in layered navigation and in advanced search. On **Catalog → Attributes → (attribute)**, a select lists its options as rows (PR-1948b): **Value**, **Default label**, and one **Label** column per store language. The arrows move a row up or down (the product form lists the options in this order), the red × removes it, and the + below the table adds a row. Empty rows are skipped on save; a value used twice, or a label without a value, is marked on its row and nothing is saved. A label for a language no store offers is refused. When you remove a language from a store, its column disappears, but labels already saved for it are kept. Cached pages show new labels after the page cache is cleared or expires. Attribute CSV (`export:attributes` / `import:attributes`) carries the labels in the `options` cell (PR-1948c): options separated by `|`, each one `value::default label::pl=label::de=label`, for example `vinyl|books, magazines::Books and magazines::pl=Książki i czasopisma`. Edit the exported file rather than writing one by hand: an import replaces all attributes with those in the file. An option given only as its value keeps the labels it has in the shop, and files in the old comma format still import.

### Change attributes on many products

**Products** lists 20 products per page (50, 100 or 200 with **Per page**), newest first; the pager below the table shows how many products match and has **First**, **Previous**, the page numbers, **Next** and **Last** (PR-2151b). Tick the products to change (or the header box for the whole page). Ticks stay when you move to another page, so you can pick products from several pages; the count next to **Update attributes** is the total. Leaving the Products screen clears the selection. Then click **Update attributes**. The form lists every attribute with a **Change** box. Tick **Change** next to each attribute to write and pick its value; unticked attributes stay as they are on each product. **Apply to selected** writes all values to all selected products, or nothing when one value is invalid or a product was deleted meanwhile. Values are checked like on the product form (type, allowed options, required). Up to 500 products per run; you need product edit rights. Each run leaves one entry in the audit log, and search and caches refresh per product (PR-1985). The first row of the form is **Tax class** (PR-1913j): tick **Change** and pick **Shop default**, Standard, Reduced, Zero or Digital to set the tax class of every selected product, with or without attribute changes. The next row is **Attribute group** (PR-2157b), shown when some group is one a product chooses: tick **Change** and pick a group, or **None: show every group**, to set it on every selected product. Values of the attributes the new group hides are kept.

### Attribute discovery flags

On **Catalog → Attributes**, each attribute has optional flags under **Discovery & rules**:

| Flag | Purpose |
| --- | --- |
| Use in advanced search | Include in storefront `/search` filters and `GET /api/v1/search` attribute params — PostgreSQL and Meilisearch (PR-905, PR-906); Meilisearch admin/CSV import changes sync filterable fields (PR-907, PR-908); reindex for existing product counts |
| Use in layered navigation | Include as a PLP facet candidate — chips for text and select attributes, a min/max range for number attributes, on `/products`, `/search`, and category pages. PostgreSQL computes the range. Meilisearch still lists exact values as chips (PR-904, PR-906); Meilisearch admin/CSV import changes sync filterable fields (PR-907, PR-908); reindex for existing product counts |
| Use in promotion rules | Offered in the promotion rules editor (PR-1981b) |

All flags default to off for existing attributes.

```bash
app export:categories categories.csv
app import:categories categories.csv
```

### Moderate product reviews

Open **Catalog → Reviews** at `/admin/catalog/reviews`. The list (PR-1918c):

- The list opens on pending reviews, newest first. Pick another **Status** (or *All*) or a **Rating**. Type at least two letters in **Product** (product name) or **Author** (author name) to narrow the list; it updates as you type. With customer read access (`customers.read`) the author's email is shown and **Author** matches it too. Click **Rating** or **Submitted** to sort by that column; click again to reverse. Page with the pager under the list (20, 50, 100 or 200 per page).
- The address keeps the filters, sort and page, so Back, reload and a copied link open the same view.
- With product write access (`products.write`), **Approve** or **Reject** a pending review on its row, or tick pending reviews and click **Approve selected** or **Reject selected** (up to 500 at once). Ticks stay while you page and filter; the header box ticks the page's pending reviews, and **Clear selection** drops them. Rejecting asks first: rejected reviews are hidden from the storefront.
- If one review cannot be moderated (for example someone else moderated it meanwhile), nothing is changed and the message names it.

The **Reviews** panel on a product edit page shows how many reviews are approved and pending, the latest five, and a link to the list for that product only.

### Import and export catalog data

Shopanda includes CLI-based CSV workflows for bulk operations.

Common commands:

```bash
app import:catalog products_full.csv
app import:products products.csv
app export:products products.csv
app import:stock stock.csv
app export:stock stock.csv
app import:prices prices.csv
app export:prices prices.csv
app import:categories categories.csv
app export:categories categories.csv
```

Stock CSV `quantity` is units not yet sold, the same number as in the admin inventory form: on import the store keeps that number minus the units held by carts and unpaid orders. Export writes the same number (stock plus held units), so you can export, edit and import back.

**One file for a whole catalog** (`import:catalog`). Columns: `category_name`, `category_slug`, `name`, `slug`, `sku`, `quantity`, `price` (required), and `description`, `type`, `status`, `variant_name`, `store` (optional). Each row is one variant:

```csv
category_name,category_slug,name,slug,sku,description,type,status,variant_name,quantity,price,store
Shirts,shirts,Tee,tee,TEE-S,Cotton tee,simple,active,Small,5,12.50,
Shirts,shirts,Tee,tee,TEE-L,Cotton tee,simple,active,Large,7,"12,50",
Mugs,mugs,Mug,mug,MUG-1,,,active,,3,49.99,pl
```

- A missing category is created; an existing one (same `category_slug`) is used as is.
- Rows with the same `slug` are variants of one product. The product is put in the row's category.
- `quantity` is the stock, as in `import:stock`.
- `price` is the price in the currency of the row's store, with a dot or a comma: `12.50` or `12,50` (a comma value must be in quotes in CSV). No thousands separator (`1 200,00` and `1,200.00` are errors) and no more decimals than the currency has (none for JPY). There is no currency column. A blank price leaves the price as it is.
- `store` is a store code. Blank means the default store: the price is saved for the default store only. An unknown code is a row error. One row per SKU, so a file sets one store's price per variant; use `import:prices` for the other stores.
- Running the same file again creates nothing new: it sets the stock and prices again. Products, variants and categories that already exist are not changed (change them in the admin or with the per-entity commands).
- A bad row is reported with its line number and skipped, with the other rows of the same product; the other rows are imported.
- Attributes, downloadable files and bundle links use their own commands.

Product CSV includes create-only `status` (`draft|active|archived`) and visibility columns `visibility_catalog` / `visibility_search` / `visibility_individually` / `visibility_purchasable` (`auto|visible|hidden`). Empty cells on create mean draft / auto×4. Those fields are not updated on an existing product — a mismatch skips the whole slug. Weight columns (PR-2130): `has_weight` (`true|false`; empty → on for physical types, off for virtual and downloadable), `weight_kg` (the product weight in kg, `1,25` or `1.25`, at most 3 decimals; empty → no weight) and `variant_weight_kg` (that row's variant weight; empty → the product weight). `has_weight` and `weight_kg` must be the same on every row of a product and, like `status`, are only set when the product is created — fill in weights of existing products in the admin (**Only products missing a weight**). Attribute group (PR-2157b): `attribute_group` is the code of a group a product chooses (`apparel`; empty = none). It must be the same on every row of a product and, like `tax_class`, is only set when the product is created: a different group on an existing product skips the slug; change it on the product form or with **Update attributes**. A code that does not exist, or a group on every product, skips the slug. `variant_weight_kg` is set on every new variant. Export writes kg with a dot. A shop with **Weight unit** set to pounds (PR-2215) gets `weight_lb` and `variant_weight_lb` instead (pounds, up to 3 decimals, with a dot), and import takes either the kg or the lb columns: fill in one of the two for each weight, not both. Image columns (PR-2131): `image_url` (the featured image) and `gallery_images` (the extra images in order, URLs separated by `|`, at most 19). Each URL must be the address of an image in the media library, as shown in `/admin/media` or written by export — upload pictures there first; another address is an error and the product is not created. Like weight, the images must be the same on every row of a product and are only set when the product is created; change images of existing products in the admin product form. Related product columns (PR-2132): `upsells` and `cross_sells` — product slugs separated by `|`, in the order shown, at most 20 each, e.g. `cup|saucer`. A slug can be a product already in the shop or one further down the same file. A slug that is neither, the product's own slug or a slug listed twice is an error and the product is not created. Like weight, the lists must be the same on every row of a product and are only set when the product is created; change lists of existing products in **Related products** on the product page. If a listed product of the same file fails to import, the new product is still created without that list and the import reports it. Documents column (PR-1962c3): `documents` lists the product's PDF documents (see **Product documents**) in order, as PDF addresses of the media library separated by `|`; put `::` and a title after an address to set its title, e.g. `https://shop.example/media/uploads/…/manual.pdf::Assembly guide|https://shop.example/media/uploads/…/care.pdf`. Without a title the page shows the file name. At most 20; each address once; titles at most 200 characters and cannot contain `|` (export writes a `|` in a title as `/`). An address that is not a PDF in the media library is an error and the product is not created. Like weight, the list must be the same on every row of a product and is only set when the product is created; titles per language and documents of existing products are set in **Documents** on the product page. Export writes the column for every product. Tax class column (PR-1913j): `tax_class` is `standard`, `reduced`, `zero` or `digital` (any case); empty means the shop default. Export writes each product's class. Like weight, it must be the same on every row of a product and is only set when the product is created; another value is an error naming the allowed classes. Change the class of existing products on the product form or with **Update attributes**. Stock tracking column (PR-1982d): `track_stock` is `on` or `off` (any case); empty means the product follows **Settings → Inventory → Track stock** (see **Products without stock tracking**). Export writes each product's own choice, empty when it follows the shop. Like weight, it must be the same on every row of a product and is only set when the product is created; another value for an existing product is an error and the product is skipped. Change existing products in **Stock rules** on the product page. **Downloadable products** cannot be created as `active` via CSV (same rule as admin: at least one file must be attached first). Import them as `draft`, attach files with `import:downloadable-files`, then activate in the admin product form.

Use these when:

- migrating catalog data from another system
- updating many prices or stock levels at once
- reorganizing categories in bulk

If you are not the server operator, hand the CSV files to whoever manages the Shopanda host.

## Manage Orders

### Review incoming orders

1. Open `/admin/orders`.
2. Narrow the list (PR-1918d):
   - **Order** finds part of the order number (the id shown in the first column).
   - **Customer** finds part of the contact email, the account's email or the customer's name.
   - Both search as you type, from two characters.
   - **Status** and **Payment** keep orders in one order status or with one payment status (pending, completed, failed, refunded).
3. Click **Total**, **Status** or **Date** to sort; click again to reverse. Newest orders come first by default.
4. Page through with the pager below the table: **Per page** (20, 50, 100 or 200) on the left, how many orders match in the middle, the page buttons on the right. An empty list shows no pager. Other lists with this pager look the same (PR-2151).
5. Open an order to review details.

The Customer column shows the account's name and email, or **Guest** with the contact email. The Payment column shows the payment's own status; a dash means the order has no payment yet. The Total is the amount the customer pays, with shipping, fees and tax. Filters, sort and page stay in the address, so you can bookmark or share a view; the customer search does not, so a searched email does not stay in the browser history.

The order detail page shows:

- order ID
- order status
- customer reference
- date
- line items
- total amount
- derived payment status
- **Invoices** panel (when issued)
- **Refund** panel (when eligible)
- **Settle by hand** (pending plugin payments)

### Settle a pending plugin payment by hand (PR-2103)

A payment of a plugin payment method (invoice, bank link, wallet…) stays **pending** until the provider tells the shop. When the provider or your bank confirmed the money some other way, or the plugin was renamed or removed, settle it on the order detail page under **Settle by hand** (needs `orders.write`):

- **Mark payment paid:** enter the reference of the payment (provider or bank transaction id, up to 128 characters). The payment is completed for its stored amount and the order becomes `paid` with everything that follows (stock kept, emails, downloads, vouchers). Refused unless the order is `pending` or `confirmed` (for example already paid, cancelled or failed).
- **Mark payment failed:** optional reason (kept in the audit log). The order fails and its stock, coupon use and store credit go back.
- Only **pending** plugin payments. Manual (bank transfer) and Stripe payments are not settled here; a payment that already completed, failed or was refunded cannot be changed.
- Audit log: `payment.mark_paid` (with the reference) and `payment.mark_failed` (with the reason).

### Update order status

The admin flow supports the following progression:

- `pending` → `confirmed`
- `confirmed` → `paid`
- `pending` or `confirmed` → `cancelled`
- `pending` → `failed`

Use these transitions consistently:

- move to `confirmed` when the order is accepted for fulfillment
- move to `paid` when payment is settled
- move to `cancelled` when the order should not be fulfilled
- move to `failed` when checkout or payment did not complete successfully

Online checkout payments (manual payment, Stripe, and free orders) move the order to `paid` automatically once the payment settles. A payment that settles on a `cancelled` order does not reopen it; the server logs `order.settle_payment.order_not_payable` for follow-up.

A declined card fails the order (stock, store credit and the coupon use are given back). If the shopper then retries and the payment succeeds, the order comes back: it takes its stock and store credit again and becomes `paid` as usual. If the stock or the store credit is no longer there, the payment is refunded in full automatically and the order stays `failed`; the server logs `checkout.late_payment.refunded`. Orders with ticket/unit assignment lines are always refunded in this case. If the coupon has been used up meanwhile, the order is still revived at the price the shopper paid.

### Payment methods at checkout

Shoppers see enabled payment methods for their store and destination. Payment minimums and maximums use the goods subtotal after discounts, before shipping, fees, and store credit. Tax counts only when your prices include it: then the limit compares the prices the shopper sees (PR-1913f); otherwise the net. Manual payment instructions appear when shoppers choose the method, on the confirmation page, and in the order confirmation email. Turning off Stripe for checkout leaves refunds and webhook settlement available for existing payments.

### Shipping methods at checkout

Checkout displays enabled shipping methods for the current store and delivery country in their configured order. Store overrides can change the name or rate and can set minimum or maximum order subtotals in the store currency. Checkout checks the subtotal after discounts before reserving inventory. Existing orders keep their stored shipping charge.

The shipping page uses checkout pricing, including discounts, to estimate eligibility. If pricing or a promotion changes before confirmation, checkout refreshes the available methods. Stored shipping rate overrides apply in the store currency. 
**Managing shipping methods.** Open **Operations → Shipping**. The first section, *Shipping methods*, lists every method with a switch, its title, code and sort order. Methods whose plugin is no longer installed show a *not installed* badge and cannot be changed.

**Core shipping methods.** Three methods ship with the shop. *Flat rate* has an *Amount* and a *Price type*: *per_order* charges the amount once (the default, and what a shop had before the field existed); *per_item* charges it for every unit in the cart (a cart of 3 pieces at 5.00 costs 15.00). *Free shipping* costs nothing and is **off until you switch it on**. To offer it only above a value, set a *minimum order total* on it, and use *allowed countries* to limit where; leave flat rate enabled next to it so smaller orders still have a method. **Free shipping with no minimum and no country limit is free for every order**, so set at least one condition before you switch it on. The admin warns about this: with a store selected, switching it on without either limit asks first, and while it is on that way the method list shows a **free for every order** badge and a note. In *Edit default settings for all stores* the minimum is unknown (it is set per store), so switching it on there with no country list adds a sentence to the confirmation instead. In the shop frontend, the rates API shows methods with a minimum only when it is sent the cart subtotal (`subtotal`); checkout always enforces the minimum.

**Shipping by weight.** *Shipping by weight* is **off until you switch it on**. Its price comes from your shipping zones: open a zone, add rate tiers (weight from–to in kg, price and currency), then switch the method on. Type kg with a comma or a dot, like on the product form (`1,25` or `1.25`, up to 3 decimals); a value the shop cannot read is refused with a message, never saved as 0. The tier table shows kg the same way (`1.25`, `2`) and *no limit* for a tier with max 0. With the shop **Weight unit** set to pounds, the form and table use lb (up to 2 decimals) and the shop converts them (PR-2214). Checkout picks the zone that lists the delivery country (highest priority wins) and, in it, the tier whose weight range holds the cart weight, in the order currency. A tier with *max 0* has no upper limit; when ranges overlap, the tier with the higher *from* wins. The method is not offered when the cart weight is unknown (a product with *This item has weight* on and no weight entered), when no zone lists the country, or when no tier fits the weight or currency. Products without weight (downloads, services) do not count. Free shipping is not a zone setting: use the *Free shipping* method.

- The switch saves immediately. With a store selected in the header, it changes that store only and the row shows *store override*; without a store it changes the default for all stores. Close the editor first: switches are locked while it is open.
- **Edit** opens the settings: enabled, title, sort order, *Only these countries* (two-letter codes; empty means all countries you sell to; a code outside your shipping zones only triggers a warning), and the settings of that method.
- Minimum and maximum order total appear only with a store selected and are entered in that store's currency, for example `7,00`. Amounts are checked against the subtotal after discounts: with VAT when your prices include tax, net otherwise (PR-1913f).
- With a store selected, *Use default* next to a setting keeps the default scope's value; unchecking it saves the current value for this store, and it then no longer follows later changes to the default. Settings that exist only in the default scope are read-only in a store; use *Edit default settings for all stores* above the table to change them (*Back to this store* returns). In that mode a banner reminds you the change applies to every store without its own setting, and the on/off switch asks for confirmation. A country outside your shipping zones only triggers a warning; use *Save anyway* to keep it.
- Secrets such as API keys are never edited here. The page shows whether the environment variable is set.
- If someone else changed the same method meanwhile, your save is refused, the list reloads, and you can apply the change again. Other errors keep the form open with what you typed.

### Update shipment / tracking

On the order detail **Shipping** panel (when checkout created a shipment):

- **Mark shipped** — enter a tracking number (required) and optional provider reference; customer can receive the shipped email. Blocked when the order is `cancelled` or `failed`
- **Mark delivered** — after shipped; also blocked for cancelled/failed orders
- **Cancel shipment** — only while still pending; **irreversible** for that order (no re-ship / reopen in the product — a misclick needs database repair)

Digital orders that skipped shipping show “No shipment”. Warehouse systems can push the same transitions via the `integrationdemo` shipment-status route when that plugin is enabled.

### Issue refunds

On the order detail page, open the **Refund** section when the payment provider supports online refunds (Stripe).

- Only **full** refunds of the captured Stripe amount are supported in admin.
- If the button is disabled, read the eligibility message (wrong provider, already refunded, missing permission, etc.).
- Manual refunds outside Stripe must be recorded in your payment provider.
- A full refund (from admin or from the Stripe dashboard) ends the order's digital goods: download links stop working and voucher codes that can still be used are voided. Voucher codes already used in full stay as they are; the server logs `refund.full_refund.redeemed_vouchers` with the order id and the codes so you can follow up (a partly used code is voided and listed there too). A partial refund in the Stripe dashboard changes nothing. The order status stays as it is.

### View and download invoices

On the order detail page, the **Invoices** panel lists issued invoices for that order.

- Select **Download PDF** to save the invoice file.
- Each invoice line shows the unit price, its discount and the net amount. The invoice total equals the order total (net goods + shipping + tax) before store credit.
- Customers still receive invoice emails with PDF attachments when invoice creation is wired in your deployment.

## Sales Operations

### Returns (RMA)

1. Open **Sales → Returns** at `/admin/sales/returns`.
2. Narrow the list (PR-1918d2): **Order** finds part of the order number, **Customer email** part of the order's contact email or the account's email (both as you type, from two characters), and **Status** keeps one return status. Click **Date** to show the oldest first; newest come first by default. The pager below the table shows how many returns match; choose 20, 50, 100 or 200 per page. Filters, sort and page stay in the address; the customer search does not.
3. Open a return to review line items and status.
4. Approve, reject, or mark received/refunded according to your workflow.

A return refunds what the customer paid for the returned units, not the shelf price: the line's net amount (after discounts) shared by units, rounded to the cent. When the last units of a line come back, the refund is exactly what is left, so returning every unit refunds the full line net. The return shows this refund amount when it is requested.

The refund also gives back the VAT paid on the returned units (shared the same way). When a return brings back the last items of the order, so that the whole order has been returned, it also refunds the shipping and its VAT, once per order. A partial return refunds no shipping. Fees are not refunded. The return page in admin shows each line's refund and VAT, the shipping refund (when there is one) and the refund total.

**Refund** sends the money through the payment provider (Stripe) first; the return becomes **refunded** only when the provider has accepted it. If the provider fails, the return stays **received** and you can press **Refund** again; a retry never pays twice. A refund larger than what is left of the card payment is refused. For manual payments nothing is sent: the return is marked refunded and you return the money yourself.

When the customer paid part of the order with store credit, a return is refunded the same way: the card share goes back to the card and the store credit share goes back to the customer's store credit balance (for example, an order of 10.00 paid with 4.00 store credit and 6.00 by card: a full return gives 6.00 to the card and 4.00 as store credit). All returns of an order together give back exactly what each was paid with. The return page shows "Refunded to card" and "Refunded as store credit" once refunded. An order paid entirely with store credit is refunded entirely as store credit. A full refund of the order outside returns (order page **Issue full refund**) refunds the card payment and gives the store credit used on the order back to the customer's balance, less what refunded returns already gave back (PR-2104). A full refund made in the Stripe dashboard gives no store credit back; issue it by hand if needed.

### Payment transactions

Open **Sales → Transactions** at `/admin/sales/transactions` for a read-only ledger of payment events (useful for reconciliation and support).

Narrow the list (PR-1918d3) with **Order** (part of the order number), **Provider ref** (part of the payment provider's reference, for example a Stripe `pi_…` id) and **Method** (part of the method code, such as `stripe` or `manual`), all as you type from two characters, and **Status**. Click **Amount** or **Date** to sort; click again to reverse. Newest come first by default. The pager below the table shows how many transactions match; choose 20, 50, 100 or 200 per page. The whole view stays in the address, so you can bookmark or share it.

## Customers

### Customer profiles

Open **Customers → Customers** at `/admin/customers` to browse accounts and open a profile (click the name). The list (PR-1997b):

- Newest accounts come first. Type in the **Name** or **Email** filter to narrow the list (it updates as you type). Click **Status**, **Verified** or **Created** to sort by that column; click again to reverse. Page with the pager below the table: **Per page** (20, 50, 100 or 200) on the left, the row count in the middle, and **First**, **Previous**, the page numbers, **Next** and **Last** on the right (PR-2151b).
- With customer write access (`customers.write`), tick customers to change them together. Ticks stay while you page and filter; the bar under the list counts them, and **Clear selection** drops them. The header box ticks the whole page.
- **Change customers** opens a form. Tick **Change** next to **Status** (*Active* / *Disabled*) and/or **Email verified** (*Verified* / *Not verified*), pick the value and click **Apply to selected** (up to 500 at once). Disabling asks first: disabled customers are signed out at once and cannot sign in. *Verified* sends no email, and a customer who was already verified keeps the date. Customers that already had the setting are counted, not changed.
- If one customer cannot be changed, nothing is changed and the message names it. Accounts with an admin role are marked **Admin user** and cannot be ticked: change them under **Settings → Users & Roles**.

### Store credit

On a customer detail page, use the **Store Credit** panel to view balance and issue credit in the selected currency (PR-611). Enter the amount with that currency's decimals: `25.00` EUR, `1000` JPY, `1.250` KWD (PR-2204; before, a yen amount was taken 100 times too large). Amounts across the admin show the currency's own decimals in your browser's format.

Select a currency in the header switcher if the panel asks for one. Store credit covers goods, shipping, and fees. A checkout with VAT still needs a payment method for the tax.

### Customer groups (B2B)

**Requires the B2B plugin and a valid license.** Enable `plugins.b2b` and set `plugins.b2b.license_key` in configuration. See `plugins/b2b/README.md`.

When licensed:

1. Open **Customers → Groups** at `/admin/customers/groups`.
2. Create groups and assign members.
3. Group-specific variant prices use the B2B group price API (documented in the B2B plugin README).

Without a license, the groups screen shows setup instructions instead of the grid.

## Marketing

### Promotions and coupons

- **Promotions** (`/admin/marketing/promotions`): create catalog or cart promotions using templates (percentage, tiered quantity, buy-X-get-Y, fixed cart discount) or the **Advanced JSON** tab for power users.
- **Finding promotions (PR-1918e):** the list searches the **Name** as you type (from two characters). **Status** keeps active or inactive ones. **When** keeps those running now (**Current**: started, or no start, and not ended), those that start later (**Scheduled**), or those that have ended (**Expired**); this is the date window only, whatever the Status. Click **Name**, **Starts** or **Ends** to sort; click again to reverse. Newest come first by default. A promotion without a start shows "Now" and sorts first by start; one without an end shows "Never" and sorts last by end. The pager shows how many match; choose 20, 50, 100 or 200 per page. The view stays in the address.
- **Activate or deactivate many at once (PR-1918e):** tick promotions (the ticks stay when you change page or filters; the header box ticks the page), then **Activate selected** or **Deactivate selected**. Deactivating asks first, because those discounts stop at once. Either all ticked promotions change or none do; a promotion that was deleted meanwhile is named in the message. Needs product write access.
- **Stacking:** several promotions can apply to the same line or cart. They run in priority order (lower number first). Each one is taken from what is left after the earlier ones, so percentages compound and the total discount never exceeds the line or cart value. Example: two 60% catalog promotions on a 10.00 line give 6.00 + 2.40 = 8.40 off (1.60 left), not 12.00. Two fixed 7.00 promotions on a 10.00 line give 7.00 + 3.00. Cart promotions work the same way on the cart value after line discounts.
- **Minimum cart total** is checked against the cart value after line (catalog) discounts, before any cart promotion.
- **Rules editor (PR-1981b):** pick **Rules editor (any conditions)** in Template. Name, type and discount are the usual fields. Under **Conditions** choose "all" or "any" and "true" or "false", then add conditions from the list (cart, product in the cart line) or a **Group of conditions** to nest; each condition has its own operator and value (lists of categories and stores to pick from; products by search — type part of a name, slug or SKU and click a match, **Remove** takes one off; weekdays as boxes, starting on the shop's **First day of the week** from **Settings → Localization → Regional settings** (PR-2216; the saved rule does not change); amounts in minor units with a currency). **Cart lines matching…** counts lines or items that meet their own conditions (e.g. at least 2 items of category Shoes). Tick **Only cart lines matching these conditions** to limit the discount to some lines. A template's condition is carried over when you switch to the rules editor; **Advanced JSON** shows the same rules as JSON. Only attributes with **Use in promotion rules** are offered. The product search covers the whole catalogue (PR-2112b) and needs product read access; saved products are shown by name.
- **Rules tree (PR-1981):** in **Advanced JSON** the conditions can be a tree instead of one condition. A group is `{"type":"combine","aggregator":"all"|"any","value":true|false,"conditions":[…]}` ("all/any of these are true/false"); groups nest. Conditions: cart subtotal (needs a currency), total quantity, product SKU, product, category (subcategories count), product attribute (`key` = attribute code), line quantity, customer signed in, date, weekday, time of day, store, currency. Date, weekday and time of day are in the shop time zone (below). A product condition at the top means "at least one line"; to require several things of the same line, or N lines / N items, use `{"type":"cart_lines","measure":"lines"|"quantity","operator":"gte","count":N,"conditions":[…]}`. The action may add `"apply_to"` (a group): a catalog promotion then discounts only matching lines; a cart promotion takes its percentage or fixed amount from the matching lines' value, and the discount lowers the VAT base of those lines only (PR-2101). Example — 10% off shoes when the cart is at least 100.00 EUR: conditions `{"type":"combine","conditions":[{"type":"cart_subtotal","operator":"gte","value":10000,"currency":"EUR"}]}`, actions `{"type":"percentage","percentage":10,"apply_to":{"type":"combine","conditions":[{"type":"product_category","operator":"in","value":["<shoes category id>"]}]}}`. Promotions saved before keep working as they are.
- **Time zone (PR-2105, PR-2210):** the date, day of the week and time of day conditions use the time zone of the cart's store, set under **Settings → Localization → Regional settings** (default `Europe/Warsaw`; an IANA name such as `Europe/Berlin`). A store without its own time zone uses the shop one. A rule "from 00:00" starts at midnight in that zone, summer and winter time included, so one weekend promotion starts at local midnight in each store. The promotion's own **Start at** / **End at** are entered and shown in the shop time zone (PR-2212): "2026-07-01T00:00" starts at midnight there, for every store.
- **Currency:** a fixed amount and a minimum cart total need a currency (e.g. EUR). The promotion then applies only to carts in that currency; a 10.00 EUR promotion does nothing in a JPY cart. Promotions saved before this rule have no currency and do not apply until you edit them and set one.
- **Coupons** (`/admin/marketing/coupons`): attach coupon codes to promotions. A coupon works with a catalog or a cart promotion that is marked coupon-bound and is active. Codes are stored in upper case; shoppers can type them in any case, with or without surrounding spaces ("save10" finds "SAVE10"). A code that differs from an existing one only by case is refused. A coupon applied to the cart is also used when checkout re-prices the cart. **Usage limit:** one use is counted for each order placed with the coupon (0 = unlimited). When the limit is reached, checkout with that coupon is refused ("coupon is no longer available") and no order is created. An order that fails (payment declined or checkout not completed) gives its use back. Editing a coupon does not reset its usage count.
- **Finding coupons (PR-1918e2):** the list searches the **Code** as you type (from two characters, any case). **Status** keeps active or inactive ones. Click **Uses** or **Created** to sort; click again to reverse. Newest come first by default. Each row shows its promotion and uses as "used / limit" (∞ = no limit). The pager shows how many match; choose 20, 50, 100 or 200 per page. The view stays in the address.
- **Activate, deactivate or delete many at once (PR-1918e2):** tick coupons (the ticks stay when you change page or filters; the header box ticks the page), then **Activate selected**, **Deactivate selected** or **Delete selected**. Deactivating and deleting ask first: shoppers can no longer use those codes. Deleting cannot be undone; orders already placed keep the code they used. Either all ticked coupons change or none do; a coupon that was deleted meanwhile is named in the message. Needs product write access.
- Discounts reach the order: each order line keeps its discount (cart discounts are shared across lines by value), and the shopper pays the discounted amount plus VAT on it. The order view, confirmation email and invoice show subtotal, discount, shipping, tax and total.
- Fees added by a plugin's pricing step (for example a handling fee shown in the cart) are charged on the order. The order view, confirmation email and account page show a "Fees" row; the invoice has a "Fees" line. Fees carry no VAT unless the plugin adds it. Store credit can pay for fees. A return does not refund fees.
- **Vouchers** (`/admin/marketing/vouchers`): staff register for codes issued from paid **virtual** products with voucher settings enabled. Redeem, unredeem, and PDF. Not a cart discount and not store credit.
- **Finding vouchers (PR-1918e3):** type a **Code** (dashes and case do not matter, so a whole code finds its voucher; part of a code finds every match) or part of the **Buyer email** (the order's contact email or the customer account's email). Both search as you type, from two characters. **Status** keeps issued, partially redeemed, redeemed or void codes. Click **Left** (redemptions left; a void code has none) or **Issued** to sort; click again to reverse. Newest come first by default. Each row shows its uses ("used / allowed"), the buyer, a link to the order, and the actions. The pager shows how many match; choose 20, 50, 100 or 200 per page. Status, sort and page stay in the address; the code and email do not, so a code that can still be used never lands in the browser history. There are no batch actions; codes are still voided by refunds and approved returns.
- **Order page vouchers (PR-1918e3):** the Vouchers panel on an order now lists that order's codes; it used to stay empty.

### Abandoned cart recovery

Open **Marketing → Abandoned Cart** at `/admin/marketing/abandoned-cart` to enable or disable recovery emails and set the delay (hours) before the first reminder is sent. Configure SMTP under **Settings → General** so emails can be delivered.

### Recommendations

Open **Marketing → Recommendations** at `/admin/marketing/recommendations`. **Show similar products on the product page** is on by default. The block lists up to 8 products from the product's categories, the deepest category first; inside a category, products that share more attribute values with the product (same brand, same color, …) come first. The product itself, products hidden from the catalog, and products that cannot be bought are left out. A product without a category shows no block. Saving the switch refreshes cached product pages.

**Show upsells on the product page** and **Show cross-sells in the cart** are on by default. You pick both per product: open the product (`/admin/products/<id>`), go to **Related products**, type part of a product name, slug or SKU under **Upsells** or **Cross-sells**, click a result to add it, use the arrows to set the order, **Remove** to drop one, then **Save related products**. Up to 20 per list. The search runs on the server over the whole catalogue (draft products included) and shows the first 20 matches, newest first; type more of the name to narrow it. Upsells show on that product's page under "You may also like". Cross-sells show in the cart under "Complete your order": the cross-sells of every product in the cart, in cart order, without products already in the cart. Both show at most 8 products and leave out hidden and not purchasable ones; a draft product can stay on a list and shows once it is active. Deleting a product removes it from every list. Product CSV carries both lists for new products (`upsells` and `cross_sells`, see **Product CSV** below); change lists of existing products here.

## Content and Storefront

### Pages, navigation, and blocks

- **Pages** (`/admin/content/pages`): CMS pages for legal text, landing pages, etc. `shopanda seed` can insert About, Privacy, Terms, and Imprint inactive, plus matching footer links. Mark the page **Active** before its footer link appears. Page content is HTML. Headings, paragraphs, lists, quotes, links, images, tables and code are kept; inline styles, forms, embedded frames, scripts and SVG are removed when you save (and never shown on the storefront). The saved page shows what shoppers will see. The same applies to the body of a rich-text block.
- **Editing page and block text (PR-1960c):** the page **Body** and a rich-text block's **Body** are edited with a formatting toolbar: **Paragraph**, **Heading 2**, **Heading 3**, **Bold**, **Italic**, **Bulleted list**, **Numbered list**, **Quote**, **Link**, **Image**, **Clear formatting**, **Undo**, **Redo** and **HTML**. A highlighted button shows the format where the cursor is. **Link** (or Ctrl+K) asks for the address; a bare `example.com` becomes `https://example.com`, a path such as `/pages/about` stays as it is, and other kinds of address (for example `javascript:`) are refused. Tick **Open in a new tab** if needed; **Remove link** takes the link off. **Image** opens the media library; pick an image and describe it in **Alt text** (required, for people who cannot see it). Images from your own shop are inserted as a path; an image from another site must be https, otherwise the editor says so, because the page would drop it. **HTML** shows the code for tables or other markup the toolbar does not offer; click it again to return. Pasted text keeps only what the page would keep. The toolbar works from the keyboard: Tab reaches it, the arrow keys, Home and End move between buttons, Enter or Space presses one; Ctrl+B, Ctrl+I, Ctrl+Z and Ctrl+Y work in the text. Opening a page and saving it without changes leaves its HTML exactly as it was. A rich-text block cannot be saved empty. If the editor cannot load, the plain HTML box is shown instead.
- **Finding and publishing pages (PR-1918f):** type part of the **Title** or the **Slug**; the list updates as you type, from two characters. **Status** keeps published or draft pages. Click **Title** or **Updated** to sort; click again to reverse. The most recently updated pages come first by default. The pager shows how many match; choose 20, 50, 100 or 200 per page. The filters, sort and page stay in the address, so a link or Back brings the same view. To publish or unpublish many at once, tick pages (the ticks stay when you change page or filters; the header box ticks the page), then **Publish selected** or **Unpublish selected**. Unpublishing asks first: those pages go offline at once and their links stop working. Either all ticked pages change or none do; a page deleted meanwhile is named in the message. Storefront links and cached pages follow, as when you save one page. Needs content write access.
- **Email Templates** (`/admin/content/email-templates`): save, delete, preview, and test send always use the **default** store, including when the header switcher shows another store. The screen says so. Writable templates are order confirmation, order shipped, invoice created, and cart recovery. Password reset, claim, and voucher stay on the file or builtin. A blank locale replaces the file for every locale that has no row of its own. A locale row is used only for that locale. The default emails follow the order's language when a language pack for it is installed; a saved text can use `{{ t "…" }}` the same way. The order confirmation file shows manual payment instructions (`{{range .Data.PaymentInstructions}}`, one paragraph each) when the order was paid that way. A saved body replaces the file, so keep that range if the email should still include them. If a saved body fails while a real email is rendered, that send fails until the row is deleted. Test send is SMTP from the web process: it does not use the worker, and the invoice test omits the PDF.
- **Storefront Wording** (`/admin/content/wording`): change any built-in text (buttons, labels, messages, email and invoice wording) in a language your stores offer. Pick the language, find the text with the search box, type your own and **Save**. **Reset** goes back to the language pack. Your text replaces the pack's and the theme's in every store with that language. Pages in that language show it at once; emails and other servers within a minute. Keep the placeholders in braces (`{name}`, `{count}`): a save without them, or with ones that are not in the original, is refused with the reason. Texts with a count (`{count} item`) need one field per form the language uses (Polish: one, few, many, other). **Show → Not translated** lists texts the language pack does not translate yet (they show in English). Under the list, jump to any page (**First**, **Last** or a page number) and choose 20, 50, 100 or 200 texts per page (PR-1918h). Needs content permissions (view with read, change with write).
- **Navigation** (`/admin/content/navigation`): edit the header and footer menus. Add links from the page list, the category list, or a custom URL. The first choice under Categories is the categories page itself (`/categories`); the categories below the divider are individual ones. The header shows that menu only; it does not add every category beside it. Put a category in the top nav by adding it here. The storefront footer renders the **footer** menu as links, plus the legal name, general address, phone, and imprint tax IDs from **Settings → Store Information**. An empty footer menu omits that column. Mark the linked page **Active** before the link appears. An inactive menu item, and a child of an inactive item, stay off the footer.
  - **Arrange the menu:** drag a row by its handle (⋮) to reorder it. Drop it on the top or bottom edge of another row to place it before or after; drop it on the middle to nest it under that row. The arrow buttons do the same from the keyboard: up, down, right (**Move in**, under the row above) and left (**Move out**, after its parent). Click **Save menu** to keep the change. With the full-page cache on, saving the header or the footer menu clears the cached pages that show it, so shoppers see the new menu on their next page load.
  - **Show category tree:** a category item and the **Categories** link (`/categories`) have this checkbox. When it is on, the storefront lists, up to 3 levels deep and in the category order from **Catalog → Categories**: under a category item, that category's subcategories; under the Categories link, every category. A category without a slug is skipped.
  - **Tree or your own sub-items, never both (PR-2154):** with the tree on, nothing can be nested under that link; with items nested under it, the checkbox is greyed out until you move them out. Under a category item or the Categories link (tree off) you can nest categories only; a page or custom link dropped there is refused with a message saying why, and Save menu refuses it too. A menu saved before this rule with both keeps showing both (a subcategory added by hand and in the tree shows once) and warns you on the link; save it again only after turning the tree off or moving the nested items out. On desktop a nested menu opens on hover or keyboard focus. On a touch tablet the first tap on the parent opens its menu and a second tap opens the parent page; a tap elsewhere closes it. On phones it is an indented list.
- **Blocks** (`/admin/content/blocks`): reusable content sections; use **Home page blocks** from the blocks grid to manage homepage placements.
- **Finding and switching blocks (PR-1918f2):** type part of the **Title**; the list updates as you type, from two characters. **Type** keeps hero, rich text or product carousel blocks; **Status** keeps active or inactive ones. Click **Title** or **Updated** to sort; click again to reverse. The most recently updated blocks come first by default. The pager shows how many match; choose 20, 50, 100 or 200 per page. The filters, sort and page stay in the address. To switch many at once, tick blocks (the ticks stay when you change page or filters; the header box ticks the page), then **Activate selected** or **Deactivate selected**. Deactivating asks first: those blocks disappear from every page that shows them. Either all ticked blocks change or none do; a block deleted meanwhile is named in the message. As when you save one block, pages already in the full-page cache can keep the old blocks until they expire or the cache is cleared (Operations → Cache). Needs content write access.
- **Media** (`/admin/media`): shared asset library.

### Admin layout

- **Collapse the menu:** “Collapse menu” at the bottom of the sidebar folds it to icons (hover or focus an icon for its name). The choice stays per browser. Tablets start folded; phones use the Menu button.
- **Menu groups:** only the group of the current page is open; click a group name to open or close it. Opened groups stay open per browser.
- **Store, language, and currency:** one button in the top bar (“Store · language · currency”) opens the three selects. What you pick there decides which store override or translation you edit.

### Storefront color scheme

The default theme follows the shopper’s system light or dark setting. Shoppers can switch it with the moon/sun button in the header (System → Light → Dark); the choice stays in their browser and does not affect page caching. A child theme that changes colors should also set its dark values (see [THEME_SLOTS.md — Design tokens](THEME_SLOTS.md#design-tokens-default-theme)).

## Operations

### Inventory

Open **Operations → Inventory** at `/admin/operations/inventory` to view and set stock per variant in a grid (PR-1972c):

- **On hand** is every unit not yet sold, including reserved ones; **Reserved** is the units held by open checkouts and unpaid orders; **Available** is what customers can buy. **Status** is *in stock*, *low stock* (below the low stock threshold shown under the grid), *out of stock*, *backorder*, or *not tracked* for a product whose stock is not counted (see [Products without stock tracking](#products-without-stock-tracking)).
- Type in the **SKU** or **Product** filter to narrow the list (it updates as you type; Product also matches the variant name), or pick a **Status**. Click a column header to sort by it; click it again to reverse. Page with the pager below the table: **Per page** (20, 50, 100 or 200) on the left, the row count in the middle, and **First**, **Previous**, the page numbers, **Next** and **Last** on the right (PR-2151b).
- Change the on hand of any rows on the page. A changed number is highlighted and marked **Unsaved**; **↺** or Escape puts back the number that was loaded, and so does leaving it empty. The number must be a whole number, 0 or more.
- **Save changes** saves them all at once; **Discard** drops them. If a row cannot be saved, nothing is saved and that row shows why.
- If an order was paid or someone else saved stock for a row after you opened the page, that row shows its new on hand and nothing is saved. Your number stays in the field: check it, then click **Save changes** again to keep it.
- With unsaved changes, changing page, page size, filter or sort asks you to save or discard first (or stay). Leaving the screen also asks.

### Backorders

By default a product with no stock cannot be bought. To keep selling at zero stock, open **Settings → Inventory** (`/admin/settings/inventory`) and set **Backorders** to *Allow*. Each product can follow that setting or choose its own in the **Stock rules** section of the product page (*Use shop setting*, *Allow*, *Refuse*), with an optional **Backorder limit**: the most units the stock may go below zero, per variant (empty = no limit).

- On the product page and in the cart the shopper sees **Available on backorder**, and Add to cart stays on.
- Stock then goes below zero. In **Operations → Inventory** a negative number is marked *owed*: units sold that you still have to deliver. When new stock arrives, enter the units received minus the units owed.
- The order line shows how many units were sold on backorder.
- Listing and search cards show the same **Available on backorder** badge.
- Not covered: bundles with dynamic stock (their components are never backordered).

### Products without stock tracking

Some products have no practical stock limit: made to order, drop-shipped, or vouchers and downloads you never run out of. Set **Stock rules → Track stock** on the product page to *Don't track stock* (or *Use shop setting* and untick **Settings → Inventory → Track stock** to make that the default; ticked by default). Any product with its own stock can use it: simple, virtual, downloadable, configurable and bundles with fixed stock. Grouped products and bundles with dynamic stock follow their parts.

- The product is always for sale: shoppers see it in stock on its page, in listings and in search, with no backorder note and no **Notify me** form. Shoppers who were waiting get their back-in-stock email.
- Checkout does not reserve or reduce its stock, and a return does not add it back. The backorder and *When out of stock* settings do not apply.
- In a bundle with dynamic stock, a part without tracking does not limit how many bundles can be sold.
- The stock quantity stays as it was. Before you turn tracking back on, set the real quantity in **Operations → Inventory**.
- In **Operations → Inventory** these variants show **not tracked** as their status, linked to the product. Pick **Not tracked** in the Status filter to list them; *Low stock*, *Out of stock*, *Backorder* and *In stock* leave them out. The dashboard's low-stock count skips them too. Their on hand can still be edited, so you can set the real quantity before tracking is back on.
- With Meilisearch search, run a search reindex after changing the shop setting. A product's own change updates search by itself.
- Product CSV has a `track_stock` column for new products (see **Import and export catalog data** above).

### Products with no stock

**Settings → Inventory → Products with no stock** chooses how a product with nothing to sell is shown:

- *Show as out of stock* (default): listed with an **Out of stock** badge.
- *Show with quantity 0*: listed with **0 in stock**.
- *Hide*: left out of category pages, search (including suggestions) and product blocks. The product page itself still opens and says **Out of stock**. It comes back as soon as it has stock.

Each product can follow the shop or choose its own in **Stock rules → When out of stock**. A product that allows backorders is never hidden. Grouped, virtual and downloadable products are never hidden. With Meilisearch search, run a search reindex after changing the shop setting.

**Settings → Inventory → “In stock only” filter** (PR-1983c) sets the **In stock only** chip on category, search and product list pages:

- *Show, off until the shopper turns it on* (default): every product is listed until the shopper picks the chip.
- *Show, on until the shopper turns it off*: listings start with only products shoppers can buy now. A shopper who turns it off sees every product, and the choice stays while they browse (the address carries `in_stock=0`).
- *Hide*: no chip; listings show every product, as before.

Products that sell only on backorder count as not in stock for this filter. Cached listing pages are refreshed when you save.

### Finding products by stock

The **Stock** select above **Catalog → Products** (PR-1983d) lists products in one state, drafts included:

- *In stock*: something to sell now (a bundle with dynamic stock when its parts make at least one).
- *Out of stock*: nothing to sell, and backorders refused or at their limit.
- *On backorder*: nothing in stock, but still for sale on backorder.
- *Not tracked*: stock is not counted (see **Products without stock tracking**).

Each product's own **Stock rules** come first, then **Settings → Inventory**. Grouped products have no stock of their own, so they appear only under *All*. It combines with **Only products missing a weight**. For quantities per variant, use **Operations → Inventory**.

### Back-in-stock alerts

Turn on **Settings → Inventory → Back-in-stock alerts** (off by default). A product with no stock that does not sell on backorder then shows a **Notify me** form on its page:

- A signed-in shopper clicks **Notify me**; the alert uses the account email.
- A guest gives an email address and ticks the consent text. They get an email with a confirmation link (valid 48 hours). The alert starts only after they confirm.

When the product has stock again, each confirmed shopper gets one email with a link to the product, and the alert ends. Every email has an unsubscribe link. Stock changes made in the admin, order cancellations and returns send within a minute or so; stock imports and ERP sync are picked up by a check every 15 minutes.

Each product can follow the shop or turn alerts off in **Stock rules → Back-in-stock alert**. The same section shows how many shoppers are waiting (and how many have not confirmed yet). Turning alerts off hides the form; shoppers who already signed up still get their email.

The emails use the name, logo and address of the store where the shopper signed up, and the language of the page they signed up on (else that store's language). The email text is editable under **Content → Email templates → Back in stock**, per store and language. If an edited text drops the unsubscribe link, the shop adds one at the bottom. One address can sign up five times an hour at most.

**Customers → Back in stock** lists every sign-up, newest first: when, the address (with the account's name and a link if the shopper was signed in), the product, and the last step (pending, confirmed, notified or unsubscribed, with its date). PR-1918c2:

- Type at least two letters in **Email** (any part of the address), **Customer** (the account's name) or **Product or SKU** to narrow the list; it updates as you type. Pick a **Status**. Click **Signed up** to show the oldest first; click again for the newest. Page with the pager under the list (20, 50, 100 or 200 per page). The address bar keeps the status, product, sort and page (not the email or customer search), so Back and reload return to the same view.
- **Export CSV** downloads every sign-up that matches the filters, including the consent text the shopper accepted — for example to answer a shopper who asks what data you hold. Tick sign-ups (ticks stay while you page and filter; the header box ticks the page) and click **Export selected** for just those.
- With customer write access (`customers.write`), **Unsubscribe selected** cancels the ticked sign-ups (up to 500 at once), the same as the shopper's unsubscribe link; it asks first. Only pending or confirmed sign-ups can be unsubscribed: if a ticked one was already notified or unsubscribed, nothing is changed and the message names it.

You need customer access (`customers.read`) to open the page; each view, export and unsubscribe is recorded in the audit log without the searched address or name.

### Shipping and compliance

Open **Operations → Shipping** at `/admin/operations/shipping` to configure:

- countries you sell to, as shipping zones. Checkout and saved addresses list only the countries on active zones. A shop with no zones is given a default zone (Germany, France, Italy, the Netherlands, Spain, and the United States) until you edit it. Add Poland as `PL`
- shipping rates on those zones
- tax defaults
- EU compliance toggles (Omnibus, WEEE, EPR, GPSR, OSS export helpers). The OSS report *from* and *to* are whole days in the shop time zone (or the selected store's); with no dates it covers the current quarter so far (PR-2212).

The shipping rate the shopper picks is charged on the order with VAT at the order's main rate. When your prices include tax, the rate you enter also includes its VAT (a 12,30 rate costs the shopper 12,30); otherwise VAT is added on top (PR-1913f). The main rate is the VAT rate of the products with the highest value in the cart (a tie takes the higher rate). The order total, the charge, the invoice (a "Shipping" line) and the confirmation email all include shipping and its VAT. Store credit can pay for shipping. Orders that contain only virtual or downloadable products have no shipping charge.

### Payment methods and display

Open **Operations → Payments** at `/admin/operations/payments`. The first section, *Payment methods*, works like *Shipping methods* (see *Managing shipping methods* above): a switch per method, *Edit* for title, sort order, countries, minimum and maximum order total (with a store selected), and the method's own settings, with *Use default* per store and *Edit default settings for all stores*.

- **Bank transfer / manual payment:** the *Instructions* text shoppers see at checkout, on the confirmation page, and in the order confirmation email is a multi-line field here. The email uses the default store's text, the same store as email templates. Changing the text later changes the next email; it does not rewrite an email already sent.
- **Card payments (Stripe):** the switch controls whether shoppers can choose Stripe at checkout. The page shows whether the secret key and webhook secret are set in the server environment (and which variable) but never lets you type them. Stripe must still be installed and keyed by your technical operator; turning it off here keeps refunds and webhook settlement working for existing payments.
- A method that is not installed shows *not installed* and cannot be changed. A secret that is not set is flagged in the form; fix it in the server environment before turning the method on.
- If you switch off every payment method for a store, shoppers see "No payment method is available for this cart right now" at checkout and cannot order. Keep at least one on.
- Online refunds from the order page depend on Stripe being installed and keyed in the server environment, not on the checkout switch.

Below that, *Currency & Display* sets the default currency. Prices on the storefront, in emails and on invoices are formatted for the store's language and country (`$1,234.50` for English and US, `1234,50 zł` for Polish and Poland); there is no separate display format. The former *Display Format* field had no effect and was removed in PR-2202. An invoice keeps the format it was issued with. Dates on account order and return pages, the invoice PDF and the voucher PDF follow the same language and country: `12/15/2026` for English and US, `15/12/2026` for other English countries, `15.12.2026` for Polish and German, `2026-12-15` for other languages. The day is counted in the store time zone, so an order placed at 00:30 in Warsaw shows that day, not the day before (PR-2211); the voucher PDF downloaded from the admin keeps `2026-12-15`. Under **Settings → Localization → Regional settings**, a *Format locale* such as `en-GB` replaces the language and country for prices and dates on the storefront, in emails and on new invoices. The invoice is dated in the shop time zone, whichever store sold, and keeps the time zone and format it was issued with; invoices issued before PR-2211 keep their UTC date. Payment **provider credentials** (Stripe keys, etc.) remain deployment-level configuration—coordinate with your technical operator.

### Jobs

Open **Operations → Jobs** at `/admin/operations/jobs` to see every background job (order emails, cache cleanup, reservation expiry, and similar), 20 a page (50, 100 or 200 with **Per page**), newest first. Type at least two characters of a job id in **Job ID** to narrow the list (paste a whole id to find one job); **Type** lists the job types in the queue and **Status** keeps one status. Click any column header to sort, and again to reverse. The list has no total, so the pager shows **First**, **Previous** and **Next**. The filters and page stay in the address, so a reload or a shared link opens the same view. Click a job's id for its full detail, including the last error message if it failed.

A `failed` job has a **Retry** action; a `pending` job has a **Cancel** action. To retry many, tick the failed jobs (the ticks stay when you change page or filter; the header box ticks the failed jobs on the page) and click **Retry selected**. It is all or nothing: if a ticked job is no longer failed (another retry got there first) or is gone, nothing is retried and the message names it. Each job then runs again with its full number of tries, as a single **Retry** does.

### Schedules

Open **Operations → Schedules** at `/admin/operations/schedules` to see every recurring background task — its schedule, next run time, and whether it's currently enabled. **Trigger now** runs a task immediately (asks for confirmation, since this is real work, not a preview) — useful for testing without waiting for the next tick. **Enable**/**Disable** toggles whether a task keeps firing on its own schedule; disabling doesn't affect a manual trigger.

### Reindexing the catalog

Open **Operations → Search** at `/admin/operations/search` to trigger and track search reindexing without any API calls.

Pick a **Scope**:

- **All** — reindexes the whole catalog; also what nightly/manual full reindexes use.
- **Products** — enter one or more product IDs (comma-separated). A single ID indexes immediately — the result appears inline, nothing to wait for. More than one ID queues a background run instead.
- **Categories** — same shape as Products, one category ID indexes immediately, more than one queues a run.
- **Changed since** — pick a date/time; reindexes whatever changed at or after it. Always queued.

A queued run (**Products**/**Categories** with multiple IDs, **Changed since**, or **All**) shows a live progress bar — updated automatically until it reaches **Completed** or **Failed**, no page refresh needed. A large *resolved* partial request (more of the catalog than a configured efficiency threshold, once a category/since scope is resolved to concrete product IDs) is silently upgraded to a full scan — the **Run history** table below the progress bar shows what actually ran, not just what was requested, so this is visible after the fact even if you picked a narrower scope.

**Run history** lists past reindex runs (scope, status, progress, start/finish time) — read-only, for checking what's already run without triggering anything new. It shows 20 runs a page (50, 100 or 200 with **Per page**), newest first, with the total. Type at least two characters of a run id in **Run ID** to narrow the list; **Scope** keeps whole-catalog or partial runs (the scope column also says what was asked for, such as categories or changed since) and **Status** keeps one status. Click **Status**, **Started** or **Finished** to sort, and again to reverse; a run still in progress has no finish time and comes last when sorting by finish time, oldest first. The filters and page stay in the address, so a reload or a shared link opens the same view. A failed run shows its last error under the status.

For a single product or category you're actively editing, skip the Search screen entirely: both the **Products** grid and the **Categories** page have a per-row **Reindex now** action that does the same immediate, synchronous reindex with one click.

This screen requires the `search.reindex` permission — by default, only the **Administrator** role has it (see [Admin users and audit](#admin-users-and-audit)).

### Cache

Open **Operations → Cache** at `/admin/operations/cache` to see occupancy and to clear entries without using the API or CLI.

**Stats** show this API process's L2 backend (key count, tag rows, memory when the backend reports it) and its L1 stores (permission catalog, storefront category nav) with hit/miss counters. Counts are occupancy, not a live hit rate. The **Full-page cache** section shows per-route hit/miss/bypass rates, backend Get errors, and an estimated pages-stored count for this process only (Prometheus is the source for historical/cluster rates — scrape `shopanda_fpc_*` including `shopanda_fpc_backend_get_errors_total`). A successful clear refreshes these numbers automatically. **Refresh stats** re-reads only this process's stats endpoint — it cannot inspect another replica's L1. Use it if a Postgres count is still marked **approximate**. L1 invalidation is in-process; TTL is the bound on how long other replicas can keep stale L1.

**Clear cache** offers four modes:

- **Tag** or **Prefix** — pick what to clear from the list (PR-1906c). **Tag** clears every stored page that showed something: a product, a category, a content page or block (find it by name; products also by SKU), a store's site identity or details, a language (pl also clears pl-PL), or a shared part such as listings, the menus, recommendations, tax display or stock rules. **Prefix** clears all full pages, one product's plugin entries, or the sign-in lockouts (which unlocks every locked account). The form shows the value it will clear before you click **Clear**, and how many entries it holds (PR-1906c2): an exact number on the Postgres cache, **about** a number on Redis (it may include entries that expired), **10000 or more** for a large prefix, or **unknown** where the cache cannot count it cheaply (a prefix on Redis). **Other value…** takes a typed value, for tags and prefixes a plugin adds. If your account cannot look up products, categories, pages or stores, use **Other value…** with the id.
- **Key** — type the start of the key (at least 3 characters) under **Find stored keys** and pick it from the list (PR-1906c2). Up to 50 keys are shown; type more of the key to narrow them. Full-page keys show their separators as ` · `; the form sends the exact key. **Type the key instead** takes a typed key; a cache that cannot list its keys shows the typed field straight away. Tag, Prefix and Key require `cache.write`.
- **All (full flush)** — the whole L2 store plus this process's L1. This requires `cache.clear_all`. The **Clear** button stays disabled until you type `CLEAR ALL` in the confirmation field — a single click is not enough. Other API replicas keep their own L1: invalidation is in-process, so TTL is the bound on cross-replica staleness, and this screen cannot flush them. The CLI cannot clear an API process's L1 either.

This screen requires `cache.read` to open. The SPA shows or hides Cache (and Clear All) from **compiled role defaults**, not from grants or revokes stored in the database — a custom role given `cache.*` in the DB still will not see this screen, and an Administrator who lost those permissions in the DB still will. The API enforces the real grants; until the admin shell reads effective permissions from `/auth/me`, treat the UI as a compiled-role map. By default only **Administrator** has the cache permissions.

## Configure the Store

### General settings

Open **Settings → General** at `/admin/settings` for:

- **Email** — SMTP host, port, credentials, sender. A test email from this page only proves SMTP from the web process. Customer mail is the queued job.
- **Media** — storage backend settings (local or S3, depending on deployment)

Store details (code, name, web address, country, languages, currency) are not here: they are on **Store Management → Stores** (PR-1971b), and Settings links there.

**What a setting applies to (PR-1971b):** settings apply to the whole shop. The line at the top of the page says which level you are editing: "You are editing the shop-wide value", or "You are editing the value for store Polska" when a store is picked in the header switcher (fields marked Store override then save for that store; the others stay shop-wide). Fields marked **Store override** can be set differently for one store; fields marked **Per language** have one value per language; unmarked fields are shop-wide and cannot be set per store. Shipping, Payments, Tax and Localization explain the marks with the same line.

**Prices in another currency (PR-1972):** the store editor on **Stores** warns when price rows are not in the store currency, with a count per currency. For the default store this includes global prices. Add to cart refuses such a price. **Move these prices to <currency>** changes only the currency code after you confirm the number of rows: the amount stays the same, no exchange rate is applied. A row is skipped when the same variant already has another price for that store (for example one already in the store currency). The result names a few skipped SKUs; fix those on the product. You need product write access. The action is in the audit log as `price.currency_relabel`.

Legal name, phone, opening hours, sales/support/general emails, and tax IDs are **Settings → Store Information** (`/admin/settings/store-information`). The four structured addresses (general, invoice, shipping origin, returns) are **Settings → Store Addresses** (`/admin/settings/store-addresses`). Invoice seller details and the storefront footer read these, not the old free-text address.

### Appearance

- **Themes** (`/admin/appearance/themes`): activate a theme for the store chosen in the admin scope. That store's storefront (its own domain) switches to the theme at once; other stores keep theirs (PR-2220). A store that never had a theme activated shows the default store's theme. With several running servers, the others pick the change up on restart.
- **Site Identity** (`/admin/appearance/site-identity`): title, tagline, logo, and favicon. An empty title keeps the store name. Logo and favicon come from the media library. The library accepts JPEG, PNG, GIF, WebP, ICO (`image/x-icon`), SVG and PDF; logo and favicon must be images. A missing logo leaves the “S” mark.

### Localization

Open **Settings → Localization** at `/admin/settings/localization` for currency display and store language management.

### Admin users and audit

- **Users & Roles** (`/admin/settings/users`): manage admin accounts and roles. The list shows every account with an admin role, sorted by email, however many customers the shop has. It needs settings access (the Admin role by default). Role **Customer** removes admin access and signs the person out (not for your own account or the last active admin).
- **Audit Log** (`/admin/settings/audit`): every change made in the admin, and every attempt that failed, with who made it and when. Use it to find out who changed a price, or why a save did not go through. Shop errors that are not admin actions are in the server log. The line under the title says how long entries are kept.
  - **Filters:** **Action** finds part of an action's name or code ("price changed", `price.`) and suggests the actions in the log; **Resource (ID or name)** finds the exact id, or part of the name of a product, category, page, promotion or content block, or of a coupon code (customers by id only); **Resource type** lists what is in the log; **Action**, **Resource** and **Admin** (part of a name or email) work as you type from two characters; **Result** keeps errors only; **From** and **To** are days in the shop time zone. **Hide views** is on by default and leaves out entries that only looked at data (opening a product, listing orders); untick it to see them. The filters stay in the address (except **Admin**), so a reload or a shared link opens the same view.
  - **List:** 20 entries a page (50, 100 or 200 with **Per page**), newest first, with the total. Click **Time**, **Admin**, **Action** or **Result** to sort, and again to reverse. The admin is shown by name and email; an admin whose account was deleted shows the stored id. Actions show their name with the code below it (actions a plugin adds show the code). The resource links to the changed product, order, page and so on while it still exists, by its name where it has one.
  - **Details:** click **Details** on a row to see the error message of a failed action, the **Request ID** and everything stored with the entry. **Copy as JSON** copies the whole entry, for a support request. With the request id, support can find the server log lines of that save (entries from before this change have none).
  - **Downloads:** **Download CSV** and **Download JSON** hold every entry the filters keep, on all pages.
- **Extension Fields** (`/admin/settings/extension-fields`, PR-866, PR-1906e): add your own fields where the shop has none, for example a warranty period on products, an engraving text kept with a cart line, or an internal supplier code. Create a field there, then fill it in where it belongs: product values in the product **Extensions** panel, variant values per row in the **Variants** panel (PR-867). Fields a plugin adds appear there too. The field form explains its choices:
  - **Type:** text, a whole number, Yes / No, or one of a list of options (fill in the options). Money is a whole number in the smallest currency unit (1999 = 19.99). Structured data (JSON) is for plugins.
  - **Options (PR-1957):** a list field shows its options as rows, like select attributes: **Value** (what is saved and what plugins read; it may contain commas), **Default label**, and one **Label** column per store language, with arrows to reorder, × to remove and + to add. Shoppers see the label in their language, else the default label, else the value: in the add-to-cart form, and on order lines on the account and confirmation pages and in the order email (in the order's language). A value used twice is marked and nothing is saved; a label for a language no store offers is refused, and labels kept for a removed language stay. Changing a value is a new value: lines saved with the old one show it as it was saved. The storefront cart page shows the label too, and the admin order view shows the label with the value after it, for example `Złoty, matowy (gold, matte)`, in the language of the browser (PR-1957b). The cart and order JSON keep `value` and add `value_label`.
  - **Scope:** Product and Variant are filled in on the product form; Customer is kept per customer account; Cart item and Order item are one line of a cart or an order, set by the shop or a plugin; the computed scopes (product page, product card, cart page, checkout page) are values a plugin works out for display.
  - **Visibility:** Public — the storefront and the public API can show it. Private — only the admin and plugins see it.
  - **Storage mode:** Stored — saved where it is entered. Computed — a plugin works it out when needed, nothing is saved, no value can be typed in. Snapshot — for cart items, copied onto the order line when the order is placed, so later changes do not alter past orders.

### Multi-store usage

Use **Store Management → Stores** at `/admin/store` for stores: it is the one place to change a store's name, web address, country, languages and currency, and a change there applies only to that store. The old Domains, Languages and Currencies screens (copies of this list) open it. Confirm which store is default before editing scope-sensitive catalog or settings.

To add a store, click **Add store** on the Stores screen. The form has these fields: code, name, domain, country, language, other languages, currency, and default. **Other languages** (PR-2230, e.g. `es, pt-BR`) are the languages shoppers may switch to besides the main one, with `?lang=` in the address or their browser setting. Any other language gets the main language: a German browser on a store with English only sees English. Leave it empty for the main language only. The Stores list shows them after the main language, e.g. `en (+ es, pt-BR)`. A saved store appears in the list and in the header store switcher. To change a store, click **Edit** on its row. After you change a store's currency, the editor opens again and warns if prices are still in the old currency.

To start a store from an existing one, click **Copy** on its row and type a new code (and optionally a name). The copy takes the store settings: country, language, currency, store information (legal name, contacts, addresses, tax IDs), site identity, email templates, shipping and payment method settings, and store-scoped settings. Prices, products, and tax rates are not copied. The copy has no domain and is not the default store. It opens in the editor so you can change the country, language, currency, or domain. Check shipping and payment minimum and maximum order totals if you change the currency.

## Integrations

Open **Integrations** at `/admin/integrations` for a summary of email, media, and plugin configuration. Follow the **Webhooks** link to manage outbound webhook endpoints at `/admin/integrations/webhooks`. Use **Inbound Idempotency** at `/admin/integrations/idempotency` to inspect ERP callback dedupe keys and preview stored replay responses (PR-864). The list shows 20 records a page (50, 100 or 200 with **Per page**), newest first. Type at least two characters in **Key** to keep the records whose key contains them (case ignored), and click **Created** to show the oldest first. The list has no total, so the pager shows **First**, **Previous** and **Next**. The filter and page stay in the address, so a reload or a shared link opens the same view. Click a key to open the record.

Outbound webhook URLs must be public **https** destinations. Private, loopback, and link-local addresses (including cloud metadata) are blocked — see [RUNBOOK.md](../../RUNBOOK.md#outbound-webhooks-ssrf).

## Day-to-Day Operations

### Suggested daily routine

1. Open the dashboard and scan low stock and recent orders.
2. Review new `pending` orders.
3. Confirm or cancel orders that need action.
4. Check **Operations → Inventory** or bulk stock CSV when many variants need updates.
5. Verify email settings after any infrastructure or credential changes.

### Process orders consistently

Use a predictable workflow for every order:

1. Review the order detail.
2. Confirm that payment and order contents look correct.
3. Move the order to `confirmed`.
4. Mark it `paid` once settlement is complete (checkout payments do this automatically).
5. Download invoice PDFs or confirm email delivery when required.
6. Fulfill outside Shopanda if your warehouse flow is external.

### Watch low stock

The dashboard exposes a low stock count. Use **Operations → Inventory** for quick adjustments, or stock CSV export/import for bulk updates.

### Handle customer inquiries

Use the order detail page as the source of truth for:

- order ID
- current status
- item list
- totals
- customer reference
- invoice and refund status

### Understand email notifications

Shopanda supports operational emails such as:

- order confirmation
- password reset
- invoice email with PDF attachment
- abandoned cart recovery (when enabled under Marketing)

**Order emails are queued.** Checkout finishes in the web process. `serve` starts an embedded consumer that sends them, and the Compose `worker` service is another consumer of the same queue. A stopped `worker` does not stop that mail while `serve` is up. See the [Deployment Guide](DEPLOYMENT.md).

Order confirmation, shipment, invoice, and cart recovery can be edited under **Content → Email Templates**. Password reset, claim, and voucher cannot. Those four saves always write the default store. A blank locale replaces the file for every locale that has no row of its own.

Amounts in these emails (`{{.Data.Total}}`, line `{{.Price}}` and the others) come already formatted for the order language and the default store's country, with the currency's own decimals: `$28.29` for English and US, `28,29 zł` for Polish and Poland, `¥1,235` for yen. Before PR-2201 order and invoice emails showed minor units (`2829 EUR`) and cart recovery `EUR 28.29`; a saved template that added its own currency code next to an amount should drop it.

If customers report missing emails:

1. confirm a consumer is running: `serve`’s embedded consumer, or the `worker` service. A site that is up on `serve` already has the embedded consumer
2. verify SMTP settings in **Settings → General**
3. a test email from **Settings → General** only proves SMTP from the web process. It does not enter the queue, so neither `serve`’s consumer nor the `worker` service sees it
4. confirm the sender address and mail credentials are still valid

A template test send is the same kind of check: SMTP in the web process. It never enters the queue, and it omits the invoice PDF.

## Current Release Notes

The embedded admin SPA now covers the day-to-day merchant workflows listed in the [Admin map](#admin-map) above. A few items remain outside the SPA or need operator coordination:

| Workflow | Where to manage |
| --- | --- |
| Bulk catalog migration | Admin grids + optional CLI CSV tools |
| Payment provider secrets | Deployment config (not in admin UI) |
| B2B customer groups | Admin UI when B2B plugin is licensed |
| Group-specific B2B prices | B2B API (see plugin README) |

That split is intentional: frequent tasks live in admin; large migrations and provider secrets stay scriptable or deployment-level.

## Roadmap and Known Gaps

Phases 4–6 delivered merchant-complete admin coverage for catalog, sales, marketing, content, operations, and settings.

| Capability | Status |
| --- | --- |
| Navigation / blocks / home placements | Shipped — PR-600–602 |
| Returns / transactions / invoices / refunds | Shipped — Phase 5–6 sales PRs |
| Bulk prices + category picker | Shipped — PR-630, PR-631 |
| Reviews + abandoned cart + promotion helper | Shipped — PR-640–642 |
| Customer groups | B2B plugin + license — PR-610 |
| Store credit | Customer detail panel — PR-611 |
| Webhooks | Integrations → Webhooks — PR-620 |
| Payment provider keys | Deployment-level (Stripe keys, etc.); on/off and texts in Operations → Payments |
| Non-English admin UI | Not available |

EU directive overview: [Compliance Reference](COMPLIANCE_EU.md).

**Tax rules (PR-1913c):** Settings → Tax (`/admin/settings/tax`) starts with the tax rules, above the rates. A tax class is a kind of goods, not a percentage: the percentage is the rate on the same page for the shipping country and that class. **Default tax class** is a choice of Standard, Reduced, Zero or Digital; each option shows the rate it gives in the store's country, or says no rate is set yet. Products whose type would use Standard use the default class instead; downloadable products stay Digital. A product with its own **Tax class** (product form, PR-1913e) uses that class instead. Choose a store in the header to set a store's own default; without a store the value is shop-wide. A store's own rate row is shown before the global one. **Prices include tax** (PR-1913g) says whether the prices you enter (products and shipping) already contain VAT. On: checkout charges the shown price and shows the VAT part inside the total ("Including VAT" on the order page and in the confirmation email). Off: VAT is added on top at checkout. New stores start with it on. Stores that existed before this release were set to off by the upgrade, so their prices did not change: if your prices are gross, choose the store in the header and tick it. Orders already placed keep their amounts. The Shipping page links here.

**Price on the product page (PR-1913d):** the product page always shows the price the shopper pays, with VAT. When "Prices include tax" is off for a store, the page adds VAT to the entered price, and the "lowest price in 30 days" line and search engine data show the same gross amount. Under the price, Settings → Tax → Tax rules has three switches, per store like the other tax rules: **Show tax rate** (on by default: "incl. 23% VAT"), **Show net price** ("100,00 zł net") and **Show tax amount** ("VAT 23,00 zł"). With both the rate and the amount on, they read as one phrase: "incl. 23% VAT (23,00 zł)" (PR-2150). A product with a price range ("From … to …") shows the rate only. The rate is the one for the store's country and the product's tax class; checkout uses the shipping country, so a shopper abroad may pay a different rate. A product with no rate for the store's country shows the entered price and no note. Product cards in categories, search and recommendation blocks follow the same rule (PR-1913h): the gross price, and the rate when **Show tax rate** is on; net price and VAT amount are only on the product page. Price filters and sorting on listings still use the prices as you entered them. The cart, mini cart and checkout show each line with VAT too (PR-1913i). When any of the three switches is on, the summary under the subtotal shows the discount (if any), Net, the VAT per rate ("VAT 23%", "VAT 8%") and "Products total"; shipping keeps its own row. The rate there is the shipping country's once the shopper has entered an address, the store country's before.

**Digital goods tax class (PR-1076, PR-1090, PR-1093):** `downloadable` products use tax class `digital`. A bundle that stays one line is also `digital` when every required component is downloadable and there is at least one. A required physical or virtual component keeps that bundle on `standard`. Optional components do not change a non-empty required list: marking the physical item optional and the files required taxes the whole parent price as digital, and marking the files optional while a physical item is required keeps `standard` even when the files are part of the kit. A kit whose files are optional and nothing is required is refused, so it is not quietly taxed as standard. The same kit also fails when an optional component product is missing. A required component that is itself a bundle is refused. A bundle that is split into its components at order time uses that same required-component rule on the parent total before the split. The pieces are not taxed again (Phase 12 PR-1093). A split kit whose required pieces are all files now uses `digital` on that parent total, and checkout fails when that country's digital rate is missing or 0. `virtual` stays `standard` unless you later get an ESS opt-in. Checkout taxes by the address country. If no digital rate exists for that country (or the digital rate is 0 bps), checkout **fails** (does not charge 0% VAT). Releases require `shopanda migrate` through migration 125. After that, saving a non-zero standard rate also creates a missing digital row at the same rate. A digital rate already stored is left as-is, including a digital rate of 0: changing the standard rate does not fix it, and checkout keeps failing until that digital rate itself is set. Setting the standard rate to 0, or removing it, does not change the digital rate, so downloadable lines keep the previous digital rate until you edit that row. A zero standard rate does not create a digital row. Confirm the copied bps with your advisor; the copy is a gap-fill, not a legal digital rate. Settings → Tax lists rates and flags a digital rate of 0, or a standard rate with no digital row, because checkout refuses digital goods there. Saving standard still does not replace a digital rate that is already stored, including 0. Class zero is exactly 0. Other rates are 1 to 10000 basis points. The store control is a known store, or global. Remove deletes that one row and leaves a digital twin in place. Use that screen, or SQL / ops (see RUNBOOK), when the digital rate must differ from standard. Reverse charge / VAT ID is not collected yet. This is rate-table wiring, not a finished EU digital VAT product.

## Linked products & assignment (PR-1073)

- On any product edit form, the **Linked eligibility** section (type-agnostic) lists which parent products and/or categories a child may later be assigned to. Use the **Requires linked parent** checkbox on create/update to gate purchasability. Rules are additive; removing a row does not delete products. To add parent products, paste a product id, or tick products in the grid under the parents list (SKU and name filters, pages) and click **Add selected**. The product itself and the parents already allowed are marked in the grid (PR-1947).
- Bulk rules: CLI `import:linked-eligible-parents` / `export:linked-eligible-parents` (`child_slug,parent_slug`) and `import:linked-eligible-categories` / `export:linked-eligible-categories` (`child_slug,category_slug`).
- Instance assignment (which purchased ticket sits on which purchased card) is on **Sales → Assignments**. Enter a parent unit id (`orderID/variantID`) to list assigned tickets, or a child unit id to see the current card. Assign/revoke requires `assignments.write` (Admin, Manager, Support). There is no assignment CSV. A file of units would invent purchases.
- Product CSV can set `requires_linked_parent`, `status` (`draft|active|archived`; empty → draft), and `visibility_catalog` / `visibility_search` / `visibility_individually` / `visibility_purchasable` on create only (`auto|visible|hidden`; empty → auto; case-sensitive). Downloadable + `active` on create is rejected — import as draft → `import:downloadable-files` → activate in admin.

