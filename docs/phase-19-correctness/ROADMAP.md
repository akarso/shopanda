# Phase 19 — Correctness fixes roadmap

## Intent

Fix the defects in [`AUDIT.md`](AUDIT.md). Money and stock first, then payments/refunds, access control, background work, and the rest. No new merchant features.

## Rules for this phase

- One finding per PR (a PR may close two findings only when they share one root cause).
- Every PR ships a test that fails before the fix.
- Track A goes first: Tracks B and C depend on orders reaching `paid` (returns, invoices) and on stock being final.

## Decisions

| ID | Question | Decision |
| --- | --- | --- |
| D1 | When does a stock reservation become final? | **Decided.** At order creation the reservation is linked to the order and held for a payment window (24 h). It is confirmed when the order is paid and released when the order fails or is cancelled. An unpaid order returns its stock after the window. |
| D2 | What happens to the cart when checkout fails? | **Decided (PR-1903).** The cart is closed at the start of checkout (optimistic lock, so a parallel checkout loses). It is reopened only when no order was persisted. Once an order exists the cart stays closed; a shopper retry is a new cart (matches "shopper retry = new order"). |
| D3 | Does an enrolled admin always get an MFA challenge? | **Decided (PR-1939).** Yes, whenever MFA is deployed (`auth.mfa_enabled`); the policy flag `security.admin_mfa_required` only decides whether an admin without TOTP may log in. The admin login screen gets a code step (it had none: MFA worked only through the API). An admin without TOTP while the flag is on stays refused (F39, deferred). |
| D4 | What does `stock.quantity` mean? | **Decided (PR-1959).** The sellable quantity: a reservation lowers it, a release adds it back (checkout unchanged). Reads do not subtract holds again. A number set by an admin or a stock sync means "units not yet sold"; the store subtracts the units held at that moment (not below 0). The admin view shows that number, the held units and the sellable quantity. |
| D5 | Does a full refund outside returns revoke download grants and vouchers? | **Decided.** Yes. A full refund (admin or provider dashboard) revokes the order's download grants and voids its unredeemed vouchers; vouchers already redeemed stay redeemed and are logged for staff. |
| D6 | How are discounts stored on the order? | **Decided.** Per line. Catalog discounts stay on their line; cart-level discounts are split across lines in proportion to line value (largest remainder, so the split sums exactly). VAT is computed on each line after its discount. The order line stores its discount; the order keeps subtotal, discount total, tax and total. A returned line refunds its net amount. |
| D7 | Is VAT charged on shipping? | **Decided.** Yes, at the order's main rate: the rate of the lines with the highest net value (EU: shipping follows the principal supply). The order stores the shipping amount and its tax; the shipping tax is part of the order tax total. |
| D8 | A payment succeeds after its order was failed (declined card, then a retry on the same PaymentIntent). | **Decided.** Revive the order when possible: re-reserve its stock and re-take its store credit; if both succeed the order becomes paid as normal. If anything is missing, refund the payment automatically and log it; the order stays failed. |
| D9 | Does a return refund include VAT and shipping? | **Decided.** Each returned line refunds its net amount plus its VAT. Shipping and its VAT are refunded only when the whole order is returned (EU withdrawal rule for standard delivery). |
| D10 | How is a return refunded when store credit paid part of the order? | **Decided (PR-1929).** By the same split as the payment. With G = order grand total and C = store credit used, all refunds of the order so far give back round_half_up(refunded × C / G) as store credit (cumulative rounding), the card gets the rest; all returns together return exactly C to store credit and G − C to the card. A return refunded earlier counts as all card. Only a card part above what is left of the payment is refused. The admin full refund outside returns is unchanged. |
| D11 | Where does a signed-in request take its role from? | **Decided (PR-1939).** From the stored account, not the token claim. The token parser already loads the account on every request; a role change applies from the next request and logs nobody out. |
| D12 | Who can delete an account that has an admin role? | **Decided (PR-1939).** Nobody through a customer delete: neither `DELETE /api/v1/admin/customers/{id}` nor the account's own delete. Such an account is disabled under Admin users (Admin users assigns only admin roles, so there is no demotion to customer). |
| D13 | How do other processes learn about a role-permission or extension-field change? | **Decided (PR-1939).** Every API process reloads role permissions, and every API and worker process reloads extension field definitions, from the database every 30 s (the worker checks no permissions). No migration, works behind pgbouncer; other processes may lag up to 30 s. The process that made the change applies it at once, as today. |
| D14 | How is a stale job outcome kept from matching a new run after Retry? | **Decided (PR-1949).** Attempt numbers never go down. `Retry` and `ReplaceFailed` keep `attempts` and set a new column `jobs.retry_base` to it; the limit counts from there (`retry_base + max_retries`), so a Retry still gives the job its own number of tries. No change to the queue interface or the plugin SDK. |
| D15 | What does cron do with minutes it did not evaluate (clock step forward, stalled process)? | **Decided (PR-1949).** Catches up at most the 5 most recent missed minutes; each matching task fires once per catch-up; older minutes are skipped with a warning. A minute is never evaluated twice (clock step back). |
| D16 | Which broker drivers keep the attempt count when a worker dies mid-job? | **Decided (PR-1949).** SQS in Track E (broker receive count). Kafka and RabbitMQ deferred as F40: RabbitMQ needs quorum queues (`x-delivery-count`), a change for existing deployments; Kafka needs its own design. |
| D17 | On sign-in, the guest cart and the account cart have the same product with different exclusive values (e.g. a design id). Which line stays? | **Decided (PR-1959).** The account's line; the guest line is dropped and shown to the shopper in the usual "not moved" message, as for other claim conflicts. |

