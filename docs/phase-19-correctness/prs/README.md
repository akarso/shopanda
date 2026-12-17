# Phase 19 PR index

| PR | Status | Summary |
| --- | --- | --- |
| [PR-1900](PR-1900.md) | done | Audit findings and roadmap |
| [PR-1901](PR-1901.md) | done | Inventory and search test packages compile |
| [PR-1902](PR-1902.md) | done | Order marked paid when payment settles |
| [PR-1903](PR-1903.md) | done | Cart closed at checkout |
| [PR-1904](PR-1904.md) | done | Reservations held for the order, confirmed on paid |
| [PR-1909](PR-1909.md) | done | Track B plan (D6, D7) |
| [PR-1910](PR-1910.md) | done | Cart discounts split onto lines; VAT on net |
| [PR-1911](PR-1911.md) | done | Coupon code forwarded to checkout pricing |
| [PR-1912](PR-1912.md) | done | Coupon usage counted at order creation; released on failure |
| [PR-1913](PR-1913.md) | done | Shipping charged, with VAT |
| [PR-1914](PR-1914.md) | done | Stacked promotions capped on the remaining value; currency on fixed amounts |
| [PR-1915](PR-1915.md) | done | VAT rounded half-up |
| [PR-1916](PR-1916.md) | done | Coupon-bound cart promotions; case-insensitive lookup |
| [PR-1917](PR-1917.md) | done | Line discounts on the order; charge, invoice and refund net |
| [PR-1919](PR-1919.md) | done | Track C plan (D5, D8, D9; F35, F36) |
| [PR-1920](PR-1920.md) | done | Late payment on a failed order: revive or refund |
| [PR-1921](PR-1921.md) | done | Return refund: provider first, then refunded; retryable |
| [PR-1922](PR-1922.md) | done | Refund idempotency key per refund |
| [PR-1923](PR-1923.md) | done | Return quantities checked under the lock |
| [PR-1924](PR-1924.md) | done | Webhook secret required |
| [PR-1925](PR-1925.md) | done | Full refund revokes download grants and voids unused vouchers |
| [PR-1926](PR-1926.md) | done | Return refunds include line VAT; shipping on a full return |
| [PR-1927](PR-1927.md) | done | Plugin fees reach the order |
| [PR-1928](PR-1928.md) | done | Stripe payments (and all shipping methods) storable in the database |
| [PR-1929](PR-1929.md) | done | Return refunds split between card and store credit |
| [PR-1939](PR-1939.md) | done | Track D plan (D3, D11–D13; F39) |
| [PR-1930](PR-1930.md) | done | Role from the stored account |
| [PR-1931](PR-1931.md) | done | Enrolled admins always challenged; admin login code step |
| [PR-1932](PR-1932.md) | done | MFA attempt guard synchronized, per account |
| [PR-1933](PR-1933.md) | done | Returns only by the order's owner |
| [PR-1934](PR-1934.md) | done | Targeted customer updates |
| [PR-1935](PR-1935.md) | done | Admin-role accounts not deletable as customers |
| [PR-1936](PR-1936.md) | done | Role permissions reloaded in every process |
| [PR-1937](PR-1937.md) | done | Extension field definitions reloaded in every process |
| [PR-1949](PR-1949.md) | done | Track E plan (D14–D16; F40) |
| [PR-1940](PR-1940.md) | done | Panics in async event handlers recovered |
| [PR-1941](PR-1941.md) | done | Kafka delayed jobs not stranded |
| [PR-1942](PR-1942.md) | done | SQS visibility heartbeat; attempts survive a crash |
| [PR-1943](PR-1943.md) | done | RabbitMQ reconnects |
| [PR-1944](PR-1944.md) | done | Cron evaluates each minute once; catches up 5 |
| [PR-1945](PR-1945.md) | done | Job attempt numbers never go down |
| [PR-1959](PR-1959.md) | done | Track F plan (D4, D17) |
| [PR-1950](PR-1950.md) | done | Setting stock counts held units |
| [PR-1951](PR-1951.md) | done | Search does not subtract holds twice |
| [PR-1952](PR-1952.md) | done | Guest-cart claim respects exclusive values |
| [PR-1953](PR-1953.md) | done | Discard only a cart Ensure created |
| [PR-1960](PR-1960.md) | done | Public local uploads are served at their media URL |
| [PR-1961](PR-1961.md) | done | Header menu is a picker of pages, categories, and custom links |
| [PR-1962](PR-1962.md) | done | Media library accepts ICO favicons |
| [PR-1963](PR-1963.md) | done | Category image, cropped to the home tile |
| [PR-1964](PR-1964.md) | done | Checkout countries follow active shipping zones |
| [PR-1965](PR-1965.md) | done | Checkout draft kept in the browser tab |
| [PR-1973](PR-1973.md) | done | Cart page is not cached by the browser |
| [PR-1989](PR-1989.md) | done | Installer covers server questions; storefront defaults on |
| [PR-1966](PR-1966.md) | done | Homepage 404 does not say the storefront is off |
| [PR-1967](PR-1967.md) | done | One catalog file for category, product, price, stock, and the link |
| [PR-1968](PR-1968.md) | done | Show the typed password on password fields |
| [PR-1969](PR-1969.md) | done | CLI to create, disable, and change an admin password |
| [PR-1969b](PR-1969b.md) | done | CLI help without config; `SHOPANDA_ENV_FILE` for the service env file |
| [PR-1969c](PR-1969c.md) | done | CLI runs log to stderr; no boot or plugin lookup lines; admin usage errors not audited |
| [PR-1970](PR-1970.md) | done | Stores screen cannot add a store |
| [PR-1971](PR-1971.md) | done | Stores screen cannot edit a store |
| [PR-1972](PR-1972.md) | done | Wrong price currency cannot be fixed from the admin |
| [PR-1974](PR-1974.md) | done | Upload a file from anywhere in the admin, not only Media |
| [PR-1975](PR-1975.md) | done | Media upload 500s when the install directory was created as root |
| [PR-1976](PR-1976.md) | done | Category beside layered filters should stay a filter |
| [PR-1977](PR-1977.md) | done | Drag menu items into a tree; show category tree on a menu item |
| [PR-1977b](PR-1977b.md) | done | Drag categories into a tree (stacked on PR-1977) |
| [PR-1978](PR-1978.md) | done | Filtering reloads the page and closes the filter panel |
| [PR-1979](PR-1979.md) | done | Similar products, switchable from the admin |
| [PR-1980](PR-1980.md) | done | Cross-sells and upsells, switchable from the admin |
| [PR-1981](PR-1981.md) | done | Promotion rules engine: conditions tree, condition type registry, apply_to |
| [PR-1982](PR-1982.md) | done | Backorders at shop level and product level |
| [PR-1983](PR-1983.md) | done | Zero-stock display at shop level and product level |
| [PR-1984](PR-1984.md) | done | Back-in-stock reminder at shop level and product level |
| [PR-1981b](PR-1981b.md) | done | Visual promotion rules editor (stacked on PR-1981) |
| [PR-1985](PR-1985.md) | done | Batch attribute edit in the admin |
| [PR-1986](PR-1986.md) | done | Create a store, or copy an existing store |
| [PR-1987](PR-1987.md) | done | A default store exists after install |
| [PR-1988](PR-1988.md) | done | Product import price follows the store; blank store is the default |
| [PR-1990](PR-1990.md) | done | Product gallery with a zoom overlay |
| [PR-1991](PR-1991.md) | done | Resized images, srcset, and an admin size choice |
| [PR-1992](PR-1992.md) | done | "This item has weight": hard product field for shipping |
| [PR-1993](PR-1993.md) | done | Default attribute group in every new product |
| [PR-1996](PR-1996.md) | done | Claim a guest order into an existing account |
| [PR-1997](PR-1997.md) | done | Demote an admin to customer |
| [PR-1998](PR-1998.md) | done | Plain error messages on account pages |
| [PR-1999](PR-1999.md) | done | Return request does not reveal foreign unpaid orders |
| [PR-1938](PR-1938.md) | done | Plugin default permission not re-granted after revoke |
| [PR-1946](PR-1946.md) | done | Reload reads have a deadline |
| [PR-1954](PR-1954.md) | done | Stock import and seed count held units |
| [PR-1955](PR-1955.md) | done | Meilisearch index carries price and stock |
| [PR-1956](PR-1956.md) | done | Broken bulk stock write removed |
| [PR-1994](PR-1994.md) | done | Payment test cleans up its rows |
| [PR-1995](PR-1995.md) | done | Admin MFA code step guarded; lockout message |
| [PR-1905](PR-1905.md) | done | Compact category tree row: Edit first, arrow moves, × delete |
| [PR-1906](PR-1906.md) | done | Every admin delete button white on red |
| [PR-1907](PR-1907.md) | done | Messages green / orange / red with a 2 px border |
| [PR-1908](PR-1908.md) | done | Mobile menu button shows only the hamburger |
| [PR-1918](PR-1918.md) | done | Product grid picker for category assignment |
| [PR-1947](PR-1947.md) | done | Bundle, grouped and linked pickers use the grid (split from PR-1918) |
| [PR-1948](PR-1948.md) | done | Select attribute options with value, label and store-language labels: model, admin API, storefront |
| [PR-1948b](PR-1948b.md) | done | Option rows editor for select attributes (split from PR-1948) |
| [PR-1948c](PR-1948c.md) | done | Attribute CSV with option labels and commas in values (split from PR-1948) |
| [PR-1957](PR-1957.md) | done | Extension field enum options as rows: value, label, store-language labels (after PR-1948) |
| [PR-1957b](PR-1957b.md) | planned | Enum option labels in the cart and order JSON and the admin order view (split from PR-1957) |
| [PR-1958](PR-1958.md) | done | SKU column instead of ID in the admin product list |
| [PR-1972b](PR-1972b.md) | done | Bulk Prices: paged grid, filters, undo, one Save |
| [PR-1972c](PR-1972c.md) | done | Inventory: paged grid, SKU and name search, sort on every column, undo, one Save |
| [PR-1997b](PR-1997b.md) | done | Customers: paging, name/email search, sorting, batch status and verification |
| [PR-1918b](PR-1918b.md) | in progress (c, d, e and h done; f: pages and content blocks done) | Grid standard for every admin list (paging, search, sort, batch where it fits), in slices c–h |
| [PR-1918h](PR-1918h.md) | done | Shared list pager (first, last, numbered pages, range, page size), first on Storefront Wording |
| [PR-1918c](PR-1918c.md) | done | Reviews: paging, product/author search, status and rating, sorting, batch approve and reject |
| [PR-1918c2](PR-1918c2.md) | done | Back-in-stock sign-ups: email/customer/product search, sorting, total, export selected, batch unsubscribe |
| [PR-1918d](PR-1918d.md) | done | Orders: order number and customer search, status and payment status on the server, sorting, total |
| [PR-1918d2](PR-1918d2.md) | done | Returns: order number and customer email search, status, date sort, total |
| [PR-1918d3](PR-1918d3.md) | done | Transactions: order number, provider ref and method search, status, date and amount sort, total |
| [PR-1918e](PR-1918e.md) | done | Promotions: name search, status and current / scheduled / expired, sorting, total, batch activate and deactivate |
| [PR-1918e2](PR-1918e2.md) | done | Coupons: code search, status, uses and created sort, total, promotion name, batch activate, deactivate and delete |
| [PR-1918e3](PR-1918e3.md) | done | Vouchers: code and buyer email search, status, redemptions left and issued sort, total; order page voucher panel fixed |
| [PR-1918f](PR-1918f.md) | done | Pages: title and slug search, status, title and updated sort, total, batch publish and unpublish |
| [PR-1918f2](PR-1918f2.md) | done | Content blocks: title search, type and status, title and updated sort, total, batch activate and deactivate |
| [PR-1918f3](PR-1918f3.md) | done | Media library: file name search, type, name, size and uploaded sort, total, batch delete of unused files; logo, favicon and hero files refused |
| [PR-1918g](PR-1918g.md) | done | Jobs: job id search, type and status, sort on every column, pages without a total, batch retry of failed jobs |
| [PR-1918g2](PR-1918g2.md) | done | Search reindex runs: run id search, scope and status, sort by started, finished and status, a total |
| [PR-1918g3](PR-1918g3.md) | done | Inbound idempotency: key search, sort by created, pages without a total |
| [PR-1960b](PR-1960b.md) | done | Allow-list filter for CMS HTML (hotfix to main) |
| [PR-1960c](PR-1960c.md) | planned | Squire rich text editor for pages and blocks |
| [PR-1962b](PR-1962b.md) | done | SVG in the media library, sanitised on upload |
| [PR-1962c](PR-1962c.md) | done | PDF documents in the media library |
| [PR-1962c2](PR-1962c2.md) | done | Product documents (PDF manuals) on the product page |
| [PR-1962c3](PR-1962c3.md) | done | Product documents in product CSV |
| [PR-1983b](PR-1983b.md) | done | "In stock only" filter on storefront listings |
| [PR-1983c](PR-1983c.md) | done | Shop setting for the "In stock only" filter (show, hide, on by default) |
| [PR-1983d](PR-1983d.md) | done | Stock filter in the admin product list |
| [PR-1982b](PR-1982b.md) | done | "Don't track stock" for a product: the setting and every sell path |
| [PR-1982c](PR-1982c.md) | done | Untracked stock on the merchant screens (inventory grid, low stock) |
| [PR-1982d](PR-1982d.md) | done | `track_stock` column in product CSV |
| [PR-1913b](PR-1913b.md) | done | Orders, invoices, refunds and OSS handle tax already inside the price |
| [PR-1913c](PR-1913c.md) | done | Tax class select with rate hints, used by pricing; tax rules moved to Settings → Tax |
| [PR-1913e](PR-1913e.md) | done | Product tax class on the product form, used by pricing and the storefront |
| [PR-1913j](PR-1913j.md) | done | Product tax class in import / export and the batch form |
| [PR-1913f](PR-1913f.md) | done | Shipping rates and method limits follow the tax mode |
| [PR-1913g](PR-1913g.md) | done | "Prices include tax" applies; on by default for new stores |
| [PR-1913d](PR-1913d.md) | done | Product page price always gross, with tax rate (default on), net price and VAT on request |
| [PR-1913h](PR-1913h.md) | done | Listing and search cards: gross price and tax rate note |
| [PR-1913i](PR-1913i.md) | done | Cart and checkout: gross lines and a Net / VAT / products total summary |
| [PR-1906b](PR-1906b.md) | done | Admin hints that name another screen link to it |
| [PR-1906c](PR-1906c.md) | done | Cache clear: pick tags and prefixes from what the shop writes, with lookups for the id |
| [PR-1906c2](PR-1906c2.md) | done | Cache clear: search stored keys, and a count before clearing |
| [PR-1906d](PR-1906d.md) | done | Admin wording for merchants, not developers |
| [PR-1918i](PR-1918i.md) | done | Audit log: purpose and retention, filters with Hide views, sort, paging with a total, admin names, error and details per entry, filtered exports |
| [PR-1918i2](PR-1918i2.md) | done | Audit log: readable action names and search by name, links to the changed object, request id per entry |
| [PR-1906e](PR-1906e.md) | done | Note spacing; Extension Fields intro and option hints |
| [PR-1971b](PR-1971b.md) | done | Store details only on Stores; scope stated on Settings and other configuration screens |
| [PR-1906f](PR-1906f.md) | done | Only one sidebar entry marked current |

Tracks D–F are listed in [`../ROADMAP.md`](../ROADMAP.md); their specs are written when each PR starts. Track G specs are written when the observation is recorded.