## Track A — Order close-out (critical, first slice)

| PR | Finding | Responsibility | Status |
| --- | --- | --- | --- |
| [PR-1901](prs/PR-1901.md) | F34 | Make the inventory and search test packages compile | done |
| [PR-1902](prs/PR-1902.md) | F01 | Mark the order paid when payment settles | done |
| [PR-1903](prs/PR-1903.md) | F02 | Close the cart at checkout; a parallel checkout is rejected | done |
| [PR-1904](prs/PR-1904.md) | F03 | Hold reservations for the order; confirm on paid; release on fail/cancel | done |

PR-1902, PR-1903 and PR-1904 are independent (PR-1904 reacts to `order.paid`, `order.failed`, `order.cancelled` events, which are already published). PR-1901 is independent too.

## Track B — Charged amount

| PR | Finding | Responsibility | Status |
| --- | --- | --- | --- |
| [PR-1909](prs/PR-1909.md) | — | Track B plan: decisions D6/D7, specs | done |
| [PR-1910](prs/PR-1910.md) | F04 | Pricing: split cart discounts onto lines; VAT on the net line amount | done |
| [PR-1911](prs/PR-1911.md) | F05 | Forward the cart coupon code into checkout pricing | done |
| [PR-1912](prs/PR-1912.md) | F06 | Count coupon usage atomically at order commit; release on failure | done |
| [PR-1913](prs/PR-1913.md) | F07 | Charge shipping, with VAT at the main rate (D7) | done |
| [PR-1914](prs/PR-1914.md) | F21 | Cap stacked promotions cumulatively; currency on fixed amounts | done |
| [PR-1915](prs/PR-1915.md) | F28 | Round VAT half-up per line | done |
| [PR-1916](prs/PR-1916.md) | F33 | Coupon-bound cart promotions; case-insensitive coupon lookup | done |
| [PR-1917](prs/PR-1917.md) | F04 | Order lines store their discount; charge, invoice and refund use net amounts (D6) | done |

Waves:

1. PR-1910, PR-1911, PR-1913, PR-1915, PR-1916 — independent.
2. PR-1917 after PR-1910 and PR-1913 (all three touch order totals). PR-1912 after PR-1911 and PR-1916 (coupons must apply first). PR-1914 after PR-1910.

Migrations: PR-1913 uses 130, PR-1917 uses 131, PR-1912 uses 132.

## Track C — Payments and refunds

| PR | Finding | Responsibility | Status |
| --- | --- | --- | --- |
| [PR-1919](prs/PR-1919.md) | — | Track C plan: decisions D5, D8, D9; findings F35, F36; specs | done |
| [PR-1920](prs/PR-1920.md) | F08 | Late payment on a failed order: revive it or refund automatically (D8) | done |
| [PR-1921](prs/PR-1921.md) | F09 | Refund: call the provider before marking refunded; retryable | done |
| [PR-1922](prs/PR-1922.md) | F10 | Refund idempotency key per refund, not per amount | done |
| [PR-1923](prs/PR-1923.md) | F11 | Re-check return quantities under the lock | done |
| [PR-1924](prs/PR-1924.md) | F26 | Require a webhook secret for non-manual providers | done |
| [PR-1925](prs/PR-1925.md) | F27 | Full refund revokes download grants and voids unredeemed vouchers (D5) | done |
| [PR-1926](prs/PR-1926.md) | F35 | Return refunds include line VAT; shipping on a full return (D9) | done |
| [PR-1927](prs/PR-1927.md) | F36 | Plugin pricing fees reach the order and the charge | done |
| [PR-1928](prs/PR-1928.md) | F37 | Database accepts every payment and shipping method the domain accepts | done |
| [PR-1929](prs/PR-1929.md) | F38 | Return refunds split between card and store credit like the payment (D10) | done |

Waves:

1. PR-1920, PR-1922 → PR-1923 → PR-1924 (one after another; PR-1922 and PR-1923 both touch the returns service), PR-1927.
2. PR-1921 (after PR-1922: same refund call), PR-1925, PR-1926 (after PR-1927: both touch order totals and create_order).

Migrations: PR-1926 uses 133, PR-1927 uses 134, PR-1928 uses 135, PR-1929 uses 136 (PR-1920 needed none).

PR-1929 came after PR-1921, PR-1925 and PR-1926 (same refund path).

## Track D — Access control

| PR | Finding | Responsibility | Status |
| --- | --- | --- | --- |
| [PR-1939](prs/PR-1939.md) | — | Track D plan: decisions D3, D11–D13; finding F39; specs | done |
| [PR-1930](prs/PR-1930.md) | F12 | Role comes from the stored account, not the token (D11) | done |
| [PR-1931](prs/PR-1931.md) | F13 | Enrolled admins always get the MFA challenge; admin login has a code step (D3) | done |
| [PR-1932](prs/PR-1932.md) | F14 | MFA attempt guard: synchronized, per account, entries expire | done |
| [PR-1933](prs/PR-1933.md) | F17 | Returns: only the order's owner files, reads or cancels | done |
| [PR-1934](prs/PR-1934.md) | F18 | Targeted customer updates (no full-row write-back) | done |
| [PR-1935](prs/PR-1935.md) | F19 | Accounts with an admin role cannot be deleted as customers (D12) | done |
| [PR-1936](prs/PR-1936.md) | F20 | Reload role permissions in every process (D13) | done |
| [PR-1937](prs/PR-1937.md) | F20 | Reload extension field definitions in every process (D13) | done |
| — | F39 | Admin without TOTP cannot log in while MFA is required | deferred |

All seven findings were re-checked against `dev` at `945cb6d4`; none was fixed by Phase 16 or Phase 20 work.

PR-1939 is numbered after the fixes because PR-1929 (the slot before PR-1930) belongs to Track C; the fix PRs keep the numbers the audit gave them. F20 is split into PR-1936 and PR-1937: one root cause, but two stores with separate reload code and tests.

F39 is deferred: letting an admin without TOTP in means a forced-enrollment flow and an enrollment screen in the admin panel, which is a new feature, not a fix. Until then: enroll every admin (API `POST /api/v1/admin/mfa/enroll`) before turning `security.admin_mfa_required` on (RUNBOOK, PR-1931).

Waves:

1. PR-1930, PR-1932, PR-1933, PR-1934, PR-1936 — independent.
2. PR-1931 after PR-1932 (both change the MFA service). PR-1935 after PR-1934 (both change the customer repository). PR-1937 after PR-1936 (same reload loop and wiring).

Migrations: none planned.

## Track E — Background work

| PR | Finding | Responsibility | Status |
| --- | --- | --- | --- |
| [PR-1949](prs/PR-1949.md) | — | Track E plan: decisions D14–D16; finding F40; specs | done |
| [PR-1940](prs/PR-1940.md) | F15 | Recover panics in async event handlers | done |
| [PR-1941](prs/PR-1941.md) | F16 | Kafka: a not-due delayed job is written back, not stranded | done |
| [PR-1942](prs/PR-1942.md) | F23 | SQS: visibility kept while a job runs; attempts from the receive count (D16) | done |
| [PR-1943](prs/PR-1943.md) | F24 | RabbitMQ reconnects | done |
| [PR-1944](prs/PR-1944.md) | F30 | Cron remembers the last evaluated minute; catches up 5 (D15) | done |
| [PR-1945](prs/PR-1945.md) | F31 | Job attempt numbers never go down (D14) | done |
| — | F40 | Kafka and RabbitMQ lose the attempt count when a worker dies mid-job | deferred |

All six findings were re-checked against `dev` at `be699085` (Track D merged); none was fixed by Phase 20 work.

PR-1949 takes the last slot of Track E's range, as PR-1939 did for Track D. PR-1945 was planned as a claim token; D14 keeps the interface and adds `jobs.retry_base` instead.

F40 is deferred (D16): RabbitMQ classic queues have no delivery count, so the fix is a move to quorum queues; Kafka has no per-message receive count. Both need a design of their own. Until then a job that kills the worker on those drivers is retried forever; the worker's panic recovery covers handler panics, so this needs a process crash (OOM, kill).

Waves:

1. All six fix PRs are independent (bus, Kafka, SQS, RabbitMQ, cron, Postgres queue are separate files).

Broker PRs (PR-1941–PR-1943) are tested with fake clients; no broker runs locally. Each PR says so.

Migrations: one, in PR-1945 (`140_add_jobs_retry_base.sql`, `jobs.retry_base`); 140 was free on `dev` and every Phase 20 branch when written.

## Track F — Stock, cart, plugins

| PR | Finding | Responsibility | Status |
| --- | --- | --- | --- |
| [PR-1959](prs/PR-1959.md) | — | Track F plan: decisions D4, D17; specs | done |
| [PR-1950](prs/PR-1950.md) | F22 | Setting stock counts the held units; admin view shows them (D4) | done |
| [PR-1951](prs/PR-1951.md) | F29 | Search does not subtract holds twice (D4) | done |
| [PR-1952](prs/PR-1952.md) | F25 | Guest-cart claim respects exclusive values (D17) | done |
| [PR-1953](prs/PR-1953.md) | F32 | Discard only a cart Ensure created | done |

All four findings were re-checked against `dev` at `ee116418` (Track E merged).

PR-1959 takes the last slot of Track F's range, as PR-1939 and PR-1949 did. PR-1953 needs no SDK change: the port keeps a cart named by the request's own cookie.

Waves:

1. PR-1950, PR-1952, PR-1953 — independent.
2. PR-1951 after PR-1950 (same stock meaning; PR-1950 fixes the admin reads).

Migrations: none planned.

## Track G — Pain points

Operator observations from running a shop. Record them here as they show up. Implement a row only after the list for that batch is gathered. These are not December audit findings, and they do not move Tracks D–F.

| PR | Responsibility | Status |
| --- | --- | --- |
| [PR-1966](prs/PR-1966.md) | A homepage 404 does not say the storefront is switched off | done |
| [PR-1967](prs/PR-1967.md) | One catalog file for category, product, price, stock, and the category link | done |
| [PR-1968](prs/PR-1968.md) | Password fields have no control to show the typed password | done |
| [PR-1969](prs/PR-1969.md) | No CLI to create, disable, or change an admin account | done |
| [PR-1969b](prs/PR-1969b.md) | CLI commands from a shell fail, `help` included, when settings are only in the service env file | done |
| [PR-1969c](prs/PR-1969c.md) | A mistyped CLI command buries its one-line error under JSON log lines | done |
| [PR-1970](prs/PR-1970.md) | The Stores screen cannot add a store | done |
| [PR-1971](prs/PR-1971.md) | The Stores screen cannot edit a store | done |
| [PR-1972](prs/PR-1972.md) | Price rows in the wrong currency cannot be fixed from the admin | done |
| [PR-1974](prs/PR-1974.md) | Uploading a file is only on the Media screen | done |
| [PR-1975](prs/PR-1975.md) | First media upload is a 500 when the install directory is owned by root | done |
| [PR-1976](prs/PR-1976.md) | A category chosen beside layered filters keeps the filters | done |
| [PR-1977](prs/PR-1977.md) | Drag menu items into a tree; a category item can show its tree | done |
| [PR-1977b](prs/PR-1977b.md) | Drag categories into a tree (split from PR-1977) | done |
| [PR-1978](prs/PR-1978.md) | Filters update the listing in place; the panel stays open | done |
| [PR-1979](prs/PR-1979.md) | Similar products on the product page, with an admin on/off switch | done |
| [PR-1980](prs/PR-1980.md) | Cross-sells and upsells, each with an admin on/off switch | done |
| [PR-1981](prs/PR-1981.md) | Promotion rules engine: conditions tree, condition type registry, apply_to | done |
| [PR-1982](prs/PR-1982.md) | Backorders, switchable for the shop and for a product | done |
| [PR-1983](prs/PR-1983.md) | How a zero-stock product is shown, shop default and product override | done |
| [PR-1984](prs/PR-1984.md) | Back-in-stock reminder, switchable for the shop and for a product | done |
| [PR-1981b](prs/PR-1981b.md) | Visual promotion rules editor (split from PR-1981) | done |
| [PR-1985](prs/PR-1985.md) | Change one attribute on many products at once | done |
| [PR-1986](prs/PR-1986.md) | Create a store from scratch or by copying an existing one | done |
| [PR-1987](prs/PR-1987.md) | Install always leaves a default store | done |
| [PR-1988](prs/PR-1988.md) | Full product import: price in the store currency, blank store means the default | done |
| [PR-1990](prs/PR-1990.md) | Product gallery with a zoom overlay | done |
| [PR-1991](prs/PR-1991.md) | Serve resized images with srcset; the admin can pick a size or auto | done |
| [PR-1992](prs/PR-1992.md) | "This item has weight": hard product field that shipping can price from | done |
| [PR-1993](prs/PR-1993.md) | A default attribute group in every new product | done |
| [PR-1996](prs/PR-1996.md) | A guest order cannot be claimed into an existing account | done |
| [PR-1997](prs/PR-1997.md) | An admin cannot be turned back into a customer | done |
| [PR-1998](prs/PR-1998.md) | Storefront account pages show technical error prefixes | done |
| [PR-1999](prs/PR-1999.md) | A return request reveals another customer's unpaid order | done |
| [PR-1938](prs/PR-1938.md) | A revoked plugin default permission comes back on restart | done |
| [PR-1946](prs/PR-1946.md) | The 30 s reloads have no time limit on the database read | done |
| [PR-1954](prs/PR-1954.md) | Stock import, seed and catalog seed ignore held units | done |
| [PR-1955](prs/PR-1955.md) | The Meilisearch index carries no price or stock | done |
| [PR-1956](prs/PR-1956.md) | Remove the broken bulk stock write | done |
| [PR-1994](prs/PR-1994.md) | A payment test leaves rows that break the return tests | done |
| [PR-1995](prs/PR-1995.md) | Admin MFA code step: double submit and lockout message | done |
| [PR-1905](prs/PR-1905.md) | The category tree rows are crowded with large buttons; Edit is hard to find | done |
| [PR-1906](prs/PR-1906.md) | Delete buttons in the admin look like every other button | done |
| [PR-1907](prs/PR-1907.md) | Toasts and status messages are barely visible | done |
| [PR-1908](prs/PR-1908.md) | The mobile menu button repeats the word "Menu" next to the hamburger | done |
| [PR-1918](prs/PR-1918.md) | Assigning products to a category is a dropdown that cannot reach 20k products | done |
| [PR-1947](prs/PR-1947.md) | Bundle, grouped and linked pickers load products page by page and filter only the loaded ones | done |
| [PR-1948](prs/PR-1948.md) | Select attribute options are one comma-separated input, with no labels or store languages | done |
| [PR-1948b](prs/PR-1948b.md) | The attribute screen still edits option values in one comma input | done |
| [PR-1948c](prs/PR-1948c.md) | Attribute CSV splits values on commas and carries no option labels | done |
| [PR-1957](prs/PR-1957.md) | Extension field enum options are one comma-separated input, with no labels or store languages | done |
| [PR-1957b](prs/PR-1957b.md) | Cart and order JSON and the admin order view show enum values, not labels | done |
| [PR-1958](prs/PR-1958.md) | The admin product list shows the product ID but not the SKU | done |
| [PR-1972b](prs/PR-1972b.md) | Bulk Prices shows 50 rows without paging, saves row by row, and an unsaved edit cannot be undone | done |
| [PR-1972c](prs/PR-1972c.md) | Inventory has the same 50-row, row-by-row, no-undo screen, one search box and no sorting | done |
| [PR-1997b](prs/PR-1997b.md) | The customer list has no paging, search or sorting, and no way to change status or verification, one or many | done |
| [PR-1918b](prs/PR-1918b.md) | Admin lists load the first 50 rows with no paging, server search, sort or batch actions; Storefront Wording shows only "page 1 of 100"; standard for every list, done in slices c–h | in progress (c, d, e and h done; f: pages and content blocks done) |
| [PR-1918h](prs/PR-1918h.md) | Storefront Wording pages through thousands of texts with only Previous / Next and a fixed page size | done |
| [PR-1918c](prs/PR-1918c.md) | Reviews load 50 rows with no search, rating filter or sort, the product view filters only the rows loaded, and reviews are moderated one at a time | done |
| [PR-1918c2](prs/PR-1918c2.md) | Back-in-stock sign-ups: email search needs the whole address, no customer or product search, no total, and no way to export or unsubscribe a selection | done |
| [PR-1918d](prs/PR-1918d.md) | Orders load the first 50 rows; status filters only those rows, payment status is guessed from the order status, and there is no customer search, sort or total | done |
| [PR-1918d2](prs/PR-1918d2.md) | Returns load the first 50 rows with raw ids and no search, status filter, sort or total | done |
| [PR-1918d3](prs/PR-1918d3.md) | Transactions load the first 50 rows with raw ids, a status filter only, and no search, sort or total | done |
| [PR-1918e](prs/PR-1918e.md) | Promotions load the first 50 rows with no search, filters, sort or total, and are switched on or off one at a time | done |
| [PR-1918e2](prs/PR-1918e2.md) | Coupons load the first 50 rows with no search, filter, sort or total, look up each promotion name separately, and are changed or deleted one at a time | done |
| [PR-1918e3](prs/PR-1918e3.md) | The Vouchers list and the order page voucher panel stay empty (they read the list from the wrong place), and the list has no search beyond an exact code lookup, no sort or total | done |
| [PR-1918f](prs/PR-1918f.md) | Pages load the first 50 rows with no search, status filter, sort or total, and are published or unpublished one at a time | done |
| [PR-1918f2](prs/PR-1918f2.md) | Content blocks load the first 50 rows sorted by title, with no search, type or status filter, sort or total, and are switched on or off one at a time | done |
| [PR-1918f3](prs/PR-1918f3.md) | The media library loads the first 100 files with no name search, type filter, sort, total or paging, deletes one file at a time, and lets a store logo, favicon or hero image be deleted | done |
| [PR-1918g](prs/PR-1918g.md) | Jobs load 50 at a time with "Load more", filter only by an exact type and status on submit, and have no id search, sort or batch retry | done |
| [PR-1918g2](prs/PR-1918g2.md) | Search run history loads 20 at a time with "Load more", with no filter, sort or total | done |
| [PR-1918g3](prs/PR-1918g3.md) | Inbound idempotency shows only the newest 50 records, with no search, sort or paging | done |
| [PR-1960b](prs/PR-1960b.md) | CMS HTML is cleaned by a short pattern list, not an allow-list (hotfix to main, then back-port) | done |
| [PR-1960c](prs/PR-1960c.md) | Pages and content blocks are edited in a plain textarea | done |
| [PR-1962b](prs/PR-1962b.md) | The media library refuses SVG (needs sanitising) | done |
| [PR-1962c](prs/PR-1962c.md) | The media library refuses PDF documents | done |
| [PR-1962c2](prs/PR-1962c2.md) | A product cannot show a PDF manual or other document | done |
| [PR-1962c3](prs/PR-1962c3.md) | Product CSV cannot carry product documents | done |
| [PR-1983b](prs/PR-1983b.md) | Shoppers cannot filter listings on in-stock products | done |
| [PR-1983c](prs/PR-1983c.md) | The merchant cannot hide the "In stock only" filter or turn it on by default | done |
| [PR-1983d](prs/PR-1983d.md) | The merchant cannot filter the product list by stock | done |
| [PR-1982b](prs/PR-1982b.md) | A physical product cannot be sold without tracking its stock | done |
| [PR-1982c](prs/PR-1982c.md) | Untracked variants still look like stock on the merchant screens | done |
| [PR-1982d](prs/PR-1982d.md) | Stock tracking cannot be set by product CSV | done |
| [PR-1913b](prs/PR-1913b.md) | Orders, invoices and refunds add VAT on top of a price that already contains it | done |
| [PR-1913c](prs/PR-1913c.md) | "Default tax class" is unexplained free text that nothing reads | done |
| [PR-1913e](prs/PR-1913e.md) | A product cannot choose its tax class | done |
| [PR-1913j](prs/PR-1913j.md) | The product tax class cannot be set by import or for many products at once | done |
| [PR-1913f](prs/PR-1913f.md) | Shipping VAT and method limits assume prices without tax | done |
| [PR-1913g](prs/PR-1913g.md) | "Prices include tax" is never read: checkout always adds tax on top | done |
| [PR-1913d](prs/PR-1913d.md) | The product page price says nothing about tax and shows net for stores that enter prices without VAT | done |
| [PR-1913h](prs/PR-1913h.md) | Listing and search cards show the entered (net) price with no tax note | done |
| [PR-1913i](prs/PR-1913i.md) | Cart and checkout show net lines and no VAT breakdown | done |
| [PR-1906b](prs/PR-1906b.md) | Admin hints name other screens ("via Catalog → Attributes") without linking to them | done |
| [PR-1906c](prs/PR-1906c.md) | Cache clear by tag, prefix or key takes free text with no way to see what exists | done |
| [PR-1906c2](prs/PR-1906c2.md) | Cache clear by key still needs the exact key, and the form does not say how much a clear removes | done |
| [PR-1906d](prs/PR-1906d.md) | Admin text speaks to developers ("Magento-like address roles", "core RBAC", "L1 / L2", "minor units") | done |
| [PR-1918i](prs/PR-1918i.md) | The audit log does not say what it is for, hides error messages and details, and has no filters or paging | done |
| [PR-1918i2](prs/PR-1918i2.md) | Audit entries show action codes, not names, have no link to what was changed, and cannot be matched to the server log | done |
| [PR-1906e](prs/PR-1906e.md) | Scope notes have no bottom margin; Extension Fields does not say what it is for | done |
| [PR-1971b](prs/PR-1971b.md) | Five screens edit the same store record; Settings does not say what it configures or for which scope | done |
| [PR-1906f](prs/PR-1906f.md) | The sidebar marks a parent entry current too (Stores on Currencies, Customers on Customer Groups) | done |

PR-1938, PR-1946, PR-1954–PR-1956, PR-1994 and PR-1995 were found while closing Tracks D–F; they take free numbers in the range of the track they came from.

PR-1905–PR-1908, PR-1918, PR-1947, PR-1948, PR-1948b, PR-1948c, PR-1957, PR-1957b, PR-1958, PR-1972b, PR-1972c, PR-1997b, PR-1918b, PR-1960b, PR-1960c, PR-1962b, PR-1962c, PR-1962c2, PR-1962c3, PR-1982b, PR-1982c, PR-1982d, PR-1983b, PR-1983c, PR-1983d, PR-1913b, PR-1913c, PR-1913d, PR-1913e, PR-1913f, PR-1913g, PR-1913h, PR-1913i, PR-1913j, PR-1906b, PR-1906c, PR-1906c2, PR-1906d, PR-1918i, PR-1918i2, PR-1906e, PR-1906f and PR-1971b are the 2026-12-16 batch of pain points. Track G's own range is used up, so they take free Phase 19 numbers; with those gone too, PR-1972b, PR-1972c, PR-1997b, PR-1918b and PR-1971b take suffixes on the earlier PR for the same screen; PR-1960b and PR-1960c follow PR-1960, the first fix to how storefront content is served; PR-1962b, PR-1962c, PR-1962c2 and PR-1962c3 follow PR-1962 (ICO in the media library); PR-1982b to PR-1982d and PR-1983b to PR-1983d follow PR-1982 and PR-1983 (backorders, zero-stock display); PR-1948b and PR-1948c follow PR-1948 (select option labels); PR-1957b follows PR-1957 (enum option labels); PR-1913b to PR-1913j follow PR-1913 (shipping VAT, the Shipping page); PR-1906b to PR-1906f follow PR-1906 (admin-wide consistency).

## Order

1. Track A (PR-1901–1904), in parallel.
2. Track B, then Track C (returns and refunds need paid orders from PR-1902).
3. Track D (done) and Track E (B and C are done); PR-1940 is a small crash fix and can go any time.
4. Track F (D4 decided in PR-1959).
5. Track G when a batch of pain points is ready to fix. Recording a row does not start the code.
6. Tracks A–F are done; Track G has the 2026-12-16 batch planned. Suggested order: PR-1960b (done, hotfix to main), PR-1913c (done), PR-1913b (done), PR-1913f (done), PR-1913g (done), PR-1913d (done), PR-1913h (done), PR-1913i (done), PR-1913e (done), PR-1913j (done), PR-1906 (done), PR-1906b (done), PR-1906d (done), PR-1906e (done), PR-1906f (done), PR-1907 (done), PR-1905 (done), PR-1908 (done), PR-1958 (done), PR-1971b (done), PR-1918 (done), PR-1947 (done), PR-1972b (done), PR-1972c (done), PR-1997b (done), PR-1918h (done), PR-1918c (done, reviews), PR-1918c2 (done, back-in-stock), PR-1918d (done, orders), PR-1918d2 (done, returns), PR-1918d3 (done, transactions), PR-1918e (done, promotions), PR-1918e2 (done, coupons), PR-1918e3 (done, vouchers), PR-1918f (done, pages), PR-1918f2 (done, content blocks), PR-1918f3 (done, media), PR-1918g (done, jobs), PR-1918g2 (done, reindex runs), PR-1918g3 (done, inbound idempotency), PR-1918i (done, audit log grid), PR-1918i2 (done, audit labels, links and request id), PR-1906c (done, cache clear catalog and pickers), PR-1906c2 (done, key search and count), PR-1962b (done, SVG in the media library), PR-1962c (done, PDF in the media library), PR-1962c2 (done, product documents), PR-1962c3 (done, documents in product CSV), PR-1982b (done, untracked stock), PR-1982c (done, untracked on the merchant screens), PR-1982d (done, stock tracking in product CSV), PR-1983b (done, "In stock only" on storefront listings), PR-1983c (done, its shop setting), PR-1983d (done, Stock filter in the product list), PR-1948 (done, option labels: model, API, storefront), PR-1948b (done, option rows editor), PR-1948c (done, attribute CSV with labels), PR-1957 (done, enum option labels: model, editor, pages and email), PR-1957b (done, enum labels in JSON, the cart page and the admin order view), PR-1960c (done, rich text editor for pages and blocks). Gaps the PR specs left open, F39 and F40 are tracked in Phase 21 (`docs/phase-21-follow-ups/ROADMAP.md`, PR-2100).

## Outside the audit

Media, CMS, themes, and most of the admin UI were out of scope for the December audit. PR-1960 fixes a storefront/admin break found while saving an image: the library URL was `/media/...` and the catch-all answered `page not found`. PR-1961 is a merchant request: the header lists the header menu, and the editor picks pages, categories, and custom links. PR-1962 lets a `.ico` favicon into that library. PR-1963 puts a media-library image on the home category tile. PR-1964 makes the checkout country list follow active shipping zones. PR-1965 keeps the guest checkout draft in the browser tab when a later step loads a fresh page. PR-1989 makes `install.sh` ask the server questions, write `sslmode=require`, generate the media sign secret, and leave the storefront on. PR-1973 stops the browser from reusing an earlier cart page for five minutes.

| PR | Responsibility | Status |
| --- | --- | --- |
| [PR-1960](prs/PR-1960.md) | Serve public local uploads at the root-relative media URL; keep private keys on the signed route | done |
| [PR-1961](prs/PR-1961.md) | Header menu picker; stop listing every category beside that menu | done |
| [PR-1962](prs/PR-1962.md) | Accept `image/x-icon` in the media library so Site Identity can use an ICO favicon | done |
| [PR-1963](prs/PR-1963.md) | Category image from the media library, cropped to the home tile | done |
| [PR-1964](prs/PR-1964.md) | Checkout and saved addresses list countries from active shipping zones | done |
| [PR-1965](prs/PR-1965.md) | Keep the checkout draft in the browser tab across steps | done |
| [PR-1973](prs/PR-1973.md) | Do not let the browser cache the cart page | done |
| [PR-1989](prs/PR-1989.md) | Installer covers the server questions; the storefront defaults on | done |
