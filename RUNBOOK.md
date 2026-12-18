# Runbook

The operational guides live in [`docs/guides/`](docs/guides/):

- [**Deployment Guide**](docs/guides/DEPLOYMENT.md) — install, configure, run, scale, back up, and troubleshoot Shopanda
- [**Developer Guide**](docs/guides/DEVELOPER.md) — extend the platform via plugins, events, pipelines, and workflows
- [**Extension Points**](docs/guides/EXTENSION_POINTS.md) — which mechanism (events, hooks, pricing pipeline, checkout workflow, composition steps, registries) to reach for
- [**Merchant Guide**](docs/guides/MERCHANT.md) — manage products, orders, and day-to-day store operations

## Incident response

Symptom → check → fix, for the scenarios most likely to page someone. Each links back to the fuller reference section below it for detail this summary skips.

### Database unreachable

**Symptom:**
- At startup: `serve`/`worker` exits immediately, stderr `error: database: db: ping: <driver error>`. Both processes behave identically — neither retries, neither starts in a degraded mode.
- Mid-run: `GET /readyz` returns `503 {"status":"unavailable"}` while `GET /healthz` stays `200` — the process is alive but can't reach Postgres. Regular API requests on DB-backed routes return `5xx` with no single unifying log line; check `http.request` log entries for `status >= 500` on the affected routes.
- Worker process: repeating `worker.dequeue.failed` log lines, one per poll tick — the worker does **not** crash, it keeps polling indefinitely.

**Check:**
```bash
curl -s -o /dev/null -w '%{http_code}\n' localhost:PORT/healthz   # expect 200 — rules out a crashed process
curl -s -o /dev/null -w '%{http_code}\n' localhost:PORT/readyz    # 503 confirms DB unreachable from this process
pg_isready -h <host> -p <port>                                    # or: psql "$DATABASE_URL" -c 'select 1'
```

**Fix:** restore Postgres connectivity (network/credentials/DB itself). If the DB was down at process **start**, the process already exited and needs a manual/orchestrator restart once connectivity is confirmed. If it dropped **mid-run**, both `/readyz` and the worker self-heal on the next successful ping/dequeue — no restart needed. See ["Liveness vs readiness"](#liveness-vs-readiness) below for the full probe contract.

### Media directory not writable (PR-1975)

**Symptom:** with `media.storage=local`, `serve` or `worker` exits at startup with `media storage: localfs: media.local.base_path <absolute path> is not writable by user <user> (…): <cause>`. Before PR-1975 the process started and the first admin upload returned 500 (`localfs: mkdir: … permission denied`).

**Check:** the message names the absolute path and the process user. A relative `base_path` (default `./var/media`) is resolved from the working directory, so it often points into an install directory copied in as root.

**Fix:** either `chown -R <user> <path>` (or create it owned by that user), or set `SHOPANDA_MEDIA_LOCAL_BASE_PATH` to an absolute directory outside the web root owned by the service user. Restart. S3 storage is not checked at startup.

### CMS page or block lost formatting, a form or an embed (PR-1960b)

**Symptom:** after the update a CMS page or a rich-text block shows its text but not some of its markup: inline colours or layout (`style`), an embedded video or map (`iframe`), a form, an inline SVG, or a link whose address was not http, https, mailto, tel or relative. Saving the page in the admin returns the content without them.

**Check:** page content and rich-text block bodies are rebuilt from an allow-list, on save and when served (storefront pages and `GET /api/v1/pages/{slug}`). Kept: headings, paragraphs, line breaks, rules, bold / italic / underline / strike, sub / sup, small, mark, quotes, lists (ul, ol, dl), links (`href` http, https, mailto, tel or relative; `title`; `target="_blank"` gets `rel="noopener noreferrer"`), images (`src` / `srcset` https or relative, `alt`, `width`, `height`, `sizes`, `loading`), figure and caption, code and pre, tables (`colspan`, `rowspan`, `scope`), div and span, and `class` on all of these. Heading `id`s get the prefix `content-`. Everything else is removed, including `style`, event handlers, scripts, forms, iframes, objects, SVG and MathML, comments. Content nested deeper than 512 elements is removed entirely.

**Fix:** use classes from the theme instead of inline styles, and link to embedded content instead of embedding it. Pages are not rewritten in the database by the update; a page's stored HTML changes the next time it is saved.

### Page or block editor shows a plain HTML box, or refuses an image (PR-1960c)

**Symptom:** the page **Body** or a rich-text block **Body** is a plain textarea with no toolbar; or **Image** says the address is not https.

**Check:** the toolbar needs `/admin/vendor/squire.js` (served from the binary) and JavaScript. A proxy or CSP that blocks `/admin/vendor/` leaves the plain textarea, which still saves. The image message means the media storage URL of that asset is plain http on another host: the allow-list keeps only https or relative image addresses, so the page would drop it. Assets on the admin's own origin are inserted as a path and are fine.

**Fix:** let `/admin/vendor/` through; for images, serve media over https (`media.local.base_url` or the S3 public base URL).

### Product CSV image is not in the media library (PR-2131)

**Symptom:** `import:products` reports `line N: image_url "…": image URL is not a public image in the media library` (or the same for `gallery_images`) and skips that product. `line N: image_url and gallery_images need the media library (media storage is not available to this import)` comes with the log `import.products.media_storage_unavailable`.

**Check:** the URL must be exactly the asset URL of the active storage: `media.local.base_url` (or the S3 public base URL) + `/` + `assets.path`, e.g. `SELECT id, path FROM assets WHERE path = 'uploads/<id>/<file>';`. A thumbnail URL, another host, a private download file or a typed external URL does not match. URLs containing `|` cannot be used (it separates gallery URLs).

**Fix:** upload the picture in `/admin/media` and copy its URL, or fix the base URL in the CSV. For the storage warning, fix the media config the import CLI reads (same keys as `serve`: `media.storage`, `media.local.*` / S3 plugin). Image columns are create-only: an existing product with other images skips the slug (`image_url updates via CSV are not supported`); change them in the admin. `image_url` and `gallery_images` are reserved headers — an attribute column with one of those names is no longer imported as an attribute.

### Product CSV documents refused (PR-1962c3)

**Symptom:** `import:products` reports `line N: documents "…": document URL is not a public PDF in the media library`, `documents repeats …`, `documents has N files (at most 20)`, `documents has a title without a URL`, `documents: a document title may be at most 200 characters`, or `documents need the media library (media storage is not available to this import)` with the log `import.products.media_storage_unavailable`, and skips that product. `documents updates via CSV are not supported` skips an existing product whose list differs.

**Check:** each part of the cell is a URL, optionally `::Title`, parts separated by `|`. The URL must be the exact public URL of a PDF in the active storage, as for images above. An existing product's list is compared by files in order and default titles (`|` in a stored title compares as `/`, as export writes it).

**Fix:** upload the PDF in `/admin/media` and copy its URL; drop the column (or match the stored list) for existing products and change their documents on the product page. `line N: documents: save: …` means the product was created but its list was not saved: set it on the product page. `export:products` leaves `documents` empty and logs `export.products.media_storage_unavailable` when it cannot read the media storage.

### SVG upload refused or looks different (PR-1962b)

**Symptom:** an SVG upload in `/admin/media` returns 422, or the stored logo lacks colours or parts.

**Check:** the message says why. `SVG files with a DOCTYPE or entities are not accepted` (save without a DOCTYPE), `the SVG is not well-formed XML`, `SVG files must be UTF-8`, `SVG files may be at most 1048576 bytes`, `the SVG has nothing to show after unsafe parts were removed` (it held only scripts, embedded images or HTML), `the file is named .svg but is not an SVG image`, or `unsupported file type: text/…` (an XML or HTML file whose root is not `<svg>`). The upload audit entry (`media.upload`) has `sanitized: true` and `removed`: the number of elements and attributes taken out.

**What is removed:** every element not on the allow-list (`script`, `style`, `foreignObject`, `image`, `feImage`, animation, metadata, editor namespaces) with its content (`a` and `switch` keep their children); `on*` and other unknown attributes; `href` / `xlink:href` other than a `#fragment` in the file; `url(…)` that does not point to `#…`; inline `style` with `\`, `@`, `<`, `>` or `expression`; processing instructions and comments. Colours from a `<style>` block are therefore lost: re-export with presentation attributes. The original bytes are not kept.

**Serving:** local storage sends SVG with `Content-Type: image/svg+xml`, `nosniff` and `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; sandbox`. S3 cannot send that header, so SVG objects are stored with `Content-Disposition: attachment` (opened directly they download; `<img>` shows them). A CDN or proxy in front of `media.local.base_url`, or a custom storage plugin, should pass or add the same headers for `.svg`. Emails leave out an SVG logo and show the store name (most mail clients do not show SVG).

### PDF in the media library (PR-1962c)

**Symptom:** a PDF upload returns 422, or a PDF link downloads instead of opening.

**Check:** `PDF files may be at most … bytes` (raise `http.media_pdf_max_bytes` / `SHOPANDA_HTTP_MEDIA_PDF_MAX_BYTES`), `the file is named .pdf but is not a PDF` (the content is something else; a PDF file starts with `%PDF-`), or 413 when the body passes the route cap. A PDF cannot be chosen as a logo, favicon or CSV `image_url` / `gallery_images`: those return `media asset is not an image` or the CSV image error.

**Serving:** local storage sends a PDF with `Content-Type: application/pdf`, `nosniff`, `Content-Security-Policy: sandbox` and `Content-Disposition: inline; filename="…"`, so the browser's viewer shows it and script in it cannot run in the shop's origin. S3 stores public PDFs with the same inline disposition (no CSP). A CDN or a custom storage plugin should keep `inline` (or the file downloads) and may add the CSP. Private download PDFs keep their signed-URL behaviour.

### Product documents (PR-1962c2)

**Symptom:** a PDF listed on a product does not show under **Documents** on the product page, saving the list is refused, or a media delete is refused with `product document (…)`.

**Check:** the list lives in `product_documents` (`GET /api/v1/admin/products/{id}/documents`). A save is refused when a file is not a public PDF of the media library (`not a public PDF in the media library: <id>`), is listed twice, a title passes 200 characters, or a `titles` key is not a language tag. The page leaves out a row whose file is no longer a public PDF; a failed read is logged as `storefront.product_documents.failed` and hides the section. A save publishes `catalog.product.updated`, which purges the cached product page. Media delete names each product that lists the file; the table also refuses the row delete (`asset is listed as a product document`). Audit actions: `product.documents.read`, `product.documents.replace`.

### Media delete refused: used as a product image (PR-2124)

**Symptom:** deleting in `/admin/media` (`DELETE /api/v1/admin/media/{assetId}`) returns 409 `media file is used as a product image: Mug (mug), …; remove it from those products first` (at most 10 products, then `and more`). Before PR-2124 the delete went through and the product page showed a broken image.

**Check:** products of any status whose `attributes.image_asset_id` is the asset, whose `attributes.image_url` is its URL, or whose `attributes.gallery_images` holds an entry with that `asset_id` or `url`: `SELECT slug FROM products WHERE attributes->>'image_asset_id' = '<asset id>' OR attributes->'gallery_images' @> '[{"asset_id":"<asset id>"}]';`

**Fix:** pick another featured image or remove the gallery entry on each named product, save, and delete again. Category images and CMS blocks are not checked. A product saved with the asset at the same moment as the delete can still end up with a broken image (no lock). `media: product image check is not configured` (500) means a custom build did not wire `WithProductImages`.

### Homepage is a 404 (PR-1966)

**Symptom:** `GET /` returns 404 JSON while `/admin` loads.

**Check:** if the message is `storefront is switched off: set SHOPANDA_FRONTEND_ENABLED=true …`, the process runs with `frontend.enabled=false`. If it is the plain `page not found`, check `frontend.mode` / `SHOPANDA_FRONTEND_MODE`: `headless` skips HTML on purpose and gives no hint.

**Fix:** set `SHOPANDA_FRONTEND_ENABLED=true` (and `SHOPANDA_FRONTEND_MODE=ssr` or unset) in the env file and restart `serve`.

### Bad migration

**Symptom:** `./shopanda migrate` exits non-zero: `migrate <file>: exec: <pg error>` or `migrate <file>: record version: <pg error>`.

**Check:**
```bash
psql "$DATABASE_URL" -c "select version from schema_migrations order by version desc limit 5;"
```
The failing file is **not** in this table — each migration runs inside one transaction (`BEGIN` … exec … record version … `COMMIT`), so a failure rolls back cleanly and leaves the schema exactly as it was before that file ran.

**Fix:** fix the `.sql` file (or author a new corrective migration with the next numeric prefix — never renumber or edit an already-shipped one), then re-run `./shopanda migrate`. It only (re)attempts files not yet recorded, so retrying is safe. Exception: a statement that cannot run inside a transaction block (e.g. `CREATE INDEX CONCURRENTLY`) fails differently — Postgres may leave a partial object behind; inspect manually (`\d <table>`, `pg_stat_progress_create_index`) rather than assuming the same clean rollback applies.

There is **no down-migration mechanism** in this codebase. "Rollback" for a schema change means restoring from backup, not reversing a migration file — see [DEPLOYMENT.md's backup/restore commands](docs/guides/DEPLOYMENT.md) (`pg_dump` / `psql`).

### Rollback (deploy / migration / plugin config)

What actually exists today, so you don't go looking for tooling that isn't there:

| What broke | Rollback path | What does **not** exist |
| --- | --- | --- |
| Bad container image / deploy | Manually redeploy the previous known-good `sha-<commit>` / digest pin | No scripted rollback command anywhere in this repo — **keep a record of the last-known-good tag before every deploy**, nothing here tracks deploy history for you |
| Bad migration | Restore from backup (`pg_dump`/`psql`, see [DEPLOYMENT.md](docs/guides/DEPLOYMENT.md)) | No down-migrations, no `migrate down` |
| Bad plugin config | Revert the config flag/env var, then restart | No runtime plugin disable/enable API. `serve` degrades and keeps running (`plugin.init.failed` logged, other plugins unaffected); `worker`/`scheduler`/`search:reindex` instead **exit non-zero** on the same failure — either way, a restart is required after fixing the config |

### Webhook SSRF rejects

**Symptom:** admin create/update of a webhook endpoint returns a validation error `ssrf: destination address ... is not allowed` (or `ssrf: non-canonical IP host is not allowed`); or a delivery job repeatedly fails with `worker.job.failed` whose error contains `ssrf: destination resolves to disallowed address ...` — the domain looks fine but its DNS record currently resolves into a blocked range.

**Check:**
```bash
dig +short <endpoint-host>   # what does it resolve to right now?
```
Compare against the blocked ranges in ["Outbound webhooks (SSRF)"](#outbound-webhooks-ssrf) below (private/link-local/reserved/NAT64). Also confirm the endpoint is `https://` — a plain `http://` URL is rejected regardless of IP and can look like an SSRF false positive at a glance.

**Fix:** if the destination is genuinely private/reserved, this is the control working as intended — no fix needed. If it's a legitimate public endpoint that happens to resolve into a blocked range, **there is currently no allowlist or override** — onboarding it requires a code change to `internal/platform/ssrf`, not a config flag. Do not attempt to route around this check; escalate to engineering.

### Payment webhook refused (401 / 404) or Stripe startup error

**Symptom:** `POST /api/v1/payments/webhook/<provider>` returns 401 `webhook not configured for provider`; `POST /api/v1/payments/webhook/stripe` returns 404; or the API exits at startup with `payment.stripe.enabled requires SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET`.

**Cause (PR-1924):** the generic webhook route refuses a provider without `SHOPANDA_WEBHOOKS_SECRET_<PROVIDER>` (it used to skip verification, so anyone who knew a payment id could mark it paid). `manual` is accepted unsigned only with `SHOPANDA_WEBHOOKS_ALLOW_UNSIGNED_MANUAL=true` (local demos). The generic route never handles `stripe`; the Stripe route is mounted whenever its signing secret is set, even if Stripe is disabled for new checkouts.

**Fix:** set the provider secret (and sign with `X-Webhook-Signature`); for Stripe set `SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET` (`whsec_…` from the Stripe dashboard endpoint) or disable Stripe for new checkouts. Keep the signing secret configured while existing Stripe payments may still settle. Keep the Stripe API secret configured for refunds, including automatic refunds of late payments. Startup logs whether the webhook route and Stripe refunder are available. Disabling Stripe checkout also prevents unfinished confirmation pages from loading Stripe Elements. Previously submitted payments can still settle through the signed webhook. A provider refund requires the original provider reference. If it is missing, investigate the payment record before retrying. A 404 on `/webhook/stripe` means the signing secret is absent on this instance.

Check the effective Stripe publishable key after changing checkout settings. Use a `pk_test_` key with a test API key and a `pk_live_` key with a live API key. Both keys must belong to the same Stripe account. A missing or mismatched key hides Stripe from new checkouts and logs `checkout_method.publishable_key_unavailable`. If settings change after an order is placed, a mode mismatch on confirmation logs `storefront.checkout.stripe_key_mode_mismatch`. Disabling Stripe checkout prevents shoppers who have yet to submit card details from completing an existing Stripe payment. Coordinate a shutdown with shoppers who have open orders.

### Plugin payment stuck pending

- Symptom: an order with a plugin payment method stays unpaid after the shopper paid.
- The plugin's provider callback route must call `MarkPaid`. Check that route's logs and the provider's delivery log first; a plugin payment initiate that timed out (`plugin_method.timeout`, with `payment_id`) can leave the provider holding a payment the core recorded as failed. Reconcile by hand against the provider, using the payment id as the idempotency key.
- `plugin_payment.marked_failed` and `plugin_payment.settle_outcome` (late payment refunded or revived) record what the plugin port did.
- A `MarkPaid` repeat with the same provider ref is safe. `MarkPaid` returns `ErrPaymentRefunded` / `ErrPaymentNeedsRefund` / a conflict when the money was refunded as a late payment or the payment is failed and could not be revived: do not confirm that to the provider. The log event `plugin_payment.needs_manual_refund` (error level) means the money is held and must be refunded by hand at the provider.
- **Expiry (PR-2102):** serve checks every 15 min for payments of a plugin-registered method that are still `pending` 24 h after they were created (the payment window of the order's stock hold) while their order is still `pending`. It fails them through the same path as `MarkFailed`: `payment.failed` fails the order, gives back the coupon use and store credit, and revokes assignments; the stock hold was already returned by the reservation sweep at 24 h. Logs: `payment.pending_expired` (`payment_id`, `order_id`, `method`), `payment.pending_expiry.skipped` (the provider settled it meanwhile), `payment.pending_expiry.payment_failed` / `payment.pending_expiry.failed` (error; retried on the next run). A failed plugin payment whose order is still `pending` (its `payment.failed` handling did not finish) gets `payment.failed` again on each run.
- Not expired: core methods (manual / bank transfer, Stripe), payments of a method no loaded plugin registers (renamed or removed plugin; staff settle those by hand, below), and payments whose order is no longer `pending` (paid by hand, cancelled). Only serve runs the check; a deployment with several serve replicas runs it on each, and the payment row's optimistic lock lets one win.
- If the provider reports the payment as paid after it expired, `MarkPaid` treats it as a late payment: the order is revived when the stock is still there, else the payment is refunded or `ErrPaymentNeedsRefund` is returned (see "Late payment on a failed order").
- **Staff settle (PR-2103):** order detail → **Settle by hand** (`orders.write`): `POST /api/v1/admin/payments/{id}/mark-paid` with `{"reference":"…"}` (required, ≤128 characters, no control characters; the stored amount is used) or `/mark-failed` with an optional `{"reason":"…"}`. Only pending payments of a non-core method, including methods of a renamed or removed plugin; refused for manual and Stripe, and mark-paid is refused unless the order is `pending` or `confirmed`. They go through the same settle service as the plugin port (events `payment.completed` / `payment.failed`, source `admin.payment_mark_paid` / `admin.payment_mark_failed`). Audit: `payment.mark_paid`, `payment.mark_failed`. If the provider later calls `MarkPaid` with another ref, the plugin gets a conflict; with the same ref it is a safe repeat.
- `GET /api/v1/admin/payments?order_id=…` returns the order's payment (the order page uses it); `settle_by_hand` in the payment JSON says whether the actions apply. Without `order_id` it is the Transactions grid (PR-1918d3): `order`, `provider_ref` and `method` (case-insensitive contains), `status`, `sort` (`created_at` / `amount`, `-` for descending) and `total`; audit `payment.list` records the filters.
- **Warning:** if you cancel the order first and the provider later reports the payment as paid, `MarkPaid` completes the payment but the cancelled order cannot take it: the plugin gets `ErrPaymentNeedsRefund` and `plugin_payment.order_not_payable` is logged at error level; refund that payment at the provider. `ErrPaymentNeedsRefund` always means the core did **not** refund: it is also returned when the order is cancelled, failed or was already paid some other way (the provider charged twice is a different ref: a conflict). To list payments that hold money (completed on a cancelled or failed order; an order has one payment row, so there is no second payment to double-count):

```sql
SELECT p.id, p.order_id, p.method, p.amount, p.currency, p.provider_ref, o.status AS order_status
FROM payments p JOIN orders o ON o.id = p.order_id
WHERE p.status = 'completed' AND (
  o.status IN ('cancelled', 'failed'))
ORDER BY p.updated_at;
```

There is no flag on the payment: this query is the durable list (a payment you already refunded by hand stays in it until you mark it refunded). The first alert is an error log; provider retries of the same callback only log `plugin_payment.order_not_payable_repeat` at warn.

### Rate-limit / login lockouts

**Symptom:** a specific user gets `429` / `too many login attempts, try again later` on login; or general API clients get `429` / `rate_limited`.

**Check:** these are two different limiters — distinguish which one fired. Login lockout is keyed by **IP + normalized email** (`auth.lockout`); a single user locked out on login while their other API calls succeed is lockout, not the general HTTP rate limit. Confirm configured thresholds: `auth.lockout.max_failures` (default 10), `auth.lockout.window` (default 15m), `auth.lockout.store` (`cache` default, shared across instances; `memory` is single-instance only — logs `auth.lockout.store_memory` at startup if selected).

**Fix:** **there is no admin unlock endpoint or CLI command today.** The remediation paths that actually exist:
- Wait it out — lockout self-clears after one full quiet window (default 15 minutes) with no further failed attempts.
- `store=memory` only: restarting the affected instance clears lockout state — but for **every** locked-out key on that instance, not just the one you meant to clear.
- `store=cache`: technically clearable by deleting the backend cache key directly (`auth:lockout:` + SHA-256 of `"<ip>|<lowercased, trimmed email>"` — the email **must** be lowercased and trimmed exactly as the app does before hashing, or the deletion silently targets the wrong key: no error, key just isn't found, and the user stays locked out with no indication anything went wrong). This needs direct cache access and manually computing the hash — no supported tool does this for you, and this is not a safe first move under incident pressure. Prefer waiting it out (default 15 minutes) unless the situation genuinely can't wait.

For general `429`/`rate_limited` (not login-specific): with `rate_limit.driver=memory` (default) this is per-process and not shared across instances; `rate_limit.driver=redis` shares a sliding window of burst/rate seconds (capacity = burst) across instances. Redis errors default to fail-open (`rate_limit.on_error=open`) so an outage does not 429 the fleet — watch `shopanda_ratelimit_backend_errors_total`. If a shared NAT/proxy is causing false positives, set `rate_limit.trusted_proxies` so `ClientIP` is the rightmost untrusted hop — see ["Rate limiting and login lockout"](#rate-limiting-and-login-lockout) below.

### A permission-catalog or category-nav change isn't taking effect on some instances

**Symptom:** the admin roles editor's list of *assignable permissions* (not a role's actual grants — see below), or the storefront nav, shows the OLD data on some requests but not others. The category-nav case never lasts longer than about 45 seconds (its TTL). The permission-catalog case is different — see its own bullet below, it can persist well past 30 seconds if the cause is a plugin upgrade.

**Check:** this is PR-1040's L1 (in-process) cache, not a write failure — a write that actually failed would show the old data forever, not for a bounded window. This does **not** apply to granting/revoking a role's permissions: the roles editor (`GetRole`/`ListRoles`) reads straight from the DB, and enforcement on other replicas follows within 30 s — see ["A role's permission change isn't applied on some instances"](#a-roles-permission-change-isnt-applied-on-some-instances) below. Confirm which L1 use site is actually involved:
- Permission catalog (`adminrole.Service.Catalog()`, the roles editor's "assignable permissions" list — the permission *definitions*, not any role's assignments) — 30s TTL, but that TTL is **not** the actual staleness bound here: `rbac.Registry` (what it caches) is frozen after plugin `Init()` and never mutates again, so a stale catalog means a **new plugin version** shipped a permission and the OLD process just hasn't restarted yet — every TTL expiry just recomputes the SAME stale, pre-upgrade catalog. The real fix is restarting/redeploying that instance, not waiting; check `plugin.init.summary` in that instance's own startup logs to confirm.
- Category tree (`storefront.StorefrontHandler`'s nav) — 45s TTL, same as before PR-1040, and this one genuinely does bound the staleness (the underlying data actually changes at runtime). A category create/update/delete evicts this **immediately, but only in the process that handled that admin request** — see below for why.

**Fix:** HTTP `POST /api/v1/admin/cache/clear` with `{"all": true}` clears L1 only in the API process that handled the request. Other replicas keep their L1 until an in-process invalidation event or TTL expiry. The CLI cannot clear an API process's L1 (`app cache:clear --all` is a separate process: it flushes L2 only and has no L1 of its own). Two things remain true, and neither is a bug:
- **Within the process that made the change**, the category tree cache evicts immediately (subscribed directly to the category create/update/delete events) — if you're still seeing stale nav from that SAME instance past the eviction, it's not L1; look elsewhere.
- **On every OTHER instance/replica**, only the TTL above bounds the staleness unless you also POST `{"all": true}` to that replica — `internal/platform/event.Bus` is in-process only (no Redis pub/sub, no network I/O; every replica runs its own independent instance), so the eviction signal from one instance's write never reaches another instance's memory. Waiting out the TTL (worst case ~45s) is the usual remediation; a full-clear on one replica does not flush the others. See `docs/guides/DEVELOPER.md`'s "When it's safe to use the L1 (in-process) cache" for the full design reasoning.
- The permission catalog case above is different: there is no write to wait out, so don't wait — restart/redeploy the stale instance.

### A role's permission change isn't applied on some instances

**Symptom:** after granting or revoking a permission in the roles editor, some requests still get the old answer (403 or allowed).

**Check:** the API process that saved the change applies it at once. Every other `serve` replica reloads role permissions from the database every 30 s (PR-1936), so the old answer may last up to 30 s there. Past that, look for `adminrole.reload.failed` warnings in that replica's logs: a failed reload keeps the permissions it already had and tries again on the next tick. A read that takes longer than 30 s is cut off and logged the same way (error `context deadline exceeded`, PR-1946); it does not hold up role changes on that replica. The worker checks no permissions and does not reload.

**Fix:** wait 30 s; if `adminrole.reload.failed` repeats, fix database access for that replica (or restart it, which loads permissions at boot).

### An extension field change isn't applied on some instances

**Symptom:** after creating, changing (for example visibility → private) or deleting an extension field in the admin, some API responses or worker jobs still use the old definition.

**Check:** the API process that saved the change applies it at once. Every other `serve` replica, and the worker when it loads order-line extensions (plugins with `CapOrders`), reloads field definitions from the database every 30 s (PR-1937), so the old definition may last up to 30 s there. Past that, look for `extension.field_reload.failed` warnings in that process's logs: a failed reload keeps the definitions it already had and tries again on the next tick. A read that takes longer than 30 s is cut off and logged the same way (error `context deadline exceeded`, PR-1946); it does not hold up field changes in that process. A field a plugin registers in code is never changed or removed by the reload; in a process that runs that plugin, the code definition wins, as at boot.

**Fix:** wait 30 s; if `extension.field_reload.failed` repeats, fix database access for that process (or restart it, which loads definitions at boot).

### A list (enum) field shows its value instead of the label

**Symptom:** the add-to-cart form, the cart page, an account or confirmation page, the order email or the admin order view shows an option's value (`gold_matte`) where the merchant set a label (PR-1957).

**Check:** the option needs a label for the shopper's language or a default label (Settings → Extension Fields → the field); without one, the value is shown by design. Labels are part of the field definition, so other instances pick them up on the 30 s reload above. Product pages in the full-page cache show the new texts once the cache is cleared or the entry expires. A line saved with a value that was later renamed shows the old value: renaming a value does not change saved lines. The admin order view and the `value_label` in the cart and order JSON use the request language (`?lang=` or the browser's Accept-Language), else the store language (PR-1957b): a staff browser in another language shows the default label or the value.

**Fix:** add the label and save; clear the page cache if product pages must change at once.

### A shopper reports seeing someone else's data

**Symptom:** a storefront page (PDP, category, search, CMS, home) shows another customer's name, cart, order, or a CSRF token that isn't theirs. Treat this as the same severity class as SSRF/lockout — shared HTML was served from the full-page cache (PR-1044).

**Check:**
- Confirm the route is on the FPC allowlist (`/`, `/products`, `/products/{slug}`, `/categories`, `/categories/{slug}`, `/search`, `/pages/{slug}`). Off-allowlist routes are never stored; if the leak is on `/cart`, `/checkout`, or `/account`, it is not FPC.
- If `SHOPANDA_DEV_MODE=true` or `cache.full_page.expose_header=true`, inspect `X-Shopanda-Cache: HIT` on the leaked response.
- Dump the cached body (or a HIT response) and search for `csrf_token` values, customer IDs, and display names. Cached shells must be generic: guest vs authenticated chrome only, no per-customer data. Personal bits belong in fragments (PR-1045).
- Confirm vary is only store/language/currency/`guest|authenticated` — a key that includes a session or customer ID is a bug (and also destroys hit rate).

**Fix:** disable immediately with `SHOPANDA_CACHE_FULL_PAGE_ENABLED=false` (or `cache.full_page.enabled: false`) and restart `serve` (FPC is off by default). Flush stored pages: `POST /api/v1/admin/cache/clear` `{"prefix":"fpc:"}` or `{"all": true}` (the latter also clears this process's L1). Do not re-enable until the leaked field is moved to a fragment (`{{fragment "…"}}` / `/fragments/…`) or the route is removed from the allowlist. See `docs/guides/DEVELOPER.md` "Full-page cache" and "Fragments (ESI-equivalent)".

### Signed-in logout returns 403 with full-page cache on

Cached shells ship an empty `csrf_token` until htmx loads `GET /fragments/csrf` (which also mints `shopanda_csrf` when missing). A 403 on logout usually means the fragment never ran or the cookie was blocked.

**Check:**
- Browser network: `/fragments/csrf` is 200 and sets/refreshes `shopanda_csrf`; the logout form’s hidden input is non-empty before submit.
- Theme includes `hx-get="/fragments/csrf"` **inside** the logout form — a path mention elsewhere on the page is not enough; FPC refuses logout forms without that in-form hole.
- JS/htmx is available for authenticated FPC chrome; without it, logout stays empty and POSTs 403. Default theme vendors `themes/default/static/js/htmx.min.js` (1.9.12).

### Cache appears stale after a product/price/content change

**Symptom:** storefront PDP/PLP/CMS/home still shows old price, name, or copy after an admin save, even though the DB is correct. Full-page cache (PR-1044) is serving a HIT; tag invalidation (PR-1046) should have purged it.

**Check:**
- Confirm FPC is enabled (`cache.full_page.enabled` / `SHOPANDA_CACHE_FULL_PAGE_ENABLED`). If off, the stale page is not FPC.
- Confirm the change path publishes an event the FPC subscriber listens to: product create/update, price upsert, stock update, category create/update/delete, CMS page create/update/delete. `fpc:footer` is purged when a shown footer item of type page points at the changed page and its slug or active flag changes, or when that page is created or deleted. Shown means the footer menu is active and every ancestor item is active. A body-only edit, a hidden child, an inactive menu, and a URL item stay on `page:<id>`. A failed sync handler on the page event (for example a claimed rewrite) still runs the async purge. Content-block-only edits have **no** domain event today — tag purge will not fire for those.
- Store identity writes (legal name, any address role, tax id) purge `identity:<store_id>` on a detached context. Each attempt has its own 2s cap and is retried once, unless the first error is a deadline. Log `store_identity.fpc_purged` (failure: `store_identity.fpc_purged.failed`). The row is already saved; a failed purge is not a clean admin success. Saving the **footer** menu purges `fpc:footer` the same way (`menu.footer.fpc_purged`) immediately after the replace, before the follow-up read. Saving the **header** menu purges `fpc:header` the same way (`menu.header.fpc_purged`, PR-2120). Every page whose chrome read the header menu carries `fpc:header`, also when the menu was missing, inactive or empty (the theme nav is shown); a header menu load or resolve failure logs `storefront.header_menu.load_failed` and skips the full-page store. A CMS page slug change does not purge `fpc:header`: a header item of type page keeps the old link until the next header save or TTL. The imprint is read from the database on each full-page miss.
- Saving a recommendation switch (**Marketing → Recommendations**, `marketing.similar_products.enabled`) purges `fpc:recommendations`, which every product page carries (`config.recommendations.fpc_purged`; failure `config.recommendations.fpc_purged.failed`, the setting stays saved). With the similar-products block on, a product page also carries `fpc:listing` and the `product:<id>` of each shown card, so a product save or a category change refreshes it. The upsell and cross-sell switches (`marketing.upsell.enabled`, `marketing.cross_sell.enabled`) purge the same tag. Saving a product's related products (`PUT /api/v1/admin/products/{id}/relations`) publishes `catalog.product.updated` for that product, so its page drops; shown upsells carry their own `product:<id>`. The cart page is never full-page cached.
- Saving a tax setting (**Settings → Tax** rules: `tax.included`, `tax.default_class`, `tax.display_tax_rate`, `tax.display_net_price`, `tax.display_tax_amount`) purges `fpc:tax-display`, which every product page carries (`config.tax_display.fpc_purged`; failure `config.tax_display.fpc_purged.failed`, the setting stays saved; PR-1913d). Saving or deleting a tax **rate** purges it too (`tax_rate.tax_display.fpc_purged`, PR-1913h); listing and search pages carry it as well.
- Product CSV (PR-2132): `upsells` / `cross_sells` (slugs separated by `|`, at most 20) set the lists of products the file creates, after every product of the file is created; no event is published (a new product has no cached page). Errors: `upsells: product "x" is not in the shop or this file` (product skipped); `upsells: product "x" was not imported; upsells not saved` (the listed product of the same file failed — the new product exists without that list; set it in the admin); `upsells updates via CSV are not supported` (an existing product with another list; the slug is skipped). Export writes the stored lists as slugs (`ListRelatedForProducts`). `upsells` and `cross_sells` are reserved headers — an attribute column with one of those names is no longer imported as an attribute.
- Logs: look for `cache.fpc_invalidation.done` (or `.error`) with the expected `product:` / `category:` / `page:` / `fpc:listing` / `fpc:navigation` / `fpc:footer` / `fpc:header` tag around the save time. Missing log ⇒ event not published or subscriber not registered. Product/category create also purges the shared listing/navigation shells so new entities are not stuck behind an old PLP/nav HIT until TTL.
- Immediate remediation while investigating:
  - Prefer tag clear for “everything that rendered this entity”: `POST /api/v1/admin/cache/clear` `{"tag":"product:<id>"}` / `category:` / `page:` / `identity:<store_id>` / `fpc:listing` / `fpc:navigation` / `fpc:footer` / `fpc:header` / `fpc:recommendations` (`cache.write`).
  - `purge-url` deletes the **exact** path (+ filtered query) × store × language × guest/auth keys (store defaults, `?lang=` if present, and `en`). Bare `/products` does **not** clear `?page=2`, `?sort=…`, or other listing variants — pass the full query (including `attr_*` codes that were on the allowlist when cached), or use tag/prefix clear. Accept-Language-only variants still need an explicit `?lang=` on the purge path. API: `POST /api/v1/admin/cache/purge-url` `{"path":"/products/the-slug"}` (`cache.purge_url`); CLI: `app cache:purge-url /products/the-slug`.
  - Nuclear: `{"prefix":"fpc:"}` or `{"all": true}`.

**Fix:** restore event publishing / tag wiring on the write path if a tag was never written or an event never fired. Purge-by-URL is a path-scoped escape hatch, not a whole-PLP broom; do not leave a known miss permanently on TTL alone.

In `SHOPANDA_DEV_MODE`, theme watch reloads templates and then deletes `fpc:` keys plus the in-process category-nav cache. If HTML still looks stale after a template edit, confirm watch is running in that process and that you are not hitting a second replica without watch.

### Headless CORS looks wide open

**Symptom:** a browser on another origin can call `/api/v1` with shopper cookies, or every `OPTIONS` returns 204.

**Check:**
- `http.cors.allowed_origins` / `SHOPANDA_HTTP_CORS_ALLOWED_ORIGINS`. Empty means no CORS headers.
- `*` is anonymous only (`Access-Control-Allow-Origin: *`, no credentials). Combining `*` with `allow_credentials: true` disables the wildcard.
- Credentials require an explicit origin list. `/api/v1` is **not** CSRF-checked — do not enable cookie credentials unless you add CSRF or stay on Bearer.
- CORS is storefront prefixes only. Admin/setup/webhooks/docs must not show `Access-Control-Allow-Origin`.
- Unmatched preflights must fall through (not 204).

See [HEADLESS.md](docs/guides/HEADLESS.md).

### Full-page cache hit rate unexpectedly low

**Symptom:** `shopanda_fpc_requests_total` hit rate (`hit / (hit+miss)`) looks poor for allowlisted routes, or **Operations → Cache → Full-page cache** hit rates look poor after traffic.

**Check:**
- Use the hit/(hit+miss) definition — do **not** treat rising `bypass` (logged-in SkipStore, unsafe HTML, attr-allowlist errors) as an FPC regression.
- Vary-key cardinality: keys include store × language × currency × auth. Since PR-2230 the language is one of the store's languages (primary + extra), so unknown `?lang=` / `Accept-Language` values no longer add keys; many stores or many extra languages still multiply them.
- TTL too short (`cache.full_page.ttl` / per-route `route_ttl`) — pages expire before reuse (soft expiry becomes miss after delete).
- Allowlist coverage: only templates in the FPC allowlist are cached; everything else never appears in these counters.
- Rising `shopanda_fpc_backend_get_errors_total` (or process-local `backend_get_errors` / Get-failure logs): cache backend issues — fix Redis/Postgres, not TTL. Request outcomes stay hit/miss/bypass when a page was still served.

**Fix:** tighten language/store vary inputs, raise TTL if product freshness allows, add missing templates to the allowlist deliberately, and fix bypass causes (logs: `storefront.fpc.*`).

### A cacheable-looking page never gets cached

**Symptom:** a public GET storefront page always shows `X-Shopanda-Cache: BYPASS` (when exposed) or never appears as an FPC key under `fpc:v1:`.

**Check:**
- Is the route on the allowlist (`/`, `/products`, `/products/{slug}`, `/categories`, `/categories/{slug}`, `/search`, `/pages/{slug}`)? Fail-closed: forgotten == deliberately excluded from the outside.
- Deny prefixes (`/cart`, `/checkout`, `/account`, `/fragments`, …) win even if someone adds the template. Guest `GET /cart` is `Cache-Control: no-store` as well (PR-1973). A cart that changes only after a browser reload is this header, not a full-page-cache hit.
- FPC enabled? `cache.full_page.enabled`.
- Response actually storable (200 HTML, under size cap, no CSRF/PII holes, CSP nonce storable)?
- A store-identity or footer-menu load failure skips the cache on purpose (`storefront.identity.load_failed`, `storefront.footer_menu.load_failed`). The page still returns 200 with those blocks empty.

**Fix:** add the template only if it is safe to share; otherwise keep it uncached. Do not lower safety checks to force a HIT.

### Stale content despite tag invalidation

**Symptom:** same as “Cache appears stale…” but logs show `cache.fpc_invalidation.done` and/or `shopanda_fpc_purge_total{trigger="tag_invalidation"}` is rising on **serve and/or worker** scrapes (keys deleted — not soft-TTL).

**Check:**
- Did the **entity's tag** attach when the page was stored? A render that omits `product:` / `category:` / `page:` / `fpc:listing` / `fpc:navigation` / `fpc:footer` / `fpc:header` / `identity:` leaves a page that purge-by-tag cannot find — confirm tags on write (storefront `AddPageTags`). Identity, footer and header tags are written only after those loads succeed.
- Search lag: event-time purge can refill from a still-stale index before reindex finishes; post-index purge (`AfterProductsIndexed`) should clear again — check reindex job completion.
- Wrong vary key still serving (other language/auth) — purge-url language expand or tag clear.
- Serve admin “Keys purged (tag)” can stay near zero while the worker scrape shows healthy tag deletes — always check both processes.

**Fix:** fix tag attachment on the render path; wait for / trigger reindex; use tag clear or purge-url for the exact vary.

### Why can't I add this product to cart

**Symptom:** storefront or API add-to-cart / qty increase returns **422**. Greppable messages operators see (qty **decrease** / **remove** skip purchase checks, but pricing or tax errors in the remaining cart can still block them):

| Message | Usual cause |
| --- | --- |
| `product is not available for purchase` | Status not `active` (always-on) |
| `grouped products are not purchasable` | Grouped **parent** (always-on; sell member SKUs) |
| `product requires a linked parent and is not purchasable` | Empty assignment context, or required **bundle leaf** with the flag (always-on) |
| `downloadable product has no attached file and is not purchasable` | No attached file, or required bundle leaf missing a file (always-on) |
| `product is not currently purchasable` | Purchasable axis false under enforce: AutoBasis (`no_stock` / `no_price` / `status_inactive`), forced-`hidden` Purchasable, or missing visibility snapshot — **only when enforce is on** (facts unwired when enforce is off) |
| `cart item already has a different linked parent assignment` | Second add, qty increase, or guest-claim merge (`mergeIntoCustomerCart`) onto a line that already has a different stamp |
| `only ` / ` available` (N varies; e.g. only 3 available) | Qty above available stock |
| `price is not available` / `bundle cannot be reserved` | Missing unit price in the cart currency (a row in another currency does not count; Settings → General → Store warns and can relabel those rows, PR-1972) / dynamic-bundle reserve fail |
| `linked parent is not eligible for this product` / `linked parent instance is not owned by this customer` / `sign in to assign this product to an owned instance` / `linked parent product does not match the selected instance` / `cannot assign a unit that is on an open or refunded return` | Named-parent `CheckPurchase` (assignment) |
| `tax calculator: no "digital" rate` / `is 0 bps` / `refusing 0% VAT` | Digital-tax fail-closed (PR-1076) during cart recalculate |

**Check:**
1. Open the product in admin (`/admin/products/{id}`). Confirm **Status** is `active` — draft/archived fail even when visibility enforce is off (PR-1054). Always-on (enforce irrelevant): Status, grouped parent, linked-parent empty context, missing downloadable file — match the 422 strings above.
2. **Purchasable AutoBasis** (`no_stock` / `no_price` / `status_inactive`) is live **only with** `catalog.visibility.enforce: true` (or `SHOPANDA_CATALOG_VISIBILITY_ENFORCE=true`). Do **not** list `requires_linked_parent` / `no_downloadable_file` as AutoBasis inputs — those are separate always-on gates (admin badge may still show them). Modes are always editable; see ["Catalog visibility enforcement"](#catalog-visibility-enforcement-pr-1057).
3. Linked-parent 422 → ["Why isn't my ticket sellable"](#why-isnt-my-ticket-sellable) (assignment stamp / deferred vs named parent). Conflicting stamp on a second add, qty increase, or guest-claim merge → `cart item already has a different linked parent assignment` (table above).
4. Downloadable with no file: **Downloadable files** tab must show ≥1 attachment (PR-1074 language) — not the grants section (grants are for “paid, no grant”).
5. Grouped parents are never purchasable by design; sell the member SKUs (**Grouped** tab).
6. Bundle: required leaves inherit the linked-parent / missing-file always-on rejects. Digital SKUs: a missing/zero digital VAT rate fails closed at add (PR-1076) even when stock/price look fine.

**Fix:** restore stock + price + active when enforce is on and AutoBasis is the miss; for SEO OOS keep Catalog/Search/Individually force-`visible` and leave Purchasable `auto`/`hidden` — do **not** force Purchasable `visible` as the cart fix. Clear `requires_linked_parent` or stamp a valid assignment context; attach a downloadable file before expecting purchasability. Detail: ["Catalog visibility enforcement"](#catalog-visibility-enforcement-pr-1057).

### Why is this product not visible

**Symptom:** product missing from PLP/category/search/suggest/carousel/sitemap, or PDP / variants / reviews return **404**, while admin still shows the product.

**Check (four-axis default-rule checklist — PR-1055):**
1. **Admin vs storefront:** admin always sees every product. Storefront **axis** gates (Catalog / Search / Individually / Purchasable) apply only when `catalog.visibility.enforce` is on. With enforce **off**, search applies **no** visibility-axis filter; sitemap still **status**-filters to active; Individually (PDP 404 for hidden modes) only after enforce. A "hidden" mode is preview-only (admin caption **"Enforcement off — preview"**). Status = active (PR-1054) still applies to public reads either way.
2. On the **Visibility** tab, walk each axis that should apply to the missing surface:
   - PLP / category / carousels → **Catalog**
   - Search / suggest → **Search**
   - Direct PDP → **Individually**
   - Cart/checkout → **Purchasable** (separate incident above)
3. For each axis in mode `auto`, AutoBasis needs **active** + stock qty > 0 + a price (category assignment is off by default). **Grouped parents** never resolve `HasPrice` / `QuantityPositive` under AutoBasis — force Catalog/Search/Individually `visible` or they vanish from PLP under AutoBasis. Virtual/downloadable use their **own** stock row; force-visible on a display axis ≠ sellable at zero stock. Failure codes under the axis name the miss. Mode `hidden` hides that axis **once enforce is on**; with enforce **off** it is badge/preview-only (same as Check 1). Mode `visible` on a draft/archived product still shows **"Forced visible — not live (product inactive)"** — public reads stay active-only.
4. **Canonical cutover:** migrate → full `search:reindex` → **then** enable enforce. Never enable first. See ["Search reindex"](#search-reindex-searchreindex) (PR-1079). After enforce is correctly on, on-save reindex (PR-1080) keeps stock/price/file edits fresh — a full reindex is not required for every later edit.
5. Stale PLP after restock/price: FPC may still be serving a HIT — see ["Cache appears stale after a product/price/content change"](#cache-appears-stale-after-a-productpricecontent-change).

**Fix:** flip Status to `active`; fix stock/price (or force Catalog/Search/Individually `visible` for SEO-critical OOS / grouped parents while leaving Purchasable `auto`/`hidden`); follow migrate → full reindex → enable enforce; then rely on on-save reindex for ongoing edits. Full operator notes: ["Catalog visibility enforcement"](#catalog-visibility-enforcement-pr-1057).

### Why isn't my ticket sellable

**Symptom:** a ticket (or other child SKU) with **Requires linked parent** cannot be added to cart / fails checkout with `product requires a linked parent and is not purchasable`, even when stock, price, and Status look fine. Admin Purchasable badge may show `requires_linked_parent` — **expected** when the flag is on and admin resolve uses empty assignment context; that is not the fault by itself.

**Check:**
1. Product edit form: **Requires linked parent** checkbox is on (core field). Flag + empty assignment context → always-on 422 (enforce irrelevant).
2. **Default theme** (`themes/default/templates/product.html`) posts a stamp only after the shopper chooses one. **Add to cart** stays disabled until then, and `assignment_deferred` is not posted unless **Assign later** is selected. The choice needs JavaScript. A signed-in page loads owned cards from `GET /api/v1/account/assignment-parents?child_product_id=&limit=20`. That route returns one window of order headers. The page follows `next_before` and `next_before_id` while `has_more` is true, and stops after 5 pages (100 headers). That stop says “Showing the newest matches.” when a card is listed, and the no-cards sentence when none were. `has_more` is set only when another header was left unread. Omitting `limit` still uses a page of 20, not a full history scan. A failed add does not freeze the card list. Guest HTML does not send that request. A failed or incomplete list writes into the linked-card note, not `#product-cart-status`, and does not fall through to a deferred post. The product HTML does not list those cards, because the full-page cache distinguishes guest from signed-in and not one customer from another. The first successful add locks the stamp and disables **Add to cart**. A later add with a different stamp returns 422 and tells the shopper to remove the line and add it again. A deferred line and a parent-unit line both reject quantity above 1. Sign-in drops a guest line whose stamp conflicts, and it drops a guest card when the customer line is already above quantity 1. It keeps the other lines, copies extensions when it stamps a quantity-1 line, deletes the guest cart, and shows the dropped product names on the next storefront page. Every page that renders the storefront layout clears that notice, including home and listing. The full-page cache skips a response that still has the cookie. The form does not post `assignment_parent_product_id`. A bundle that is not flagged shows the same choice when one required component has Requires linked parent. The owned-card request uses the bundle product id, and that card must be eligible for that leaf. When two or more required components have the flag, the page offers Assign later only and the add, checkout, and order creation refuse `assignment_parent_unit_id`. An optional leaf does not ask for a choice. `import:bundle-components` attempts to purge that kit's full-page cache and product cache after the rows are written and exits non-zero if a kit page delete does not finish (Phase 12 PR-1097). `cache_status` is `purged`, `skipped`, `timed_out`, or `failed`. Search for that kit still waits for `search:reindex`. A child theme that replaces `product.html` has to stamp the same fields itself.
3. Split the stamp kinds:
   - **Deferred** (`assignment_deferred`): eligibility/`CheckPurchase` is skipped at cart time; bind later via **Sales → Assignments**.
   - **Named parent** (`assignment_parent_product_id` and/or `assignment_parent_unit_id`): must pass `CheckPurchase` (sign-in, ownership, eligibility, no open RMA as applicable).
   - If both deferred and a parent id/unit are set, `CheckPurchase` still runs because the parent id/unit is present.
4. **Linked eligibility** tab: rules matter for named-parent purchase and post-purchase assign; they do **not** alone make the SKU purchasable without a stamp.
5. Second add, qty increase, or guest-claim merge onto a line that already has a **different** stamp → 422 `cart item already has a different linked parent assignment` (see cart Greppable table).

**Fix:** turn the flag off if the SKU should sell standalone. On the default theme, choose Assign later or an owned card before Add to cart. A custom theme posts `assignment_deferred` or `assignment_parent_unit_id` (and `assignment_parent_product_id` only when that client names a catalog parent). One required flagged bundle leaf uses that same choice on the default bundle page. Phase 12 PR-1096 is still open. When it lands, an exploded kit with two or more required flagged leaves asks for Assign later or one owned card on each ticket (`assignment_leaf_deferred_<product id>` or `assignment_leaf_unit_<product id>`). JSON `assignment_leaves` uses `defer` or a unit id. A kit that stays one order line stays Assign later only. One parent unit on the kit line is still refused when more than one ticket needs a card. An optional leaf does not ask for one. `import:bundle-components` attempts to purge that kit's full-page cache and product cache after the rows are written and exits non-zero if a kit page delete does not finish (Phase 12 PR-1097). `cache_status` is `purged`, `skipped`, `timed_out`, or `failed`. Search for that kit still waits for `search:reindex`. Complete eligibility rules and Assignments for card↔ticket ops. Specific RequiresLinkedParent case of ["Why can't I add this product to cart"](#why-cant-i-add-this-product-to-cart).

### A shopper sees "Sorry, something went wrong" on an account page

**Symptom:** sign-in, register, profile, password, email change, addresses, preferences, order claim or a return request shows the generic sorry text.

**Check:** logs for `storefront.account.error` (with `path`). It holds the real error. Known errors (validation, wrong password, conflict, not found, rate limit) show their own message without a code prefix and are not logged there (PR-1998).

**Wording:** account page errors are shown as sentences (capital letter, full stop). The active theme's `theme.yaml` can replace any of them, and the sorry text, under `storefront.messages` (PR-2121); a missing entry keeps the English text. After editing `theme.yaml`, reload the theme (theme activate, or restart). Only the active theme's file counts: a child theme does not inherit its parent's `messages`.

## Backorders (PR-1982)

- Migration `145_backorders.sql` drops the `stock.quantity >= 0` check, adds `product_stock_settings` and `order_items.backordered_qty`. Run it before the new code.
- Shop setting: config key `inventory.backorders` (`allow` / `refuse`, missing = refuse), edited in **Settings → Inventory** (`GET`/`PUT /api/v1/admin/stock-settings`, settings permission). Product override: `GET`/`PUT /api/v1/admin/products/{id}/stock-settings` (`backorders`: `""` = use shop setting, `allow`, `refuse`; `backorder_limit`: null = no limit).
- A negative `stock.quantity` is units owed. It stays the sellable quantity (D4): holds still subtract from it, a release adds back. The admin entry and stock CSV still reject a negative number.
- Saving the shop setting deletes the page-cache tag `fpc:stock-rules` (product pages). Saving a product's rules publishes a stock event for that product (page cache + search refresh).
- Not backorder-aware: dynamic-bundle components, and the late-payment revive (a payment arriving after the order failed still needs stock on hand, else it is refunded as before).
- `catalog.visibility.enforce`: a product that sells on backorder counts as having stock (AutoBasis `no_stock` does not fire).

## Zero-stock display (PR-1983)

- Migration `146_zero_stock_display.sql` adds `product_stock_settings.zero_stock_display` (NULL = use shop setting).
- Shop setting: config key `inventory.zero_stock_display` (`hide` / `out_of_stock` / `show_zero`, missing = `out_of_stock`), in **Settings → Inventory** and `PUT /api/v1/admin/stock-settings` (`zero_stock_display`, omitted = keep). Product: `zero_stock_display` on `PUT /api/v1/admin/products/{id}/stock-settings` (`""` = use shop; the PUT replaces all product fields).
- *Hide* applies when the product has nothing in stock (search `in_stock` false) and does not allow backorders; grouped, virtual and downloadable products are never hidden. Storefront listings, search, suggest and product carousels leave it out; the product URL still opens.
- Postgres search checks this live. **Meilisearch** stores `hidden_zero_stock` on the document (filterable): after changing the shop setting, or after the upgrade, run `search:reindex`. A product's own change and its stock changes reindex that product through the stock event. Documents without the field are shown (fail-open).
- Page cache: listings and carousel pages carry `fpc:stock-rules` (purged on shop save and when a product's display changes). A stock change of a product set to *Hide* also purges `fpc:listing`.
- **In stock only** (PR-1983b): storefront listings (`/products`, `/search`, category pages) take `in_stock=1` (also `true`/`yes`; anything else is off) and pass search filter `in_stock: true`. It keeps the search `in_stock` rule: stock above zero, untracked with a variant, or a dynamic bundle that can be assembled; backorder-only products are left out. Postgres checks it live in the result, total, facet and range queries; Meilisearch filters the indexed `in_stock` field (`search:reindex` after the upgrade only if documents predate PR-1955). The JSON search API (`GET /api/v1/search`) does not take it.
- Shop setting (PR-1983c): config key `inventory.in_stock_filter` — `show` (missing or unknown), `hide` (no chip; `in_stock` in the URL is ignored) or `on` (a listing without `in_stock` is filtered; `in_stock=0`, or any value that is not true, turns it off and links keep it). In **Settings → Inventory** and `PUT /api/v1/admin/stock-settings` (`in_stock_filter`, omitted or empty = keep; another value is 422). Read once per listing request; a read error shows the chip, off. Saving purges `fpc:stock-rules`, which listings carry.
- Admin product list (PR-1983d): `GET /api/v1/admin/products?stock=in_stock|out|backorder|untracked` (other values 422; `include_total` counts the same filter; audit detail `stock`). One state per product, checked live: `untracked` is the Inventory screen's rule (`variantStockUntrackedSQL`); `in_stock` is search `in_stock` for tracked products; `backorder` is a tracked product with nothing in stock and a variant (own stock, not a dynamic bundle) that `variantSellableSQL` still sells, a missing stock row counting as 0; `out` is the rest. Grouped products match none. The UI keeps the choice for the visit, not in the address.

## Back-in-stock alerts (PR-1984)

- Migration `147_back_in_stock.sql` adds `product_stock_settings.back_in_stock` (NULL = use shop, `off`) and table `back_in_stock_subscriptions` (`pending` → `confirmed` → `notified`, or `unsubscribed`; the email and consent text are stored per sign-up; rows go with their product or customer).
- Shop switch: config key `inventory.back_in_stock` (`true`/`false`, default off), **Settings → Inventory** and `PUT /api/v1/admin/stock-settings` (`back_in_stock`, omitted = keep). Product: `back_in_stock` (`""` / `"off"`) on the product stock-settings API; its GET also returns `back_in_stock_waiting` (`confirmed`, `pending`).
- Storefront routes: `POST /back-in-stock` (sign-up), `GET|POST /back-in-stock/confirm` and `/back-in-stock/unsubscribe` (GET shows a button, POST acts, so mail scanners do not confirm). Links carry an HMAC token signed with the JWT secret key material; the confirm token expires after 48 h, the unsubscribe token does not. **Rotating `auth.jwt_secret` breaks links in emails already sent.** `server.public_base_url` must be an absolute http(s) URL or sign-ups fail.
- Limits: 5 sign-ups per address per hour (service). Add a `per_route` entry for `/back-in-stock` (see `configs/config.example.yaml`) for a per-IP ceiling.
- Sending: job `inventory.back_in_stock.notify` (worker). A stock event (`inventory.stock.updated`) for a product with confirmed sign-ups queues it for that product; the scheduler task `inventory.back_in_stock` (every 15 min) queues a run over all products, which covers stock CSV imports and ERP sync (they publish no stock event). A run marks each ready sign-up `notified` before it queues an `email.send` job with a stable id, so a rerun never sends twice; a queue failure puts the sign-up back. "Ready" uses the search `in_stock` rule on an active product. Sign-ups already confirmed are sent even if the merchant later turns alerts off.
- Email templates: `back_in_stock` (editable, an unsubscribe link is appended if an edit removes it) and `back_in_stock_confirm` (not editable).
- Store and language (PR-2125, migration `149_back_in_stock_store.sql`): each sign-up stores `store_id` (the request store) and `language` (primary subtag of the page language, as orders do). Both emails use that store's name, address, logo and template overrides, in that language, else the store's language. `NULL` — sign-ups from before the migration, or a store deleted later (`ON DELETE SET NULL`) — means the default store and its language. Links still use `server.public_base_url`.
- Admin list (PR-2114, PR-1918c2): `GET /api/v1/admin/back-in-stock` (`status`; `email`, `customer` (linked account's name) and `product` (name or SKU) as case-insensitive substrings; `product_id`; `sort` `created_at` / `-created_at`; `offset`/`limit`; returns `total`) and `GET /api/v1/admin/back-in-stock/export` (CSV, all matching rows, read in pages of 500; cells starting with `=`, `+`, `-`, `@` or a tab get a leading `'` so spreadsheets do not run them as formulas). Both need `customers.read`. Audit actions `back_in_stock.read` / `back_in_stock.export` record the filters with `email_filter` / `customer_filter: true|false` only — the searched address or name is never written to the audit log. `POST …/export` with `{signup_ids}` (1–500) exports a selection. `POST /api/v1/admin/back-in-stock/unsubscribe` (`{signup_ids}`, 1–500, `customers.write`) unsubscribes pending or confirmed sign-ups, all or nothing, as the shopper's link does; audit `back_in_stock.unsubscribe` records the ids, not the addresses. The admin page keeps status, product, sort and page in its address but not the email or customer filter. Admin page **Customers → Back in stock**.

## Stock tracking (PR-1982b)

- Migration `164_track_stock.sql` adds `product_stock_settings.track_stock` (NULL = use shop, `on`, `off`).
- Shop default: config key `inventory.track_stock` (`on` / `off`; missing or any other value = on), in **Settings → Inventory** and `PUT /api/v1/admin/stock-settings` (`track_stock` boolean, omitted = keep). Product: `track_stock` on `PUT /api/v1/admin/products/{id}/stock-settings` (`""` = use shop, `on`, `off`; the PUT replaces all product fields).
- Untracked applies to products sold from their own stock rows (not grouped, not dynamic-stock bundles). Cart and checkout skip the stock check and reserve nothing; order lines are not restockable, so returns and cancellations do not add stock back. A dynamic bundle skips untracked simple parts like virtual ones. Available quantity reported for an untracked product is 1,000,000,000.
- Search `in_stock`, visibility `QuantityPositive` and *Hide* at zero stock treat an untracked product with at least one variant as in stock. Postgres search checks this live. **Meilisearch**: after changing the shop default run `search:reindex`; a product's own change reindexes it through the stock event.
- Turning tracking off makes the back-in-stock sweep notify waiting shoppers. Turning it back on starts from the stored `stock.quantity`, which nothing changed meanwhile.
- A switch during a checkout in progress: the reserve and order steps each read the rule. An order with an itemised bundle can then fail its hold check, and the shopper retries; otherwise a hold taken just before the switch stays with the order.
- Inventory grid (PR-1982c): `GET /api/v1/admin/inventory` gives untracked variants `status: untracked` and `low_stock: false`; `status=untracked` lists only them and the other status filters leave them out; the status sort puts them last. On hand stays editable. The dashboard `low_stock_count` skips them. The rule is the search one (`variantStockUntrackedSQL`: never grouped or dynamic-stock bundles). The plain inventory list without the grid and the single-variant reads still report the stock status only.
- Product CSV (PR-1982d): `track_stock` (`on`, `off`, any case; empty = use shop) sets the choice of products the import creates, written after every product of the file, before the search reindex; it keeps other stored stock rules. An existing product with another stored value is a row error and its slug is skipped. Export writes the stored value (empty = use shop). Backorder and zero-stock settings are not in CSV.

## Changing a store currency with checkout method limits

Checkout method order limits are stored in the store currency's minor units. Changing the store currency keeps the stored numbers and changes the currency they represent. Record the current shipping and payment limits before the currency change, then review and update them in the new currency before reopening checkout. A method with an order limit requires a subtotal in the store currency.

## Planning

Product docs: [docs/README.md](docs/README.md). Phase roadmaps and PR specs stay on the `dev` branch under `docs/phase-*`.

## Request language (PR-2230)

- `LanguageMiddleware` (after `StoreMiddleware`, every route including `/api/v1`) picks the request language only among the store's languages: `stores.language` (primary) and `stores.extra_languages` (`TEXT[]`, migration 156, default `{}`). Order: `?lang=` if offered, then the first `Accept-Language` tag by q-value that is offered, else the primary language. A tag matches exactly, else by base language (`es-MX` → `es`, `pt` → `pt-BR`); the store's spelling is used.
- Before PR-2230 any valid `?lang=` or browser language won, so a German browser on an English-only store got German content where a German translation existed. After the upgrade every store has no extra languages: shoppers and headless clients get the primary language until **Other languages** is filled in on the store form (`extra_languages` in `POST`/`PUT /api/v1/admin/stores`).
- To see which languages shoppers used before, compare `SELECT language, count(*) FROM orders WHERE created_at > now() - interval '90 days' GROUP BY language;` with `SELECT code, language, extra_languages FROM stores;`.
- Without a store in the context (no default store yet) the old rule applies: any valid `?lang=` / `Accept-Language`, else `en`.

## Language packs (PR-2231)

- Boot builds the message catalog: installed packs from `i18n.packs_dir` (`SHOPANDA_I18N_PACKS_DIR`, empty = none) above the core packs in the binary. The log line `i18n.catalog.loaded` lists `installed` and `core` languages.
- Startup fails with `i18n packs_dir: …` when the directory is set but missing, or a pack in it is invalid; the error names the file and the message (bad plural form, missing `other`, file name not matching `language`, msgid listed twice). Fix the file or unset the key and restart. Packs are not reloaded while running.
- Storefront templates read it through `t` / `tn` in the request language (PR-2232); the default theme uses it for all its own text (PR-2234), so it shows in a store language once a pack for it is installed. Child themes that override a template keep that template's English text until they use `t`. Storefront text from Go (labels, flashes, checkout and account messages, server errors) uses the catalog too (PR-2235); a server error without a translation is shown in the service's English. A theme's `i18n/<lang>.yaml` (child over parent) sits above installed packs; an invalid one fails that theme's load with the file name. `theme.yaml` `storefront.messages` now applies only in the store's primary language: a shop that used it for a single non-primary language must move the wording to `i18n/<lang>.yaml`. Storefront script text (password toggle, gallery, reviews, linked cards, color scheme, the add-to-cart notice) follows the page language from PR-2236: the page's `<script type="application/json" id="i18n">` lists the translated texts (`{}` on English pages); a script still in English means no translation for it, or a child `layout.html` without that block and `js/i18n.js`. Emails from PR-2237. A theme engine keeps one template copy per language a shopper used (at most 32 languages cached). A render error from `t` / `tn` (wrong arguments) is a 500 on that page: check the template call. See [LANGUAGE_PACKS.md](docs/guides/LANGUAGE_PACKS.md).

## Theme activation

- Catalog root is `frontend.themes_dir` (`SHOPANDA_FRONTEND_THEMES_DIR`, default `themes`). A theme is a child directory with `theme.yaml`.
- `frontend.theme_path` (`SHOPANDA_FRONTEND_THEME_PATH`, default `themes/default`) is the fallback when the default store has no activation.
- **One theme per store (PR-2220).** Boot loads the default store's theme and the theme of every other store with its own activation. A store without one uses the default store's theme. Pages and `/static/…` files come from the theme of the store the Host resolves to (the same rule as `StoreMiddleware`). A store theme that fails to load at boot logs `theme.store_load_failed` (`store_id`, `code`, `path`, `error`), and that store shows the default store's theme until it is fixed and activated again; the process still starts. A broken default theme still stops boot.
- Activating a theme for any store swaps that store's engine on this process and purges the full-page cache (`fpc:`). Other running processes pick it up on restart. Full-page cache keys include the store's theme code, so an old process does not refill pages for the new theme. In dev mode every loaded theme directory is watched. See [DEPLOYMENT.md](docs/guides/DEPLOYMENT.md) (Frontend).

## Email template overrides

- **Merchant wording (PR-2239).** Overrides of pack texts live in the `translations` table and sit above every pack and theme text. Boot reads them (a database error stops serve or worker starting); each process reloads them every 60 s (`wording.reload.failed` warns and keeps the last set). A save applies at once in the process that took it and purges cached pages tagged `lang:<language>` (`wording.fpc_purged`; a failed purge is logged and those pages expire with their TTL). So another replica or a worker email can show the old text for up to a minute. An override that no longer matches `en.yaml` (msgid removed, placeholders changed) is skipped with `wording.override.skipped`: fix or delete it. Merchants edit them under **Content → Storefront Wording** (PR-2239b); API in [LANGUAGE_PACKS.md](docs/guides/LANGUAGE_PACKS.md#merchant-overrides-pr-2239).
- **Email language (PR-2237).** Default emails are translated through the language packs, in the language used for the template lookup (order language, else the store's). The `worker` loads packs too (`i18n.packs_dir`, same `i18n.catalog.loaded` line; an invalid pack stops it starting). A saved merchant template still replaces the whole email. An English email for a Polish order means no Polish pack, or a `templates/emails` copy on disk without `t`. The built-in emails are the files in `templates/emails`; voucher and back-in-stock emails now have files there too.

- Save, delete, preview, and test send always target the default store, including when the header switcher shows another store.
- Writable names are `order_confirmed`, `order_shipped`, `invoice_created`, and `cart_recovery`. `password_reset`, `order_claim`, and `voucher_issued` stay on the file or builtin.
- A request for locale `pl` uses the `pl` row, then the empty-locale row, then the file. A blank locale save writes the empty-locale row, so it replaces the file for every locale that has no row of its own.
- A render error on a DB body fails the send. Resolution does not continue to the file. Delete that row to restore the file. The sample check before save does not cover a real order.
- Customer mail is a queued job sent by `serve`’s embedded consumer or the `worker` service. A dedicated `worker` is extra capacity. SMTP is still required. A Settings test and a template test send call SMTP in the web process and never enter that queue. The template test send omits the invoice PDF.

## Legal page seed (`shopanda seed`)

`shopanda seed` and `shopanda setup` insert four CMS pages (`about`, `privacy`, `terms`, `imprint`) and four footer menu rows with reserved ids. New pages are **inactive**. The title and body are the English placeholder `<p>Replace this with your legal text.</p>`. The `language` column is the default store language. `/pages/{slug}`, `GET /api/v1/pages/{slug}`, and `sitemap.xml` omit them until an admin activates the page.

A later seed does not change an existing page, and it does not change an existing footer row's label, position, parent, link type, or active flag. It does:

- recreate a missing legal slug
- recreate a missing footer row, including a link the merchant deleted, with `is_active = true` and the current page title as the label
- when the reserved footer row's page was deleted and no other footer page link points at the replacement, point that same row at the replacement page (`link_target` only). If another footer page link already uses the replacement, the reserved row is removed instead
- leave a non-reserved link to a deleted page in place beside the new row. Children of that dead item move up to its parent (the submenu is not left under an item the storefront will not render). The dead item's `link_target` stays unchanged

A slug rename stays as the merchant left it. The footer row keeps pointing at that page, and the old slug is not created again. A footer row whose link type was changed does not grow a new placeholder page. If the reserved footer menu id is already used by a menu whose code is not `footer`, seed logs `seed.legal.footer.skip` and setup continues with the tax, admin, and catalog seeders. A database with stores but no default store logs `seed.legal.store.skip` and also continues.

Migration `121` collapses duplicate page links in one menu (the target is compared case-insensitively). Children of a removed row are reparented onto the surviving link, or onto the first ancestor that is not itself a duplicate. Each removed label is written to the Postgres log at WARNING: `menu page-link duplicate removed`.

## Plugin extension (operators & integrators)

Shopanda plugins are **compile-time registered** — there is no `.so` drop-in loader.

- Enable **core plugins** via config driver switches (`search.engine`, `queue.driver`, …).
- Enable **external plugins** via config flags after they are registered in `cmd/api/register_plugins.go`.
- Failed plugin init is logged as `plugin.init.failed`; the process continues with other plugins.

**Why no `.so` loading?** The Go plugin ABI is fragile across compiler versions, and plugins need domain ports at process start (PR-544). Adding a custom external plugin requires rebuilding the binary with your plugin import. See [PLUGINS.md](PLUGINS.md#deferred-capabilities).

**Check plugin status:** startup logs emit `plugin.status` per registered plugin (`active` / `failed`). Use `app help` to list plugin CLI commands when enabled.

### Retire plugin-only extension fields

Extension fields with `Access.PluginOnlyWrite` (admin UI: `plugin_only_write`) cannot be updated or deleted through the admin HTTP API (`403 plugin_only_field_immutable`). Making an ordinary field plugin-only via `PUT /api/v1/admin/extensions/fields/{code}` is a **one-way latch** through that API.

**Before retiring:** remove or disable the owning plugin in this binary/config so it no longer calls `RegisterField` for that code on `Init`. The CLI boots plugins (postgres queue/cache/search only — no Redis/RabbitMQ/Kafka dial) and refuses with `plugin still registers` when that boot still registers the code. Boot does **not** rewrite a soft-deleted `extension_fields` row; if a plugin still registers the code after a prior soft-delete, `serve` keeps an in-memory definition while the DB row stays deleted — admin `DELETE` then returns `plugin_only_field_immutable` from the in-memory guard.

**Stop `serve` and `worker` before `--purge-values`.** Live processes keep the field in their registries and can write `extension_values` during or after the purge. Restart alone is not enough to make a prior purge safe. `--purge-values` without `--confirm-idle` is rejected before the database or plugin boot opens.

```bash
# Soft-delete the definition only (safe while serve is up; new plugin writes still need the plugin gone + restart)
app extension-field retire <code>

# Purge values for an already soft-deleted plugin-only field (requires idle processes)
app extension-field retire <code> --purge-values --confirm-idle
```

- Audited as `extension_field.retire` (`cli:<os-user>`), including still-registered refusals (missing `--confirm-idle` is rejected before audit).
- Soft-delete and purge are separate steps: `--purge-values` refuses an active definition (`field is active; soft-delete before purging values`) so a restore mid-purge is not undone by a purge re-run. Value deletes run in short batches (each batch locks the field row). A purge timeout keeps completed batches and returns `definition retired; value purge incomplete` with a re-run hint. If Save restores the row between batches, purge stops with `field definition is active again` (no re-run hint) and leaves the definition active. A hard-deleted definition row returns `field definition no longer exists` (leftover values may remain). The CLI refuses when any plugin fails `Init` / migration verify, or when plugin boot still registers the code (`plugin still registers`, any definition, not only plugin-only).
- After a successful retire, processes that no longer register the code in plugin code drop it within 30 s (field reload, PR-1937). A process still running the owning plugin keeps it until it is restarted without that plugin.
- Ordinary (non-plugin-only) fields keep using admin `DELETE`; `extension-field retire` refuses them.
- Restoring a retired code is possible by creating/saving a new definition with the same code (Save clears `deleted_at`). While a purge batch holds `FOR UPDATE` on the field row, Save cannot clear `deleted_at`.

## Rate limiting and login lockout

- HTTP rate limiting is **on by default** (`SHOPANDA_RATE_LIMIT_ENABLED=true`). Default budget is **10 requests/second** with a **burst of 20** (both drivers). Rejected requests return `429` / `rate_limited`.
  - `rate_limit.driver=memory` (default): in-process token bucket. Limits are **not** shared across instances — use a gateway/WAF, or switch to redis, for a global HTTP ceiling.
  - `rate_limit.driver=redis`: shared sliding window of burst/rate seconds (microsecond scores) with capacity burst (10/20 → 20 / 2s; 15/20 → 20 / ~1.333s). Requires Redis 5+ (single-node `redis://` / `rediss://` only — Cluster/Sentinel are not supported). Uses a **dedicated** Redis client (200ms I/O, no retries, pool `min(10*GOMAXPROCS, 64)` or `rate_limit.redis.pool_size`) from `rate_limit.redis.url` if set, else `cache.redis.url` — not the cache pool. Keys live under `<prefix>-rl:` where prefix is `rate_limit.redis.key_prefix`, else `cache.redis.key_prefix`, else `shopanda`. When `cache.driver=redis`, `cache.redis.key_prefix` must be non-empty. Uses Redis `TIME` and a per-process random member ID. Circuit: ≥20 requests with ≥50% errors in a 2s window (20×100ms buckets), **or** ≥5 errors within those 2s with no successes (so an admin replica or off-peak pod still opens the circuit). Either trip starts a 5s hold; when it expires exactly one request probes Redis, and a **failed probe starts a new 5s hold**. Traffic slower than five errors per 2s (e.g. one request every 3s) never fills the quiet trigger — each request pays the 200ms timeout. A short Redis stall (e.g. 300ms `BGSAVE`) at high RPS does not trip as long as errors stay below 50% of the window (successes in the same window also block the quiet 5-error rule). At about 3–9 req/s a 300ms stall with nothing succeeding in the same 2s can fill five all-error samples and trip; that is the trade-off for covering quiet instances. Client disconnects (`context.Canceled` / HTTP/2 `RST_STREAM`, and HTTP/1.1 half-close / `nc -N`) write status 499 (no 429 body, no `ratelimit.rejected` log, no token) so HTTP metrics record 4xx rather than 2xx — they do not admit unmetered work or trip the circuit (a Redis timeout that returns after the client is already gone is still Canceled — no backend-error metric, no circuit sample). A successful half-open probe still closes the circuit if that client has gone, so live traffic does not stay on the outage fallback. Redis I/O runs on `WithoutCancel` so a disconnect cannot abort the script. The **memory** driver ignores the request context, so the same half-close is admitted and counted there. `on_error`: `open` (default, admit), `closed` (deny), `local` (in-process token bucket — recommended for auth; per-instance, so N replicas admit N× the configured budget during an outage). If Redis is down at startup and **global** `on_error` is not `closed`, serve starts with the circuit open (`ratelimit.redis.unavailable`, including `fail_closed_routes` when any `per_route` is `closed`) instead of crash-looping. Per-route `closed` still 429s for the 5s hold. This limiter fail-open does **not** apply when `cache.driver=redis`: the cache plugin still PINGs via `ConnectURL` and refuses to start. Backend errors increment `shopanda_ratelimit_backend_errors_total` (`limiter` = `default` or `route:<path_prefix>`, `reason=error|circuit_open|pool_timeout`) — **sum over `limiter`** for a factory-wide outage. Redis errors are sampled in logs (≤1/10s). Fail-closed outage 429s omit `client_ip`; local-fallback denials keep it.
  - **Redis connections:** each `serve` instance opens a limiter pool of `min(10*GOMAXPROCS, 64)` (override with `rate_limit.redis.pool_size`) **plus**, when `cache.driver=redis`, the cache client's own pool (`10*GOMAXPROCS`, not capped here). Example: 8 cores with a CPU limit → limiter 64 + cache 80 = 144/instance; 15 instances ≈ 2,160, under Redis's default `maxclients` of 10,000. A 64-core host **without** a CPU limit: limiter 64 + cache 640 = 704/instance; 15 instances ≈ 10,560 — raise `maxclients` or set both pools explicitly. Go 1.26+ respects cgroup CPU limits for `GOMAXPROCS`.
  - **Switching from `memory` to `redis` with unchanged rate/burst values does not preserve burst-recovery timing**, only the peak burst size and steady-state average rate. A token bucket (`memory`) refills continuously — e.g. the default rate=10/burst=20 admits one more request ~100ms after exhausting the burst. The sliding-window counter (`redis`) instead requires the *oldest* of the burst's entries to age out of the window (here, 2 seconds) before admitting a new one — for a true simultaneous burst, that's a ~2-second wait, not ~100ms. If a deployment's config was tuned around the `memory` driver's fast recovery, switching to `redis` unchanged can produce unexpected `429`s on traffic the `memory` driver would have allowed.
- **Auth vs general API:** `defaults()` has **no** auth `per_route`. The example used to cap all of `/api/v1/auth` at 5/s burst 10. That is now split: `/api/v1/auth/login` (burst 2), `/login/mfa` (burst 5, own prefix), `/register`, and `/password-reset` with `on_error: local` so a Redis outage does not refuse logins. Two rapid login attempts then a 429 is expected. `/auth/me` and `/logout` use the default 10/s burst 20 (looser than the old auth-wide cap). Copying the example into an existing deploy is a real policy change — tune before regenerating.
- **Admin assets:** the admin loads Pico, icons, scripts and the Squire text editor (`/admin/vendor/squire.js`, PR-1960c) from the binary itself (no CDN since Phase 16). It needs no outbound egress, and a strict CSP for `/admin` does not need third-party hosts.
- **Static assets:** GET/HEAD for embedded admin files (`/admin/<name>.<ext>`, not `index.html`) and theme files under `/static/` skip the limiter, so admin reloads do not 429. A `per_route` rule on those prefixes does not apply to them; cap static traffic at the gateway if needed.
- **Probes and automated traffic:** `/healthz` is unmetered (static 200, no DB). `/readyz` sits outside `RateLimitMiddleware` and always uses an **in-process** per-IP limiter (this instance's DB pool, never Redis). Payment webhook callbacks (`POST /api/v1/payments/webhook/*`) stay on the **default** limiter — provider source IPs are shared, so a dedicated tight `per_route` false-positives on legitimate delivery bursts. Put a webhook ceiling on the gateway if you need one.
- Failed password logins are throttled by **IP + normalized email** (`auth.lockout`). After `max_failures` within the lockout window, login returns `429` (`too many login attempts, try again later`). Wrong-password responses remain uniform `unauthorized` before the threshold.
- **Reserve-before-verify:** each login atomically increments the counter before password comparison, so a concurrent batch for the same IP+email cannot evaluate more than `max_failures` guesses. A successful login clears the reservation (and prior failures) via compare-and-subtract.
- **Sliding window:** each reserved/failed attempt refreshes the full `auth.lockout.window` TTL. Continued failures can extend lockout; quiet time of one full window after the last failure is when lockout ends (or a successful login clears the counter).
- **Multi-instance lockout:** `auth.lockout.store=cache` (default) shares counters via cache (postgres/redis) using atomic `Incr` (sliding window TTL). `store=memory` is single-instance only; startup logs a warning if selected.
- Behind a reverse proxy, set `rate_limit.trusted_proxies` in YAML (CIDR / IP list; see `configs/config.example.yaml`) so ClientIP for rate limit **and login lockout** is not the proxy address. **Migration:** list every hop that writes `X-Forwarded-For`, including CDN/edge ranges — if only the load balancer is listed, the rightmost untrusted hop is the CDN edge and every shopper behind that POP shares one bucket (and one lockout key). All `X-Forwarded-For` header lines are joined, then walked from the right; `ip:port` and `[v6]:port` hops are accepted (Azure Application Gateway and some other proxies append a port). The first invalid entry falls back to the peer. No env mapping for trusted proxies. The same list gates HSTS (`Strict-Transport-Security`) via `X-Forwarded-Proto: https`.
- If `cache.driver=redis`, `cache.redis.key_prefix` must be non-empty (startup rejects empty/whitespace). An empty prefix would make `SCAN`/`FlushAll` match the whole Redis DB (queues, limiter keys, other apps).

## Secure-by-default config (startup)

- Startup **rejects** DB passwords `changeme` / `shopanda` unless `SHOPANDA_DEV_MODE` is truthy (`1`/`true`/`yes`).
- `sslmode=disable` / `prefer` / `allow` (or missing `sslmode` on `DATABASE_URL`) are allowed only with truthy `SHOPANDA_DEV_MODE` **and** a local DB host (`localhost`, `127.0.0.1`, `::1`, or compose service `postgres`). Otherwise use `require` / `verify-ca` / `verify-full`. When `DATABASE_URL` is set, only that DSN is checked (YAML/`SHOPANDA_DATABASE_*` are not merged).
- Startup **fails** when `payment.stripe.enabled` is on and `SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET` is empty (PR-1924). Payment webhooks for a provider without a secret are refused; `webhooks.allow_unsigned_manual` (default `false`) is the only opt-out, for `manual` only.
- Plaintext password-reset token logging requires **both** `SHOPANDA_DEV_MODE` and `SHOPANDA_DEV_LOG_RESET_TOKENS` truthy. See [DEPLOYMENT.md](docs/guides/DEPLOYMENT.md).
- Local `docker compose` defaults `SHOPANDA_DEV_MODE=true` and `SHOPANDA_DATABASE_SSLMODE=disable` (stock Postgres image has no TLS) via `${…:-…}` — **omit/empty still applies those defaults**. For production-like compose: set `SHOPANDA_DEV_MODE=false` (or `0`/`no`), override `SHOPANDA_DATABASE_PASSWORD` with a strong non-default value (**do not keep compose `changeme`**), and set `SHOPANDA_DATABASE_SSLMODE=require|verify-ca|verify-full`. `.env.example` leaves sslmode unset so the compose default applies after `cp`.

## CLI from a shell: env file not picked up

- Symptom: every command, `help` included before PR-1969b, fails with `load config: … server.public_base_url: must be set explicitly …` (or another missing secret) although the value is in `/etc/shopanda/shopanda.env`.
- Cause: the binary reads only `configs/config.yaml`, the process environment and a `.env` beside the config or in the working directory. systemd passes the service env file with `EnvironmentFile=`; a root or deploy shell does not.
- Fix: `SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env ./shopanda <command>` (or export it in the deploy user's profile). Variables already in the environment win over the file; a missing file is an error; with it set no `.env` is read. Run as the `shopanda` user so files the command writes keep the service owner.
- `help` / `--help` / `-h` print the core commands even when config does not load; the config error is on stderr.

## Database connection pooling (PgBouncer)

- If PgBouncer (or similar) sits in front of PostgreSQL in **transaction-pooling mode**, set `database.query_exec_mode: exec` (or `SHOPANDA_DATABASE_QUERY_EXEC_MODE=exec`). Otherwise pgx defaults to server-side prepared statement caching, which does not survive that pooling mode — symptom: `prepared statement "..." already exists` / `does not exist` errors under load.
- Leave unset for a direct connection to PostgreSQL — it trades away a real performance optimization and should only be set when a transaction-pooling proxy is actually in front of the database. See [DEPLOYMENT.md](docs/guides/DEPLOYMENT.md) ("Consider connection pooling").
- **Plugin migrations (`migrate.RunPluginFS`, PR-1084+):** each pending file runs in its **own** transaction with `pg_advisory_xact_lock` (safe under transaction pooling). The lock **key is per plugin**; it is acquired once per file transaction (not held across files). Top-level `BEGIN`/`COMMIT`/`END`/`ROLLBACK`/`START TRANSACTION` and `CONCURRENTLY` DDL are **rejected at load time**. Default lock wait is **5 minutes per file for the lock only** — DDL is not cancelled by an overall timeout. `ErrMigrationLockHeld` during `InitAll` Migrator apply fails that plugin and **fails `serve` / worker / scheduler** (`MigrateFailed`). When those processes start together, losers may restart while a healthy peer still holds the lock for long SQL; wait for that apply to finish before treating a peer as stuck. Persistently failing boots with no progress in Postgres mean a truly stuck peer or an undersized `LockWait` — investigate before kill-looping the holder.
- **`app migrate` / `setup` (PR-1086):** after core `migrations/`, the CLI collects `plugin.Migrator` specs (**no `InitAll`** — Postgres-only). Prefer migrate before boot. `serve` / worker / scheduler call `InitAllContext` under a buffered boot-signal watcher and re-apply Migrator SQL before each `Init`; a SIGTERM during wiring exits with `boot interrupted` (the buffer retains a signal that races the end of boot). Short-lived CLIs (incl. attribute import facet sync) use `PluginMigrateVerify` (fail with "run app migrate" if pending; no DDL lock). A `depends_on` cycle or unknown dependency fails migrate and every `InitAll` path when any Migrator is registered. Do not rename recorded plugin basenames.
- **B2B schema tracking (PR-1085):** versions are `plugin:shopanda/b2b:{basename}`. Legacy bare basename rows (from pre-1085 `RunFS`) are adopted for the frozen set 001–004 only (those bare names are reserved in the global `schema_migrations` table). Fresh applies of those four also dual-write the bare key so rolling the binary back to pre-1085 still sees them as applied. Rolling back a release does not undo that release’s schema. To **reset** B2B schema tracking, delete **both** bare and namespaced rows (and drop the tables if re-applying DDL); deleting only namespaced keys re-adopts from bare and skips SQL.

## Catalog visibility enforcement (PR-1057)

Storefront axis gates (`VisibleInCatalog` / `VisibleInSearch` / `VisibleIndividually`) are **off by default**.

**Enable only after a deliberate choice:**

```yaml
catalog:
  visibility:
    enforce: true
```

Or `SHOPANDA_CATALOG_VISIBILITY_ENFORCE=true`, then restart `serve`.

**Why default off:** migration `086` set every product’s modes to `auto`. AutoBasis requires a stock row with `quantity > 0` and at least one price. With enforce on, OOS products, products with no stock row, and products with no price drop from listings, search, suggest, carousels, and the sitemap, and their PDP / variants / reviews return **404**. That is intentional AutoBasis behaviour, not a soft “hide from PLP only” rule.

**Cart and checkout (PR-1058):** the same flag turns on the `Purchasable` axis for cart mutations and checkout. The product `Status` check (PR-1054) applies whether enforce is on or off.

| Path | Behaviour when `Purchasable` resolves false |
| --- | --- |
| Add to cart, quantity increase | 422 `product is not currently purchasable` |
| Quantity decrease, remove line | Allowed, so customers can clear blocked lines |
| Guest cart claim on login | Blocked lines are **dropped** and the rest merge; logged as `cart.guest.claim.lines_dropped` (`guest_cart_id`, `variant_ids`) |
| Checkout (`validate_cart`) | 422 naming the first blocked variant; the order is not created |

- With mode `auto`, a product that goes out of stock or loses its last price becomes non-purchasable, so existing carts holding it fail checkout until the line is removed. That includes carts already mid-checkout.
- A product with no visibility snapshot (e.g. non-active) is denied (fail-closed).
- A visibility-facts DB error returns 500 and aborts the claim or checkout; it never drops lines.
- Admin API contexts bypass the axis but not the `Status` check.
- **`requires_linked_parent` (PR-1068):** a product with this flag true is not purchasable while the resolved assignment context is empty. Cart add stamps a non-empty request context onto the line (`assignment_parent_product_id` / `assignment_parent_unit_id` / `assignment_deferred`). The default theme posts `assignment_deferred` only after the shopper chooses Assign later, or `assignment_parent_unit_id` after they choose an owned card (PR-1085). It does not post `assignment_parent_product_id`. Add to cart stays disabled until that choice, and a successful add leaves it disabled. `GET /api/v1/account/assignment-parents` returns one window of order headers and a cursor (`idx_orders_customer_created_at_id_desc`). The product page follows that cursor while `has_more` is true, and stops after 5 pages. The stop names the newest matches when a card is listed, and the no-cards sentence when none were. `has_more` is set only when another header was left unread. A conflicting second add names the remove-and-readd step and does not replace the stamp. A deferred line and a parent-unit line cannot go above quantity 1. Guest claim drops a line whose stamp conflicts, including deferred against an existing unit, and drops a guest card when the customer line is already above quantity 1. It keeps the other lines, copies extensions when it stamps a quantity-1 line, deletes the guest cart, and the next storefront page names the dropped products. Qty increase, guest-cart claim, and checkout `validate_cart` read the line first, then the request. A visibility bypass and a nil facts source do not skip it. Required bundle leaves are rejected the same way, including at `BundleService.Add`. The 422 text is `product requires a linked parent and is not purchasable`. Claim drops a line that has no stored assignment and logs `cart.guest.claim.lines_dropped`. A line that already carries a parent or deferred stamp is kept. Display axes (PLP, search, PDP) are unchanged. `Deferred: true` skips existence/eligibility/ownership at cart time (bind later via Assignments). A named parent product and/or unit id must pass `CheckPurchase` (existence, eligibility, ownership, open-RMA rules as applicable — shipped in PR-1070). Storefront must not set `Deferred` on every request. Set the flag with admin `POST`/`PUT` `requires_linked_parent` or product CSV (`requires_linked_parent`, create-only). The product response field is `RequiresLinkedParent`. The admin purchasable badge shows `requires_linked_parent` when the flag is set (empty admin context — expected).
- Frequent `cart.guest.claim.lines_dropped` warnings after enabling usually mean OOS products are still sitting in guest carts. Expected; no action needed unless volume is surprising.
- **Admin assignment API (PR-1071):** `assignments.read` lists a card (`GET /api/v1/admin/assignments`, default `status=assigned`, cap 100, `has_more` when another row exists) and the current child row. Both reads include live order status, payment status, and customer id for the parent and the child, and `forced` when the bind was an override. `assignments.write` assigns and revokes. Admin, Manager, and Support have both; Editor has neither. A 409 is an already-assigned child. A 422 is an invalid unit id (`foo/bar`), a missing line, a missing catalog variant, a child that does not require a linked parent, an ineligible parent, or a cancelled/failed/unpaid order. Support may force-bind an unpaid or cancelled unit: `assignments.write` includes `force`. That is an intentional entitlement override. `force: true` with a non-empty `reason` (at most 500 characters) stores `forced_at` and `forced_reason` only when a side is not bindable, and still leaves the order unpaid or cancelled. A reason longer than 500 characters is 422 only when `force` is true. The stored text is returned as `reason`. `force` on an already-bindable pair is 422 `force not applicable`. List, current, and revoke return the same live order facts. If that fact read fails, the response is still 200 with the assignment rows and empty fact fields, and the API logs `admin.assignment.facts_failed` with `route` (`list`, `current`, or `revoke`) and `error`. List logs that once, with `count` set to the row count. `assignment_id` is included when that read is a single row. A failed fact read does not undo a revoke. Revoke of an already-revoked id is 200 and does not write another audit entry. Contract detail is in `docs/guides/DEVELOPER.md`. **Returns (PR-1072):** approving (or refunding) a return for a ticket/child unit auto-revokes that unit's current `ProductAssignment` (`assigned` or never-assigned `unassigned`) in the same transaction as the status write — wrong-status calls do not revoke. Returning a card/parent while tickets are still assigned is **blocked**, unless those tickets are included on the **same** RMA (same-order card+tickets). `ReturnableLines` hides a card that would 422. Assign (customer or admin), checkout `CheckPurchase`/`RecordPurchase` stamping onto a parent unit, and `ListOwnedParents` listing are blocked or filtered while a unit is on an open or refunded RMA (`requested`/`approved`/`received`/`refunded`; rejected/cancelled allow re-bind). `ReturnableLines` keeps a card only when its assigned same-order tickets are also mutually returnable (iterative filter); selecting the card requires submitting those ticket lines together. No silent cascade. Eligibility CSV: `import`/`export:linked-eligible-parents` and `import`/`export:linked-eligible-categories`. Admin GUI: product section **Linked eligibility** and **Sales → Assignments** (unit lookup + assign/revoke). There is no assignment CSV (Phase 12 PR-1095). A file would invent order units.

**Product CSV visibility + status (PR-1081):** export/import columns `visibility_catalog`, `visibility_search`, `visibility_individually`, `visibility_purchasable` (`auto|visible|hidden`, case-sensitive — `HIDDEN` is rejected) and `status` (`draft|active|archived`, case-sensitive). Create-only: a non-empty consensus that differs from the stored product skips the whole slug group (including any new SKUs in that file). New exports always include the four visibility tokens and `status` (empty stored → `auto` / `draft`). Old product CSVs without those columns still import — omitted columns do not trip the create-only check. Positional column layout changed (status + four visibility headers sit before `variant_name`); prefer header names, not column indexes. Attribute keys that collide with those exact reserved headers are omitted on export — rename the attribute to round-trip its values. **Downloadable + `active` on CSV create is rejected** (`DownloadableRequiresFileMessage`, same as admin) — import as `draft`, then `import:downloadable-files`, then activate via admin. Successful product creates publish `catalog.EventProductCreated` (Publish-then-PublishAsync). CLI `import:products` registers `rewrite.Subscriber` on that short-lived bus so `/<slug>` rewrites are written (serve alone cannot see the CLI bus), and also batch-Triggers a scoped reindex of created IDs when `ReindexService` is available (logged `import.products.reindex_service_unavailable` otherwise — fall back to `search:reindex`). Publishing the event alone is not enough — the CLI process must register the rewrite listener. **Download grant overrides (PR-1086):** `import:downloadable-grant-settings` / `export:downloadable-grant-settings` with columns `product_slug,expiry_days,download_limit`. An empty cell clears that stored override back to the global `catalog.downloadable` default. Both cells empty still store a row, the same as an admin PUT with both values empty. A product missing from the file is left unchanged. The file is checked before a transaction opens. One bad row saves nothing: a non-zero exit means no override from that file was saved. Inside the transaction the import locks the product row and reads the type again before writing, so an admin type change cannot leave the override on a product that is no longer downloadable. The same slug twice keeps the later row. Delete the override from the product form. The product form locks the product and writes the override in one transaction, and refuses the write when that locked type is not downloadable. Leaving downloadable, or changing a product back to downloadable, deletes the override in that same save. Migration `123_delete_nondownloadable_grant_settings.sql` deletes overrides already stored on a non-downloadable product. Run it only after every serving process rejects that PUT: stop the previous `serve` and `worker` processes before `migrate` on this release. A previous process still running can insert a row after that DELETE. Grants already issued keep their expiry and limit; the next purchase uses the new values. Export reads the settings table joined to downloadable products, including draft and archived. A downloadable product with no row is omitted. A product with an empty slug fails the export before the file is published. **Still non-CSV:** downloadable blobs, product↔category links. Assignment units have no CSV (Phase 12 PR-1095); that decision is closed. Prices/stock/attributes/categories CSV pipelines were not re-proven by this PR’s consistency suite.

**Admin GUI (PR-1059):** the product edit form in `/admin` now exposes all four `VisibilityModes` (catalog/search/individually/purchasable) as per-axis selects, independent of whether `catalog.visibility.enforce` is on — this is always available so merchants can set up modes ahead of enabling enforcement. A single axis can be changed at a time: `visibility_modes` in the save request is a **partial** merge, so `{"catalog": "hidden"}` alone does not touch the other three axes.

Each axis shows a storefront-facing badge — **Auto — visible/hidden**, **Forced visible**, **Forced visible — not live (product inactive)**, or **Forced hidden**. There is no per-badge "Would be …" prefix (PR-1059 CR — simplified copy); instead, when `catalog.visibility.enforce` is off, one section-level caption reads **"Enforcement off — preview"**, since the gate described isn't actually live yet. A second section-level caption, **"Preview as of form status (save to persist modes)."**, is always shown: the main form's `status` select has its own `change` listener that re-renders every axis badge **and failure list** from the **currently selected** status, so an operator can preview the effect of a pending (unsaved) status change before saving — this recompute (PR-1059 CR round 3) is driven entirely by the GET payload's `input_failure_codes` (the same `AutoBasisFailureCodes` list with `status_inactive` always excluded), combined client-side with whichever status is currently selected, so switching the status select away from the saved value never leaves a stale badge or a stale/missing `status_inactive` failure-list entry behind. The **"not live (product inactive)"** case matters operationally: forcing an axis `visible` on a draft/archived product does **not** put it on the storefront — `LoadMany` is active-only regardless of the forced mode — so the badge always reflects that effective (public-gate) truth, not the raw override.

Auto axes with a failing `AutoBasis` list the specific stable failure code(s) under that axis (`status_inactive`, `no_stock`, `no_price`, `no_store_assignment` (reserved — unreachable today), `no_category`), shown as merchant-facing text. This is read against `LoadManyAnyStatus`, so it explains draft/archived products too, not just active ones — useful for pre-launch QA before flipping a product to `active`. If the visibility-facts read itself fails — including a missing snapshot, e.g. a product deleted concurrently with the GET (PR-1059 CR round 3 — this used to silently omit the whole `visibility`/`visibility_error` pair) — the product page still loads (200) with an explicit **"Visibility facts unavailable — reload to retry"** banner in place of every badge and a `visibility_error` noted in the API response — this is a display-degradation, not a product-read failure, and is unrelated to the fail-closed/500 behavior described above for the cart/checkout enforcement path. Do not confuse this with the unrelated "pending" state (no payload, no error) shown as `"<Mode> — computed after save"` for a not-yet-saved create — operators should expect a reload-to-retry prompt whenever `visibility_error` is present, and the pending state only for a genuine not-yet-saved create.

**Before enabling in production:**

1. Decide whether OOS/unpriced PDPs should 404, or force display axes to `visible` (leave `purchasable` as `auto`/`hidden`) for SEO-critical SKUs.
2. Spot-check a few OOS and unpriced products under enforce in staging.
3. After enable, stock and price events purge `fpc:listing` as well as `product:{id}` so restocked/priced products can reappear on cached PLPs. FPC keys include the enforce flag, so pages cached while enforce was off are not reused after the flip (no manual FPC flush required for correctness).

**Deep / sparse REST listings:** `GET /api/v1/products` and category product lists return `meta.has_more`, `meta.truncated`, and (when more may exist) `meta.next_after`.

- **Always resume with `?after=<next_after>&limit=N`**. When `after` is set, `offset` is ignored. Do **not** advance `offset` by `len(products)`.
- `truncated: true` means the scan budget stopped early (short or empty page, or mid-skip); continue with `after` — the cursor carries any remaining skip.
- Empty `products` with `has_more: false` is end of catalog. `has_more: true` can still yield one trailing empty page when only hidden rows remain.
- Cursor resume depth is capped at 100000 repository rows. At that limit `meta.depth_limited` is true, `has_more` is false, and `next_after` is omitted — the server never issues a cursor it would reject. Classic `offset` is not capped the same way and can still go deeper until keyset pagination lands. Tampered / over-cap `after` values return 422.

Stock/price events purge `fpc:listing` only while enforce is on — every order can invalidate PLP caches. Prefer enabling enforce during a low-traffic window, or accept lower FPC hit rates until threshold-crossing invalidation lands.

Long-term: keyset `(created_at, id)` or SQL-level visibility predicates (post-1057). Offset-based cursors can drift when products are inserted or deleted between requests.

## Admin role changes

- A role change (Admin users, or any other role write) applies from the signed-in user's **next request**: the server takes the role from the stored account, not from the JWT `role` claim (PR-1930). Nobody is logged out by it. A JWT still carries a `role` claim for clients; the server ignores it.
- To end a user's sessions as well, disable the account or use `POST /api/v1/admin/customers/{customerId}/revoke-sessions`.
- Plugin default permissions (roles a plugin grants its permission to) are applied **once** per role and permission (PR-1938). Each `serve` start grants only pairs it has not applied before and records them in `role_permission_defaults_applied`. A default you revoke in the roles editor stays revoked after restarts. Upgrade: on the first start after migration `141`, a default that is missing at that moment is granted once (same as before), so re-revoke anything you had revoked earlier. To have a default granted again on the next start, delete its row from `role_permission_defaults_applied` (or just grant it in the roles editor).

## Admin MFA at login

- With `auth.mfa_enabled` on, an admin who enrolled TOTP always gets the code step after the password, whatever `security.admin_mfa_required` says (PR-1931). The admin panel shows a code field (TOTP or recovery code); **Back** returns to the password form. An expired or locked challenge sends the user back to the password with a message.
- The storefront sign-in page (`/account/login`) has no code step: an account that needs a code gets "This account uses two-step sign-in. Sign in through the admin panel." (403), no session, and the guest cart is not moved.
- `security.admin_mfa_required` on also challenges admins **without** TOTP, and they cannot pass it (F39, deferred: no forced enrollment yet). Before turning the flag on, enroll every admin: `POST /api/v1/admin/mfa/enroll`, then `POST /api/v1/admin/mfa/enroll/confirm` with a code. Check: `GET /api/v1/admin/mfa` as each admin (`enrolled: true`).
- Locked out with the flag on: `UPDATE config SET value = 'false' WHERE key = 'security.admin_mfa_required';` (or `SHOPANDA_AUTH_MFA_ENABLED=false` and restart), enroll, then turn it back on. The flag is not in the admin settings screens.

## Admin MFA login lockout

- After 5 wrong MFA codes (`POST /api/v1/auth/login/mfa`) an admin account is refused for 5 minutes from the first wrong code, also with a new pending token from a fresh password login (PR-1932). The fifth wrong code and every code during the lockout (also a correct one) get HTTP 429 `rate_limited` "too many wrong codes, try again in a few minutes"; the admin panel keeps the code step and shows it (PR-1995). A correct code before the limit clears the count.
- Each code is counted before it is checked, so parallel requests cannot get more than 5 checks per window.
- The count lives in each API process: with N replicas an attacker who already has the password gets up to N × 5 tries per window. The default rate limits have no `/login/mfa` rule; the example config adds one (burst 5, per IP). A restart clears the count.

## Admin accounts from the CLI (PR-1969)

Run on the server as the deploy user (same config and database as `serve`). The CLI has no RBAC; anyone who can run the binary can use it.

- `app admin:create --email <e> [--name "First Last"]` creates an active admin (role `admin`, email marked verified). Fails if the email already has an account.
- `app admin:set-password --email <e>` sets a new password for an admin-role account and bumps `token_generation`, so every older session (including the one you lost) stops working. Use it when nobody can sign in (the HTTP reset cannot reset your own password).
- `app admin:disable --email <e>` disables an admin account and ends its sessions. The last active `admin` cannot be disabled (error "cannot remove the last active admin user"). An already disabled account is left as is.
- **Password input:** on a terminal you are asked twice, nothing is echoed, and both must match. In a script, pipe one line and pass `--password-stdin` (e.g. `printf '%s\n' "$PW" | app admin:set-password --email ops@example.com --password-stdin`). There is no password flag or environment variable, so the password is not in shell history. At least 8 characters.
- Each command writes the admin audit log (`admin_user.create`, `admin_user.update`, `admin_user.reset_password`) with `AdminID` `cli:<os-user>` and `via: cli`.

## Admin product type

- Product `type` is **mutable** via admin create/update (`simple` \| `virtual` \| `bundle` \| `grouped` \| `configurable` \| `downloadable`). Create may omit `type` (defaults to `simple`); update must omit the field to leave type unchanged — an explicit empty/whitespace `type` is rejected.
- Changing a live SKU between physical and `virtual`/`downloadable` changes whether **new** checkouts require a shipping method (derived in cart validation). Carts already mid-checkout keep the shipping requirement cached from when they last validated.
- `bundle` / `grouped` composition is editable in admin and CSV. `downloadable` file attach/settings are admin HTTP + CSV + product form (PR-1078); grants issue on `order.paid` (PR-1075); customers download via `POST /api/v1/account/downloads/{grantID}` (PR-1077); support revoke/re-issue uses `downloads.write` on order/customer detail. `configurable` options are admin HTTP only (`GET`/`PUT /api/v1/admin/products/{id}/configurable-options`). PUT requires `options`. A missing or null field is 422 and does not clear the rows. An empty array does. Codes are the stable key. A label may change. Once a variant is bound to a code, a replace that drops or renames that code is refused until the binding is removed. The response does not include row ids, and each save mints new ones. The replace runs in one transaction. A failed save leaves the previous options. There is no product-form section. `GET`/`PUT /api/v1/admin/products/{id}/configurable-variant-bindings` stores which variant a full option combination sells. The product page shows one select when there is one option, and one list of complete combinations when there are more. The displayed price is the bound variant's price, or a from/to range when those prices differ. A range keeps the 30-day lowest line and uses the range as the current price. That from/to string is in the 30-day line when the line is shown, and beside Add when it is not. With price history wired, the 30-day figure is the lowest prior price among the priced bindings that is below that variant's current price. Without price history the line stays labeled as the reference offer. A binding with no price in the store currency is left off the list, and add refuses that combination. If those prices cannot be loaded, or the price lister is unwired, the page says not for sale and does not keep the first variant's price. A binding whose product id does not match the variant is rejected by the database (migration 127) and by the service. Options with no bindings show "not for sale" and do not render Add to cart. Add resolves a posted `product_id` plus option codes, or a `combination` value, and refuses a missing combination. A bare variant id is refused while options exist. `POST /storefront/cart/items` cannot buy an optioned configurable: it refuses a bare variant id and does not accept selections. `POST /api/v1/carts/{cartId}/items` is a different API and still accepts a variant id (Phase 12 PR-1094). Phase 13 PR-1094 is a different change. A type change away from `configurable` is refused while binding rows exist. Replacing options does not change price, stock, or search. Adding a value to an existing option is allowed while bindings exist. Adding or clearing an option is not.
- **Replace file (PR-1078 blast radius):** `PUT …/downloadable-files` retargets grants by **asset id**, not "this product only". If other products still attach `old_asset_id`, the API returns **422** unless the body sets `global_retarget=true` (then every grant on that blob moves — including other products' order lines). Response includes `grants_moved` / `grants_revoked`. Expired old grants deleted to free UNIQUE `(order_item_id, asset_id)` vanish (IDs gone; no revoke webhook for those rows). Live UNIQUE conflict publishes `download.grant.revoked`. Subscribe to `download.grant.issued` / `revoked` / `reissued` on outbound webhooks.
- Bundle mode fields (`pricing_mode`, `stock_mode`, `explode_order_lines`) save with the product when type is bundle. The explode checkbox is enabled only when both modes are dynamic. Component and member links use dedicated routes, not the product PUT: `GET`/`POST /api/v1/admin/products/{id}/bundle-components`, `DELETE .../bundle-components/{componentId}`, and the grouped-members pair. A parent of the wrong type is 422. Removing a link that is not there is 404. Adding a required bundle component past `catalog.MaxBundleRequiredComponents` (50) is 422 and the link is not saved. `products.read` lists; `products.write` adds and removes.
- CLI (operator scope, additive — a missing CSV row does not delete a link): `import:bundle-components` / `export:bundle-components` (`parent_slug,component_slug,quantity,required`; empty `required` means true) and `import:grouped-members` / `export:grouped-members` (`parent_slug,member_slug`). Row failures are `line N:` and do not abort the rest of the file. Product CSV exports stored modes and refuses a non-empty mode that does not match an existing product. It does not update modes; use the admin product PUT for that (it still locks the row and rejects dynamic pricing or stock while an own price or stock row exists).

`import:bundle-components` then deletes each updated kit's full-page product tag and product-cache prefix, then one listing shell. `cache_status=purged` with `cache_purged=0` means the file wrote no kit link and the cache was not opened. `skipped` means the cache could not be opened. `timed_out` or `failed` means a kit page delete stopped part-way; `cache_purged` is how many kit pages were already deleted. Re-run the same CSV: link writes are additive and the deletes are safe to repeat. The deadline is 10 seconds plus 100ms per kit, capped at 5 minutes. A listing-shell miss logs `import.bundle_components.cache_listing` and stays `cache_status=purged`: the kit pages are already gone. Search for that kit still waits for `search:reindex`. The Redis client opened for this command is closed before the process returns.

## Downloadable grants (PR-1075)

**Symptom:** customer paid for a downloadable product but has no grant row.

**Check:**

1. Confirm the product `type` is `downloadable` (or a non-exploded bundle with a **required** downloadable leaf) and `downloadable_files` has ≥1 row for that product/leaf.
2. Confirm `order.paid` fired. Publishers: sync payment success, `$0`/`payment_skipped` checkout, `payment.completed` webhooks (after persist), admin/integration status → `paid`. Pending Stripe initiate does **not** fire `order.paid` (wait for capture webhook). Do not expect grants from `checkout.completed` alone. SSR Stripe: enable Stripe + set publishable key; require a real `server.public_base_url` (Stripe `return_url` is built from it, not from request Host). Place-order POST is PRG to GET `/checkout/confirm` (HMAC flash cookie, `Secure` via trusted proxies). SCA/3DS lands on `GET /checkout/payment/return?order_id=…` with neutral “checking payment” copy — do not treat that page as paid. Missing key/secret/base URL → shopper-safe copy + `storefront.checkout.stripe_confirm_unavailable`. Webhook still completes the payment.
3. Look up `download_grants` by `order_item_id = '<orderUUID>/<variantID>'` (same mint as assignment unit ids). Bundle leaf grants use the **parent** line's order_item_id.
4. Global defaults: `catalog.downloadable.default_expiry` / `default_download_limit` (env `SHOPANDA_CATALOG_DOWNLOADABLE_*`). Explicit `default_download_limit: 0` is rejected. Product overrides: `downloadable_grant_settings`.
5. Guest orders issue grants with empty `customer_id` — `ListByCustomer` rejects empty id; list by order item until account-link rebind (follow-up).
6. Approve/refund of a return **revokes** grants for those lines (same TX as assignment revoke). Operator consequence: refunded downloadables lose access. A full payment refund outside returns (admin or Stripe dashboard) revokes all grants of the order (PR-1925).
7. If `order.paid` published but the async issuer failed, there is no durable outbox in this PR — re-deliver the payment webhook / admin paid update / `ApplyStatus(paid)` (they republish `order.paid` on already-completed/already-paid) or call `IssueForOrder`. UNIQUE + IssueIdempotent leave existing rows unchanged (including revoked — paid redelivery does **not** resurrect). Support re-issue is admin `POST /api/v1/admin/download-grants/{id}/reissue` (or the order/customer GUI). Delivery endpoint is PR-1077. Confirmation email on republish is claimed in `notification_dedupe` `(subject_key, kind=order_confirmed)` as `pending` before enqueue and marked `completed` after success (queue job-id alone is not enough on SQS/RabbitMQ); enqueue failure deletes the pending claim so a later paid signal can retry.

## Product page price and VAT note (PR-1913d)

- The product page price is gross: for a store with "Prices include tax" off it is the entered price plus the store country's rate for the product's class. Checkout taxes by the shipping country, so a shopper abroad can see one price on the product page and pay another.
- **No note, entered price shown:** the store has no rate for its own country and the product's class (Settings → Tax), or the rate read failed: look for `storefront.shelf_tax_failed` with `product_id`. The page still renders.
- **Cart or checkout lines show the entered price and no Net / VAT rows:** the pricing preview or the tax settings read failed (`storefront.cart_tax_failed` with `error` and `country`), or the store has no country. Checkout itself is not affected. A card with the entered price and no note means the card rate read failed (`storefront.shelf_tax_failed` with `cards`).
- **Cart VAT differs from the product page note:** the cart and the address step use the store country, later checkout steps the shipping country.
- **A product is taxed at the wrong rate:** open the product and check its **Tax class** (PR-1913e; a CSV import of a new product or **Update attributes** in the product list can also set it, PR-1913j). A class set there wins over the type and the shop default class. If it is empty, check Settings → Tax → Default tax class and the rate row for the country and class. Listing cards whose class lookup failed show the entered price with no note (`storefront.shelf_tax_failed` with `products`).
- **Price filter does not match the card prices** for a store with "Prices include tax" off: filters and sorting use the entered (net) prices.

## Digital-goods tax class (PR-1076)

- `downloadable` lines use tax class `digital`. An unexploded bundle uses `digital` when every required component is downloadable and there is at least one. A required simple or virtual component keeps the bundle on `standard`. Optional components do not change a non-empty required list, so Required is a tax input: optional physical goods with required files tax the whole parent as digital, and required physical goods with optional files stay standard. A kit with no required component and an optional downloadable is refused instead of taxed as standard. A missing optional product on that kit is refused too. A missing or inactive required component fails closed. A required child bundle is not expanded and fails closed. An exploded bundle uses that same required-component rule on the parent total before the split (Phase 12 PR-1093). An all-downloadable exploded kit that previously charged under `standard` now fails checkout when that country's digital rate is missing or 0. Order creation replaces that parent with leaf lines and does not run tax again. `virtual`, grouped, and configurable stay `standard`. Cart + checkout share `EnsureTaxClasses` (existing Meta keys are not overwritten).
- **Release requirement:** run `shopanda migrate` through migration **125**. Migration `108` is the original one-shot copy of non-zero `standard` into `digital`. Migration `125` repeats that copy and installs `tax_rates_mirror_digital`, so later non-zero standard writes keep a missing digital row. Optionally run seed afterward — TaxSeeder is a later idempotent pass via `tax.RateRepository` (`ListByClass` + `CreateIfNotExists`) and does not replace a digital row that already exists.
- **Fail-closed:** if a line is `digital` and there is no usable `tax_rates` row for the destination country (+ store scope fallback), or the digital row has `rate = 0`, checkout recalculate / pricing returns a **validation error** — it does **not** apply 0% VAT. Intentional 0% VAT must use class `zero`, not a zero-bps `digital` row. Operators must still ensure destination coverage for every country they sell into.
- **Zero-rate policy:** a zero-bps `standard` row does not create `digital`. A later update of that standard row to a positive rate creates the missing digital row. Intentional 0% uses class `zero`.
- **Mirror (Phase 12 PR-1089):** inserting or updating a non-zero `standard` rate creates a `digital` row for the same country and store when that row is missing, at the same bps. That copy is a gap-fill so downloadable checkout can proceed. It is not a legal digital VAT rate (Phase 12 PR-1092). Settings → Tax is the admin screen for a deliberate rate (Phase 12 PR-1091).
- **The mirror never overwrites digital.** An existing digital rate stays as stored when standard changes, including a digital row at `rate = 0`. Fixing standard does not heal that row; checkout keeps failing until you set the digital rate itself. Setting standard to `0`, or deleting the standard row, does not zero or delete digital, so downloadable lines keep charging the previous digital bps until you change that digital row. A raw `UPDATE` that moves a standard row's country or `store_id` creates a digital row for the new key and leaves the old digital row.
- **Existing `digital` rows with `rate = 0`:** they fail checkout. `UPDATE` the digital bps, `DELETE` the digital row (a later non-zero standard write will then insert a twin), or move intentional 0% VAT to class `zero` (and stop using class `digital` for that line).
- **Hook / Meta override risk:** a trusted hook that pre-sets `tax_classes` for a downloadable to a non-digital class (e.g. `standard`) skips digital fail-closed for that line — treat as trusted-VAT risk.
- Place of supply at **checkout** is the address country (`tax_country`). Cart tax preview may use the **store** country when no destination is set — not OSS place-of-supply.
- Settings → Tax also holds the tax rules (PR-1913c): `tax.default_class` (one of `standard`, `reduced`, `zero`, `digital`; anything else is a 400) and `tax.included`, store-scoped through the header store. Lines whose product type gives `standard` take the store's default class; `digital` lines are unchanged. A wrong VAT on physical goods after a change: check the default class for that store (`store::<id>::tax.default_class`, then the shop-wide key) and that a rate exists for the country and class. `tax.included` sets the pricing mode (PR-1913g): store value, then shop-wide, then on. Migration 159 stored `store::<id>::tax.included = false` for every store without its own value at upgrade time; a store that already had its own value kept it. A store created later has no row and prices inclusive (unless a shop-wide `tax.included` says false). Shopper charged VAT twice, or not at all: `SELECT key, value FROM config WHERE key LIKE '%tax.included';` and compare with how the merchant entered prices.
- Settings → Tax (`settings.read` / `settings.write`) lists, saves, and removes one country, class, and store rate. The save is one `Upsert`. A non-zero standard save still creates a missing digital row through migration 125 and does not change an existing digital row, including a digital rate of 0. The list flags a digital rate of 0, and a standard rate above 0 with no digital row, because checkout refuses digital goods there. A digital save writes only `digital`. Class `zero` is exactly 0. Other classes are 1 to 10000 basis points. The store control lists known stores; an unknown store id is rejected. Remove deletes that one row. Removing standard does not remove digital. A saved rate whose list refresh fails is still saved. SQL remains available when you are not in the admin:

```sql
-- Deliberate digital rate (does not change an existing digital row).
INSERT INTO tax_rates (id, country, class, store_id, rate)
VALUES (gen_random_uuid(), 'FR', 'digital', '', 2000)
ON CONFLICT (country, class, store_id) DO NOTHING;

-- Heal a zero-bps digital row. Changing standard does not do this.
UPDATE tax_rates SET rate = 2000
WHERE country = 'FR' AND class = 'digital' AND store_id = '' AND rate = 0;

-- Or remove it so the next non-zero standard write can insert a twin:
-- DELETE FROM tax_rates WHERE country = 'FR' AND class = 'digital' AND store_id = '' AND rate = 0;

-- After standard is zeroed or deleted, digital still charges the old bps.
-- Change or remove that digital row yourself. The trigger does not.
-- UPDATE tax_rates SET rate = 1900 WHERE country = 'FR' AND class = 'digital' AND store_id = '';
-- DELETE FROM tax_rates WHERE country = 'FR' AND class = 'digital' AND store_id = '';
```

- Reverse charge / VAT ID is not implemented. OSS CSV columns are unchanged (PR-534). Plugin tax calculators (e.g. `taxdemo`) ignore `tax_classes` — an operator trap if you expect class-aware rates from a flat plugin. Treat live EU digital VAT as needing tax-domain sign-off (Phase 12 PR-1092). The rate table is a seam.

## Admin vouchers (Phase 18)

- Enable on a **virtual** product: `PUT /api/v1/admin/products/{id}/voucher-settings` (`products.write`) with **`enabled` required**, plus `codes_per_unit`, `max_redemptions`. Omitting `enabled` is rejected (does not default to on).
- Checkout snapshots `voucher_codes_per_unit` / `voucher_max_redemptions` onto order lines. `order.paid` issues from that snapshot (legacy rows fall back to live settings).
- Issuance is idempotent on `(order_id, variant_id, seq)`. Code unique collisions retry inside a SAVEPOINT. Publish `voucher.issued` only after commit. Issue, redeem, and return void share per-unit advisory locks; issuance rechecks blocking returns inside the TX. If the async handler fails, `POST …/vouchers/reissue` creates missing codes (and republishes when created=0); `POST …/vouchers/resend-email` with `force` clears the dedupe claim and enqueues a **new** `email.send` job id (dedupe key stays the hashed id set).
- Email dedupe `subject_key` is a fixed-length hash of the sorted id set (btree-safe for 100+ codes). Job ids are fresh UUIDs. Enqueue failure clears the pending claim for retry.
- Return approve/refund voids unused live codes in the same TX as grant revoke. Redeemed live codes refuse approve/refund. A full payment refund outside returns voids every code with uses left and logs fully redeemed ones (`refund.full_refund.redeemed_vouchers`, PR-1925). Redeem refuses while the line is on a blocking return. Voucher lines (snapshot or any live code) are full-quantity only.
- Guest claim / contact-email link stamps `vouchers.customer_id` in the same transaction as the order link.
- Staff register: `GET /api/v1/admin/vouchers`, `…/lookup?code=`, redeem/unredeem (`vouchers.write`; unredeem requires a note). PDF downloads use authenticated `fetch` + blob (Bearer). GUI gates nav / order panel on `vouchers.read`.
- Not a coupon and not store credit — codes are redeemed by staff, not at checkout.

## Removing an admin account

- An account with an admin role (`admin`, `manager`, `editor`, `support`) cannot be deleted as a customer: `DELETE /api/v1/admin/customers/{customerId}` and the account's own delete (`DELETE /api/v1/account`, storefront **Security → Delete account**) return **422** "account has an admin role and cannot be deleted; disable it under Admin users instead". The admin refusal is written to the audit log (`customer.delete`, result `error`). PR-1935.
- **Settings → Users & Roles** lists admin accounts from `GET /api/v1/admin/users` (role other than `customer`, sorted by email, read 100 at a time until the last page; PR-2110). It needs `settings.read`. A Manager or Support account without it sees "Your account does not have settings access."
- To take an admin out of service: **Settings → Users & Roles** (`/admin/settings/users`) → set status **disabled** (sessions are revoked). This keeps the row; nothing else is needed.
- To turn an admin back into a shopper (PR-1997): **Settings → Users & Roles** → role **Customer (no admin access)** → **Save role** → confirm. API: `PUT /api/v1/admin/users/{userId}` with `"role": "customer"`. The account's sessions end (token generation bumped) and it drops off the admin list. Same guards as any role change: not your own role (403), not the last active admin (422 "cannot remove the last active admin user"). After that the account is an ordinary customer and can be deleted like one. Creating an admin user with role `customer` is still refused.
- The check is also in the delete statement (`role = 'customer'`), so a promotion racing a customer delete cannot remove the new admin.

## Admin store credit issuance

- `POST /api/v1/admin/customers/{customerId}/store-credit/issue` mints store credit; gated by the dedicated `customers.store_credit.write` permission (`RoleAdmin` only by default), not `customers.write`.
- **Cap:** a single issuance is capped at `store_credit.max_issue_amount` (minor units, default `100000`; `0` disables the cap). Set this to your actual risk tolerance — the default is a conservative placeholder, not a business-approved limit.
- **Idempotency:** send an `Idempotency-Key` header on issuance requests. A retried request with the same key (e.g. after a client timeout with an ambiguous response) is a no-op instead of crediting twice; requests without the header are unprotected, matching pre-existing behavior. Uniqueness is per-customer, enforced by a DB constraint (migration `064_store_credit_idempotency.sql`), not just an in-process check.
- Every issuance (success or failure) is written to the admin audit log (`AuditStoreCreditIssue`), same as payments/returns.

## Admin audit log (PR-1918i, PR-1918i2)

- **Settings → Audit Log** is a paged grid with a total. It filters by action, resource type, resource id, admin (id, email or name), result and dates, and hides views (`*.read`, `*.list`, `*.get`, `*.stats`) by default. Exports (`GET /api/v1/admin/audit/export`) take the same filters and hold every matching entry.
- **Dates:** a `from` / `to` given as `YYYY-MM-DD` is now a day in the shop time zone (`locale.time_zone`, default `Europe/Warsaw`), as on the dashboard (PR-2212). Before PR-1918i it was a UTC day. RFC 3339 values with an offset are unchanged. The list answers `time_zone`.
- **Retention:** the screen shows `audit.retention_days` when it is above 0 (the `audit.retention` job deletes older rows at 03:00 UTC). A value that does not parse shows as no limit; the job logs the error.
- **Admin names** are read from the account when the page is shown, not stored. A deleted admin shows the stored id. The admin search text is not written to the audit entry of the list view (only `admin_filter: true`).
- **Migration 161** adds `idx_admin_audit_log_errors` (errors only, newest first) and `idx_admin_audit_log_admin` (`admin_id, created_at`). It runs in a transaction, so each build blocks writes to `admin_audit_log`, and with them every audited admin action, until it ends. On a large log, create both by hand first with `CREATE INDEX CONCURRENTLY IF NOT EXISTS …` (same definitions as in `migrations/161_add_admin_audit_log_grid_indexes.sql`); the migration then skips them.
- **Slow total:** the total is a `count(*)` over the filtered rows. With no retention and many years of entries, set `audit.retention_days` or narrow the dates.
- **Request id (PR-1918i2):** each new entry stores the request id of the call that made it (`metadata.request_id`; the `X-Request-ID` the client sent when it is safe, else a generated one, echoed in the response header). The detail row shows it as **Request ID**. To read what the server logged for that save, search the server log (journald, `docker logs` or the log file) for `"request_id":"<id>"`. The `admin.action` / `admin.action.failed` lines carry `request_id` too. Entries from before PR-1918i2 and CLI actions have none.
- **Action names and links (PR-1918i2):** core actions show a name; plugin actions show their code. The resource links to the object while it exists (looked up per page, one query per type). Searching **Resource** by name scans products, categories, pages, promotions, coupons and content blocks by name (`ILIKE`); on a very large catalog narrow by type or dates. Customers are linked but not shown or searched by name.

## Admin jobs (retry/cancel)

- `GET /api/v1/admin/jobs` (list, filter by `type`/`status`, paginated) and `GET /api/v1/admin/jobs/{id}` (detail, incl. `payload` and `last_error`) are gated by `jobs.read`; `POST /api/v1/admin/jobs/{id}/retry` and `POST /api/v1/admin/jobs/{id}/cancel` are gated by `jobs.write`. Both are admin-only (`RoleAdmin`), same as `audit.read` — no other role has them by default.
- **Retry** only works on a job currently `failed`: transitions its status from `failed` back to `pending` and sets `run_at` to now so the worker picks it up again on its next poll, with the job's full number of tries. Since PR-1945 `attempts` is **not** reset: attempt numbers only grow, so a late result from a worker whose claim was taken back can never close the new run. The limit grows by the job's tries instead (`jobs.retry_base`): a `3/3` failed job shows `3/6` after Retry, and the invoice e-mail heal does the same. Any other status (`pending`, `processing`, `done`, `cancelled`) returns **409 conflict** naming the job's actual status — retry is never a silent no-op.
- **Cancel** only works on a job currently `pending`: flips it to the terminal `cancelled` status so it is never dequeued. **There is no in-flight cancellation** — a `processing` job cannot be cancelled via HTTP cancel. For a **stuck** processing claim (worker dead, past min age), use CLI `jobs:requeue` (keeps attempts); otherwise wait for fail then `jobs:retry`.
- **Postgres-only.** Both the read endpoints and retry/cancel require the configured job queue driver to satisfy the `jobs.Reader`/`jobs.Admin` ports — true for the built-in Postgres queue, not for a broker-backed driver (Redis, RabbitMQ, Kafka, SQS). If a non-Postgres driver is configured, `serve` fails at startup with a clear error rather than silently omitting these routes.
- Every list/get/retry/cancel call is written to the admin audit log (`job.list`, `job.read`, `job.retry`, `job.cancel`; `ResourceType: "job"`), same as payments/returns/store credit. CLI `jobs:requeue` writes `job.requeue`.
- No bulk operations yet (e.g. "retry all failed of type X") — single-job actions only.
- **CLI equivalents** (PR-1032 / PR-1565b / PR-1576, for deploy scripts/CI that shouldn't need HTTP + auth): `app jobs:list […]`, `app jobs:show <id>`, `app jobs:retry <id>`, `app jobs:requeue <id> [--min-age=5m|--terminal [--force]]`, `app jobs:cancel <id>`. List/show use cheap postgres introspection (no plugin init). Retry/cancel/requeue boot plugins and use the **bound** queue (OnQueueBound fence). Audit `AdminID` is `cli:<os-user>`; requeue audit always records `terminal`, `force_flag`, `force_required`, and `snapshot` (`pre_get` before status is known, `pre_lock_get` after Get).
- **`jobs:requeue` vs `jobs:retry`:** retry is failed→pending with a fresh try budget (`attempts` kept, limit raised; PR-1945) and **no** OnRequeued. Default requeue is processing→pending **keeping attempts**, only when the claim matches `attempt` and is older than `--min-age` (default **`DefaultRequeueMinAge` = 5m**; CLI rejects ages under 1s). **Production `failed` rows are exhausted by construction** (`Fail` only marks failed when `attempts >= max_retries`, including `max_retries=0`) — use **`jobs:retry`** (fresh try budget) or **`jobs:requeue --terminal --force`** (keep attempts + OnRequeued). Bare `--terminal` without `--force` is only for anomalous non-exhausted failed. CLI `--force` is also required for **`done` / `cancelled`**; it is a **no-op** when not required (scripts may always pass `--force`). **`Queue.Requeue` + `WithRequeueTerminal()` does not enforce `--force`** — CLI-only; API callers are ungated. Do not combine `--terminal` with `--min-age`. Age is evaluated on the **database clock** (Postgres) for processing reclaim only. OnRequeued fence hooks run under reclaim lock **before** the job is dequeueable again; hook error/panic fails the reclaim (row stays in prior status; no success audit). Hooks must not `UPDATE jobs` for the same id on another connection. Distinct errors: too-fresh / wrong-attempt / not-found / not-processing / not-terminal / conflict. Non-UUID ids are treated as not-found on Get / Requeue / Retry / Cancel (Postgres `jobs.id` is uuid) so `jobs:requeue|show|retry|cancel <not-a-uuid>` and admin get do not surface SQLSTATE `22P02`. Age alone does not prove the worker is dead. Same OS-user trust boundary as `jobs:retry`. Postgres-queue-only for CLI (`--terminal` unsupported on Redis/brokers).

## Kafka job queue: delayed jobs (PR-1941)

With `queue.driver=kafka`, retries and jobs with a future run time wait in the delay topic (`<prefix>.jobs.delay`).

- A worker checks the delay topic at most once every 5 s. A due job can start up to 5 s late.
- A job that is not due yet is written back to the delay topic and the old copy is committed. The delay topic therefore holds several copies of a waiting job (one per pass); only the newest is uncommitted. This is expected, not a duplicate job.
- A crash between write-back and commit can leave two live copies, so the job may run twice (at-least-once, as everywhere in the queue). Handlers must be idempotent.
- Before PR-1941 a not-due job fetched from the delay topic was never fetched again until restart, and a later due job's commit skipped it: the retry was lost.
- Check: consumer group `<prefix>.delay` lag on `<prefix>.jobs.delay` should stay small; growing lag while workers run means passes fail — look for `worker.dequeue.failed` lines whose error starts with `job_queue: promote`.

## RabbitMQ queue reconnect (PR-1943)

- With `queue.driver=rabbitmq`, a closed connection or channel (broker restart, network break) is replaced before the next enqueue or dequeue. The queue dials again, opens a channel and declares its three queues again. No process restart is needed.
- Redials are at least 1 s apart. During that second, queue calls return the last dial error (the worker logs its usual dequeue failure and keeps polling).
- Logs: `job_queue.rabbitmq.reconnected` (info, with `dropped_inflight`) and `job_queue.rabbitmq.reconnect_failed` (warning, with `error`).
- Jobs running when the channel closed: the broker puts their unacked messages back on the queue, so they run again (at-least-once). Their complete/fail returns "outcome not applied"; handlers must be idempotent.
- While the broker is unreachable, one redial can block queue calls up to the 30 s connect timeout.

## Admin cache (stats / clear)

Cache occupancy/clear also has an admin GUI under **Operations → Cache** (PR-1043). Purge-by-URL is API/CLI only today (`POST /api/v1/admin/cache/purge-url`, `app cache:purge-url`).

- `GET /api/v1/admin/cache/stats` is gated by `cache.read`. `POST /api/v1/admin/cache/clear` targeted clears (`{"prefix":"..."}` / `{"tag":"..."}` / `{"key":"..."}`) are gated by `cache.write`; `{"all": true}` requires the distinct `cache.clear_all` permission — a full flush is a bigger blast radius (every cache consumer pays a cold-cache penalty at once, including the storefront full-page cache) than a targeted clear. `POST /api/v1/admin/cache/purge-url` requires `cache.purge_url` (FPC path escape hatch). All four permissions are admin-only (`RoleAdmin`) by default, same as `jobs.read`. 403 is a well-formed selector the caller is not allowed to run; 422 is an invalid body (missing/empty/whitespace selector, `{"all": false}`, more than one selector, or a non-cacheable purge path).
- **Stats** are approximate occupancy, not a live hit/miss rate for L2. Postgres runs `COUNT(*)` with a 1.5s statement cap, then falls back to `pg_class.reltuples` (planner estimate; can lag `ANALYZE`). When that fallback is used, the payload sets `l2.approximate: true` — treat `keys`/`tag_rows` as a stale estimate, not an exact count. Expired rows the cleanup job has not swept yet are included. Redis reports `DBSIZE` of the configured database (the whole DB, not just this store's key prefix) and `used_memory` from `INFO memory` when present. L1 (this process's permission catalog and, when the storefront is enabled, category-nav tree) reports entry count plus process-lifetime hit/miss counters — no backend round trip. Successful HTTP `cache.stats` calls are **not** audit-logged (the endpoint is polled); failures still are. CLI `cache:stats` is not audited.
- **Clear by prefix/tag/key** calls the same `DeleteByPrefix` / `DeleteByTag` / `Delete` the rest of the app uses. An empty/whitespace selector is rejected so `{"prefix":""}` cannot sneak a full-table wipe past `cache.clear_all`. Prefix is a **literal** string — Redis glob metacharacters (`*`, `?`, `[`, `\`) are escaped, so `{"prefix":"*"}` with only `cache.write` deletes keys that literally start with `*`, not the whole store. Exactly one selector is required. Targeted prefix/key clears do not return a `deleted` count (tag/`all` do).
- **Clear all** scan-and-deletes L2, then clears this process's L1 stores. On Redis it **never** calls `FLUSHDB`/`FLUSHALL` — only keys under `cache.redis.key_prefix` are removed, so rate-limit ZSETs and queues sharing the instance are left alone. Empty prefix is refused at FlushAll (and rejected at config load). Redis SCAN is not a point-in-time snapshot: a concurrent `SetWithTags` during a flush can leave tag-index orphans that `cache.cleanup` (`DeleteExpired`) later reclaims. `deleted` is **value keys** only (Postgres `cache` rows; Redis keys that are not `tag:` / `__keytags:` / `__purge:`). Postgres FlushAll is an exact delete of both tables in one statement — on a large UNLOGGED cache it can stall the admin request and contend with writers. Other API replicas keep their own L1 until TTL (seconds) or their own in-process invalidation events; the CLI process has no L1 at all.
- **Picking what to clear (PR-1906c):** in **Operations → Cache**, Tag and Prefix list the families the core writes (`GET /api/v1/admin/cache/catalog`). For a family with an id, the form looks the object up through the products, categories, pages, content blocks and stores APIs, so the operator also needs read access there; without it the form says so, and **Other value…** takes the id. Sign-in lockouts (`auth:lockout:`) clears every failed sign-in counter at once. Plugin tags and keys are not listed; type them under **Other value…**. The API is unchanged: the form sends the same `{"tag": …}` / `{"prefix": …}` body.
- **Key search and counts (PR-1906c2):** Key mode searches stored keys by their start (`GET /api/v1/admin/cache/keys?prefix=…`, `cache.write`, 3 to 512 characters, 50 results). On Postgres it is an index range scan. On Redis it is a `SCAN MATCH` under the store prefix that stops once it has found more than 50 keys, or after 1 s, so a rare prefix on a large Redis may list only part of its keys (the form says to type more); each search walks keys like `DeleteByPrefix` does, so it is not for scripts. The count under a chosen tag or prefix (`GET /api/v1/admin/cache/count`) is a join count on Postgres (the number a tag clear reports), `SCARD` on Redis (approximate: tag sets keep keys until they are cleared), and a prefix count capped at 10000 on Postgres; a prefix on Redis and anything over 1.5 s show **unknown**. Only failures are audit-logged (`cache.keys`, `cache.count`).
- **Migration 162** adds `idx_cache_key_pattern` (`key text_pattern_ops`), used by key search, prefix counts and prefix clears. It runs in a transaction, so the build blocks writes to `cache` (and so every cache write) until it ends. On a large cache table, create it by hand first with `CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_cache_key_pattern ON cache (key text_pattern_ops);`; the migration then skips it.
- Every **clear** (including targeted) is written to the admin audit log (`cache.clear`; `ResourceType: "cache"`) with the mode and target.
- **When cached content looks stale:** first try a targeted clear of the entity prefix (`product:<id>:`) or tag; use `--all` / `{"all": true}` only when you need a cold cache everywhere. Then wait out L1 TTL on other replicas (permission catalog 30s, storefront category tree 45s) or restart those processes.
- **CLI equivalents:** `app cache:stats [--json]`, `app cache:clear --prefix=<p> | --tag=<t> | --key=<k> | --all` — same `cache.AdminService` as the HTTP routes. **The CLI has no RBAC** (same pattern as `jobs:retry` / `jobs:cancel`): anyone who can run the binary as the deploy user can `cache:clear --all`. That is an ops trust boundary, not HTTP `cache.clear_all` parity. `cache:clear` writes `cache.clear` to the audit log with `AdminID` `cli:<os-user>`. `cache:stats` from the CLI will show empty L1 (this is a separate process, not `serve`).

## Admin schedules (list/trigger/enable/disable)

- `GET /api/v1/admin/schedules` is gated by `jobs.read`; `POST /api/v1/admin/schedules/{name}/trigger`, `.../enable`, `.../disable` are gated by `jobs.write` — same permissions as job admin (schedules and jobs are the same operational surface).
- **The scheduler runs as a separate OS process from the API server in production** (`./app scheduler`, not embedded in `./app serve` — see "Runtime Modes" in the Developer Guide). Because of that, this admin surface is Postgres-backed, not read from this server's own memory:
  - **List** always reflects reality — whichever process is actually running (the standalone `scheduler` command in production, or `serve` with an embedded scheduler in dev) upserts its registered task names/specs into `scheduler_tasks` every time it starts.
  - **Enable/disable** always works and takes effect in the real running scheduler without it needing a restart — its tick loop checks the same `scheduler_tasks.enabled` column on every tick before firing a task.
  - **Trigger is the one operation that needs a live scheduler in *this* process.** In a standard production deployment (`serve` without an embedded scheduler), triggering returns **409 conflict** — `"this server process has no embedded scheduler to trigger from"` — because there is no in-process function to call. It works immediately in `dev` mode (`./app dev`, which embeds the scheduler by default) or any `serve` deployment that explicitly opts into embedding.
  - If you *do* see `409` with a different message — `"is registered but not part of this process's local scheduler"` — that means more than one process is embedding a scheduler with different task sets (e.g. two `serve --embed-scheduler` instances with different plugin configs). Running more than one embedded scheduler is unsupported: each one independently fires its own tick, so more than one active at a time double-fires every scheduled task. Fix by running exactly one embedded scheduler, or none (standalone `./app scheduler`, the recommended production setup).
- A disabled task can still be triggered manually — disabling only stops the *automatic* tick from firing it, exactly like a paused-but-manually-runnable job.
- Unknown task name: **404**, on any of the four endpoints.
- **Missed minutes (PR-1944):** the scheduler evaluates each minute at most once. If the clock steps back, or two ticks land in one minute, the repeated minute does nothing. If ticks were missed (clock stepped forward, stalled process), the next tick catches up the **5 most recent** missed minutes; a task that matches several of them fires once. Older missed minutes are skipped and logged as warning `scheduler.minutes.skipped` (`count`, `from`, `to`) — run `schedule:trigger <name>` for any task you need from that window. Minutes missed while the process was down are not caught up after a restart.
- Every list/trigger/enable/disable call is written to the admin audit log (`schedule.list`, `schedule.trigger`, `schedule.enable`, `schedule.disable`; `ResourceType: "schedule"`).
- **CLI equivalents** (PR-1032): `app schedule:list [--json]`, `app schedule:enable <name>`, `app schedule:disable <name>` call the exact same `schedulerApp.Service` methods as the HTTP routes above (Postgres-backed, always work regardless of process), and write to the same admin audit log the HTTP routes do (`schedule.enable`/`schedule.disable`/`schedule.trigger`), with `AdminID` set to `cli:<os-user>` instead of a real admin user ID (there's no authenticated admin session in a CLI invocation).
- **`app schedule:trigger <name>` does not call the same method the HTTP route does** — the CLI process has no embedded scheduler to reuse either, so instead of hitting the same 409 a `serve`-without-embedding process would, it registers every task itself (mirroring `./app scheduler`'s own registration, including plugin-registered cron jobs) and fires the requested one directly, then exits once it's done. This means CLI trigger always works where HTTP trigger against production `serve` doesn't — that's by design (see the source comment on `runScheduleTrigger`), not a bug in either.
- **`schedule:trigger` pays the full plugin-bootstrap cost on every call** (`registry.InitAll`, permission registry freeze, stock syncer wiring) — the same construction `./app scheduler` does at its own startup, needed so a plugin-registered cron task can be triggered too, not just the four built-in ones. If any installed plugin's `Init()` has side effects (webhook (re-)registration, background goroutines, outbound calls), those fire on **every** `schedule:trigger` invocation, even when triggering a task unrelated to that plugin. Fine for occasional manual/ops use; think twice before wiring `schedule:trigger` into a tight automated loop (e.g. a CI step that runs on every commit) if any installed plugin does non-idempotent work in `Init()`.

## Cache cleanup (`cache.cleanup`)

Runs every 5 minutes (`*/5 * * * *`) via the scheduler → job queue → worker, same as the other built-in recurring tasks.

- **Postgres (`cache.driver=postgres`, the default):** deletes rows from `cache` whose `expires_at` has passed, then (a separate statement) deletes `cache_tags` rows whose key no longer exists. The orphan sweep is a sequential `NOT EXISTS` scan of `cache_tags` — `idx_cache_tags_key` does **not** make it cheap; that index is for the per-key deletes in `Delete` / `DeleteByPrefix` / `CompareAndSubtract`. A large tag table can make one tick slow, but it is still one SQL statement, not a per-member loop.
- **Redis (`cache.driver=redis`):** value keys expire on their own via Redis TTL. The job is **not** a no-op: it `SCAN`s tag sets (`tag:*` under the configured key prefix) and, in pipelined batches, `EXISTS`-checks each member and `SREM`s those whose value key is already gone. Empty tag sets are deleted atomically. **Cost is O(total tag-set membership)** — a popular category tag once full-page cache is on can make a single `cache.cleanup` tick take noticeably longer than on Postgres. Watch job duration and the `deleted` field on `cache.cleanup.complete` (that count is members pruned, not value keys TTL-evicted). There is no cardinality cap; if cleanup ticks start running past the next 5-minute schedule, the tag set itself is the thing to inspect. A non-set key under the reserved `tag:*` prefix (or a transient error pruning one tag) is logged as `redis.cache.prune_tag_skipped` and skipped — the rest of the scan still runs; the job does not fail the whole tick for one bad key. If that event repeats, find and delete the offending Redis key. Purge-key recovery failures log `redis.cache.purge_expire_failed` / `redis.cache.purge_restore_failed` / `redis.cache.purge_restore_cleanup_failed` (the last one: membership was already restored onto the live tag key, but deleting the now-redundant purge key itself failed — the purge key's own TTL still reclaims it eventually).

## Search reindex (`search:reindex`)

- **Meilisearch: every product shows price 0 / "out of stock" in search.** Documents written before PR-1955 have no price or stock. Run a full `search:reindex`. Also run one after `import:prices` and after changing the default store or its currency: neither reindexes by itself (index prices use the default store's currency). See [DEPLOYMENT.md — Meilisearch: full reindex after upgrading past PR-1955](docs/guides/DEPLOYMENT.md#meilisearch-full-reindex-after-upgrading-past-pr-1955).
- **After deploying PR-1079 (search visibility schema): migrate → full `search:reindex` → then enable `catalog.visibility.enforce`.** See [DEPLOYMENT.md — Meilisearch / search visibility schema (PR-1079)](docs/guides/DEPLOYMENT.md#meilisearch--search-visibility-schema-pr-1079). Migration `110` adds `products.search_visible_*` / `search_purchasable` with `DEFAULT true` (Postgres fail-open until reindex). Meili unreindexed docs lack those attrs; query filters use `(attr = true OR attr NOT EXISTS)` so missing fields also fail open — **but** enforce must stay off until reindex finishes, or Total/Facets disagree with the post-filter safety net. Meili also filters `(status = "active" OR status NOT EXISTS)` as defense in depth (fail-open until reindex writes `status`). After migrate, prefer a full reindex in a low-write period before enabling enforce. Ongoing freshness for Phase 12 visibility fields is covered by PR-1080 on-save triggers (plus the existing PR-1036/1049 stock paths).
- **`app search:reindex` runs as a background job (PR-1033), not inline in the CLI process.** It creates a `search_index_runs` row, enqueues a `search.reindex` job onto the configured queue, and returns immediately (unless `--wait`) — the actual scan-and-index work happens in whichever process runs the worker (`./app worker`, or `serve`'s embedded worker). A CLI invocation with no worker running anywhere just enqueues a job that never gets picked up; check `jobs:list --type=search.reindex` if a reindex seems to be stuck at 0 progress.
- **`--wait`** polls the run row every 500ms and blocks until the worker marks it `completed` (prints the indexed/total count) or `failed` (non-zero exit, prints the last error). SIGINT/SIGTERM while waiting exits with an error but does **not** cancel the job itself — the reindex keeps running in the background; re-run `search:reindex --wait` (or check `jobs:list`) to see it finish.
- **`jobs:list`/`jobs:show`/the jobs admin API (PR-1028/1029/1032) show the underlying `search.reindex` job's queue status only** (pending/processing/done/failed, attempts) — a stuck or failed reindex is retried/investigated through that same job admin surface as any other job. They do **not** show reindex-specific progress: `search_index_runs.processed_count`/`total_count` isn't exposed there — for that, use `search:reindex --wait` (final count only, not live) or `GET /api/v1/admin/search/reindex/{runID}` (PR-1035; live `total_count`/`processed_count`/`status`).
- **`search:reindex` (the CLI command) itself always triggers a full-table scan** — the same scope it always did. Partial/scoped reindex (explicit product/category IDs, or "changed since") is available via `POST /api/v1/admin/search/reindex` (PR-1035; a single product ID indexes synchronously, everything else is queued) — `ReindexService.Trigger` resolves any of these to a `search.ScopeProducts`/`ScopeCategories`/`ScopeSince`/`ScopeAll` value before enqueueing. A scope covering more than `search.reindex_full_scan_threshold` (default 20%, config-overridable) of the catalog is automatically substituted with a full scan by `Trigger` itself before enqueueing — visible, not silent: the run's recorded `scope_params` still shows what was requested.
- **On-save indexing covers most admin-driven catalog edits (PR-1036, PR-1080) — not every write path.** Editing a product, its price, its stock (via the admin inventory screen), its category assignment, a variant create/update, a bundle component add/remove, or a downloadable file attach/replace/remove through the admin API enqueues a scoped reindex — event-driven, debounced (`internal/application/search.IndexUpdateSubscriber`, a few seconds per product), via the same job queue/`search_index_runs` tracking as every other reindex. PR-1080 fans leaf product/stock/price/variant events out to parent bundles (`BundleParentLookup`) so dynamic-kit `HasPrice` / `QuantityPositive` stay fresh when a leaf deactivates, gains a second variant, or crosses zero stock. Linked-child assignment and download-grant issue/revoke do **not** trigger reindex (index-time Resolve uses empty assignment context; grants are post-purchase). **Still stale until a manual/scheduled `search:reindex`:** CSV `import:bundle-components` attempts to purge the kit full-page cache and product cache (Phase 12 PR-1097) and still does not batch-trigger search. The command exits non-zero if a kit page delete does not finish. `import:downloadable-files` does not batch-trigger (accepted gap from PR-1080; out of scope for PR-1081). **Plugin `CatalogSeedPort` / `CatalogPriceSeed.Update` (PR-1567) does not publish `pricing.EventPriceUpserted`** — after a product plugin CSV re-seed that changes prices, run `search:reindex` (or purge FPC/product-cache) yourself; seed also bypasses admin grouped/dynamic-bundle price guards. **`import:products` is wired (PR-1081):** each successful create publishes `catalog.EventProductCreated`; the CLI registers `rewrite.Subscriber` on that bus (required for `/<slug>` — serve cannot see the CLI bus) and batch-Triggers created product IDs when `ReindexService` is available (same fallback log pattern as `import:stock`). Price CSV is covered indirectly — each row publishes `pricing.EventPriceUpserted`, and the subscriber fans parents out — but a huge price import still incurs one debounced event path per distinct product (same as before PR-1080).
- **Checkout, reservation-expiry release, and returns restocking now all publish `inventory.EventStockUpdated` too (PR-1049)** — closing what was previously the biggest gap in this coverage: an ordinary customer purchase (`internal/application/checkout.ReserveInventoryStep`, via `WithStockEventPublishing`), a reservation expiring and its stock being restored (`inventoryApp.ReservationExpiryHandler`, via `SetEventPublishing`), and a return being received and restocked (`internal/application/returns.Service.Receive`) all now keep the index fresh, the same as an admin-panel edit. The two **bulk** stock-mutation paths (`import:stock` CLI/CSV, and the ERP `StockSyncService.UpsertBySKU` sync) deliberately do **not** publish a per-row event — that would enqueue one reindex per row on a large import. Instead, when a `ReindexService` is successfully wired, each collects every product it actually committed during its own run, **expands that set through `BundleParentLookup` so parent kits are included (PR-1080; batched, on a timeout separate from enqueue; 10,000+ IDs skip expansion and full-scan)**, and fires one `ReindexService.Trigger(ScopeProducts{...})` call afterward (`StockImporter.WithReindex`+`WithBundleParents` / `StockSyncService.SetReindexService`+`SetBundleParents`), letting the existing full-scan-threshold/hard-cap logic (PR-1034) take over automatically if the touched set is large. That wiring is not guaranteed on every entry point: `import:stock` continues without reindexing when `newSearchReindexService` fails (logged `import.stock.reindex_service_unavailable`), and the standalone `worker` does the same when `newWorkerReindexService` fails — there is then no `Trigger` call, and the existing manual/scheduled `search:reindex` remains the fallback. Wiring a real `ReindexService` into `serve`'s embedded ERP sync path was straightforward once the queue exists; the standalone `worker` process needed the same two-step wiring `serve` itself uses (queue exists only after `setupWorker` runs, `ReindexService` needs that queue) plus `IndexUpdateSubscriber` on the worker's own bus so reservation-expiry events in that process actually enqueue a reindex — see `cmd/api/main.go`'s `runWorker`. `schedule:trigger`'s own plugin bootstrap (any named cron task, not specifically ERP sync) is not wired to a `ReindexService` at all — a deliberate, low-value-to-close gap for that one low-frequency, manual-trigger CLI path.

- See `docs/guides/DEVELOPER.md`'s "Add Custom Event Listeners" section for the exact events a plugin author needs to publish to participate in on-save indexing for whatever isn't covered above.
- If the worker process crashes mid-run, the `search_index_runs` row is left `processing` with a partial `processed_count` — it is not automatically resumed or retried. **A reconciliation sweep now runs automatically** (`search.reindex.reconcile`, cron `*/30 * * * *`, PR-1048): every 30 minutes it checks every run still `processing` after 2 hours (`ReconcileHandler`'s `staleAfter`) against its underlying `search.reindex` job (found via `payload->>'run_id'`, `jobs:show <job-id>`). If that job has already reached a real terminal status (`done`/`failed`/`cancelled`), **or no such job exists at all** (e.g. `ReindexService.Trigger`'s `Create` succeeded but `Enqueue` never did), the sweep corrects the run to `failed`, recording why in `last_error` — in both cases nothing will ever call `Finish` for that run again. It deliberately does **not** touch a run whose job is *found* still `pending`/`processing`: job status alone can't distinguish a genuinely orphaned job (the crashed-worker case — there is no lease/heartbeat on the `jobs` table, so a job a worker was handling when it died stays `processing` forever too, with nothing to ever reclaim it) from one still legitimately running or retrying — that case is left `processing` for an operator to judge manually (see below). Run `schedule:trigger search.reindex.reconcile` to fire the sweep immediately instead of waiting for the next tick.
- **For the ambiguous case the sweep leaves alone** (the run's underlying job is *found* but still `processing`/`pending`) — first confirm independently that the job is never coming back (e.g. the worker process that held it is confirmed dead/restarted, and no reindex is actually progressing), then run `app search:reindex-runs:reconcile <run-id> --reason="<why>"` to flip that one run to `failed` with your reason recorded in `last_error`. It refuses (409) if the run isn't currently `processing`, and requires `--reason`. This is the supported alternative to editing `search_index_runs` directly in the database.
- **The sweep is race-safe and bounded.** Marking a run `failed` is a conditional write (only a still-`processing` run is touched) — if the run finished concurrently between the sweep reading it and acting on it (e.g. an admin ran `jobs:retry` on the same job and it went on to complete), the sweep's now-stale decision is silently dropped rather than clobbering the real outcome; same guard applies to the manual CLI command. Each tick checks at most 500 stale runs within a 5-minute budget — a mass-orphan event (many workers crashing at once) is drained across however many 30-minute ticks it takes rather than one tick running unbounded. A persistent failure (not the benign "already finished concurrently" case — a genuine connectivity/permissions problem checking or correcting runs) makes the `search.reindex.reconcile` job itself fail and retry, visible via `jobs:list --type=search.reindex.reconcile`, instead of silently reporting `done` while doing nothing.
- **The automatic sweep is Postgres-queue-only** (`queue.driver=postgres`), the same constraint `jobs:list`/`jobs:show`/`jobs:retry`/`jobs:cancel` already have (job introspection has no equivalent for a broker-backed queue — see this file's own note on those commands). It looks up a run's underlying job by querying the `jobs` table directly, which is only ever populated when Postgres is the actual queue backend; on `redis`/`rabbitmq`/`kafka`/`sqs`, that table stays empty regardless of what's really running, so the handler and its cron registration are skipped entirely rather than risk reporting every live job as "missing" and failing its run out from under it. **On a broker-backed queue, only the manual CLI path applies** — `search:reindex-runs:reconcile` never reads the `jobs` table, so it works the same regardless of queue driver.
- **A run is only marked `failed` once the underlying job has exhausted its retries** (`DefaultMaxRetries = 3`, with backoff) — a transient error on attempt 1 or 2 is logged (`search.reindex.attempt_failed_will_retry`) but leaves the run `processing` for the next attempt, since the job may still go on to succeed. `--wait`/`jobs:show <job-id>` may show a few retry log lines before either side settles; that's expected, not a stuck run.
- **No snapshot isolation across a run's product scan.** The old CLI-inline reindex wrapped its whole scan in one `REPEATABLE READ` transaction; the job-based version scans in independent batches with no shared snapshot, so a product created or deleted concurrently during a reindex can be skipped or (less likely) double-indexed — the usual offset-pagination-under-concurrent-writes caveat. This is a deliberate, accepted trade-off (a transaction held open for an entire catalog scan, now potentially spanning several worker poll ticks, is its own risk — it blocks autovacuum for as long as it's open), not an oversight. If this matters for your catalog's write volume during reindexes, prefer running `search:reindex` during a low-write window.

## Full catalog import (`import:catalog`, PR-1967)

`app import:catalog products_full.csv` creates missing categories, products and variants, sets stock (units not yet sold, as `import:stock`) and the price (PR-1988), and links each product to its row's category. Format: `docs/guides/MERCHANT.md`.

- Logs: `import.catalog.start`, `import.catalog.complete` (`rows`, `categories_created`, `products_created`, `variants_created`, `stock_updated`, `prices_written`, `category_links`, `skipped`), then `import.catalog.row_error` (warn, one per row error, with the file line). Any row error makes the command exit non-zero after the other rows are written.
- Price: a decimal in the row's store currency (minor-unit digits from ISO 4217; an unknown code counts as 2). A blank `store` writes the price under the **default store's id**, not the global `store_id = ''` row: the default storefront reads its own store row first, so the import is never hidden by an older store row. Other stores still fall back to the global row. Prices are written without a per-row `pricing.price.upserted` event (as `import:prices` in the CLI); the reindex at the end covers search.
- It runs in steps (categories, products, stock, prices, links), each committed on its own. If it stops halfway, run the same file again: existing rows are reused, not duplicated.
- Existing products, variants and categories are not changed. Plugin import row hooks do not run (they run on `import:products`, `import:stock`, `import:categories`).
- One search reindex is triggered for the products of written rows (`import.catalog.reindex_service_unavailable` when it cannot be; then run `search:reindex`). Product URLs are written as in `import:products`.

## Attribute CSV group flag and options (`import:attributes`, PR-2133, PR-1948c)

- `import:attributes` replaces every attribute and group definition with the file: an attribute or group that is not in the file is removed (its product values stay on the products). Export first and edit that file.
- `export:attributes` writes `group_hidden` (the group's **Hide on product form**) after `group_label`: `true` / `false` on rows with a group, empty without one.
- `import:attributes` sets the flag from `group_hidden`. A missing column (older files) or blank cells keep each group's stored flag; a new group is shown. Before PR-2133 every import reset all groups to shown.
- Errors (nothing is saved, as for any attribute row error): `line N: invalid group_hidden "…" (use true or false)`; `group "x": conflicting group_hidden values (true, false)` when rows of one group disagree.
- `group_label` still defaults to the group code when the column or cell is empty (unchanged; keep the column in the file to keep labels).
- **Options cell (PR-1948c):** options are separated by `|`; each is its value, optionally `::` and the default label, then `::lang=label` per store language: `vinyl|books, magazines::Books and magazines::pl=Książki i czasopisma`. A `\` makes the next character plain (`\|`, `\:`, `\\`), so a value may hold `|` or `::`. A cell without `|`, `::` or `\` is the old format (values separated by commas); a single value with a comma is exported with a trailing `|` (`books, magazines|`). An option written with `::` takes its labels from the file (`film::` clears them); a bare value keeps the labels it has in the shop.
- Options errors skip the row and fail the import, so nothing is saved: `line N: options: option value "a" is used twice`, `… has a label for "fr", which no store offers` (a label the option already had for a language a store has since dropped is kept), `… "pl" is not language=label`, `… an option has labels but no value`, `… has two labels for "pl"`, and the 200-character limits. If the stores cannot be read, the import stops with `attribute import: store languages: …`.
- **Select options in `catalog.attributes`:** stored as `{"value", "label", "labels"}` objects since PR-1948; older plain-string lists are read as value = label and rewritten on the next save. A save with a new label for a language no store offers is refused (422); a label the option already had for a language a store has since dropped is kept (PR-1948b). The admin editor reads its language columns from `GET /api/v1/admin/attribute-languages` (`categories.read`); if that fails it shows only the default label and keeps the language labels.

## Liveness vs readiness

| Probe | Endpoint | Use |
| --- | --- | --- |
| Liveness | `GET`/`HEAD` `/healthz` | Process up (static 200, `Cache-Control: no-store`). Docker image `HEALTHCHECK` stays here. Served **outside** store/auth middleware. |
| Readiness | `GET`/`HEAD` `/readyz` | DB `PingContext` within ~2s → 200; else **503**. Dedicated per-IP probe rate limit (defaults match HTTP rate limit). Point load balancers / k8s readiness here. Prefer network policy so probes are not internet-public. |

If `/readyz` returns 503 while `/healthz` is 200, the API process is up but cannot reach Postgres (or the ping timed out).

## Metrics (Prometheus)

- **Disabled by default** (`metrics.enabled: false`). No `/metrics` listener starts at all — enabling nothing costs nothing.
- When enabled, `/metrics` is served on a **dedicated listener** (`metrics.listen`, default `127.0.0.1:9090`) — not on the main app port. It is never merged into the public API surface or its middleware stack (no rate limit, no auth, no CORS).
- **This endpoint has no built-in authentication.** The loopback-only default is the safety net: only change `metrics.listen` to a non-loopback address if the scrape path stays on a private network a scraper (e.g. Prometheus) can reach but the public internet cannot (Docker/Kubernetes internal network, VPN, or a reverse-proxy scrape rule with its own auth). Never bind it to a public interface directly.
- Both `serve`/`dev` and standalone `worker` processes expose `/metrics` when enabled — each process only reports the metrics it can observe (the worker process has no HTTP requests to report; the API process still reports job failures for jobs enqueued from HTTP paths).
- **Colocated serve + worker:** both would otherwise default to `127.0.0.1:9090`. The worker process automatically shifts to `127.0.0.1:9091` when it detects `metrics.listen` is still the unmodified default, so the common case needs no manual configuration. Set `metrics.listen` explicitly on both processes (via `SHOPANDA_METRICS_LISTEN`) if you want different addresses/ports than that. Bind failures fail **startup** (not a silent async log).
- The metrics `http.Server` sets the same `ReadTimeout`/`WriteTimeout`/`IdleTimeout` as the main server (10s/30s/60s) plus a 5s `ReadHeaderTimeout`, since this listener has no auth of its own.
- **Production bind policy:** startup rejects `metrics.listen` on all interfaces (`0.0.0.0`, `::`) and on non-loopback addresses unless `SHOPANDA_DEV_MODE` **or** `SHOPANDA_METRICS_ALLOW_INSECURE_BIND` is truthy. The two are independent on purpose — enabling external Prometheus scraping should not also weaken the DB password/SSL checks that `SHOPANDA_DEV_MODE` gates. Default loopback + local scraper is the supported production path.
- The `method` label on `shopanda_http_requests_total`/`_duration_seconds` is bounded to `GET/HEAD/POST/PUT/PATCH/DELETE/OPTIONS`; anything else (malformed or attacker-supplied) is recorded as `other`.
- Env overrides: `SHOPANDA_METRICS_ENABLED`, `SHOPANDA_METRICS_LISTEN`, `SHOPANDA_METRICS_ALLOW_INSECURE_BIND`.

**Metrics exposed** (all labels are bounded — fixed enums, route templates, or compile-time job types; never raw URLs, IDs, or emails):

| Metric | Type | Labels | Notes |
| --- | --- | --- | --- |
| `shopanda_http_requests_total` | counter | `route`, `method`, `status_class` | `route` is the matched route **template** (e.g. `GET /api/v1/products/{id}`), not the raw path. `status_class` is `2xx`/`3xx`/`4xx`/`5xx`/`other`, not the numeric code. Unmatched requests (404s) use the fixed label `unmatched`. |
| `shopanda_http_request_duration_seconds` | histogram | `route`, `method` | Same bounded route/method labels. |
| `shopanda_checkout_result_total` | counter | `outcome` (`success`/`failed`/`succeeded_event_failed`) | One increment per `checkout.Workflow.Execute` call (panics count as `failed`). `succeeded_event_failed` is every step succeeding but the final `checkout.completed` event publish failing — a downstream/event-bus problem on an otherwise-successful order, not a checkout failure. |
| `shopanda_job_failures_total` | counter | `job_type` | Incremented on handler error or "handler not found"; not incremented on success. |
| `shopanda_webhook_deliveries_total` | counter | `outcome` (`success`/`failed`) | Skipped deliveries (inactive/unsubscribed endpoint, malformed job payload) are not counted — they were never attempted. |
| `shopanda_ratelimit_backend_errors_total` | counter | `limiter` (`default` or `route:<path_prefix>`), `reason` (`error`, `circuit_open`, or `pool_timeout`) | Incremented on a Redis limiter error, a pool wait timeout, and on each request while the circuit is open (`reason=circuit_open`). One factory-wide outage is spread across limiter names — **sum over `limiter`**. Not incremented on a normal 429 or on a client disconnect. |
| `shopanda_fpc_requests_total` | counter | `route`, `outcome` (`hit`/`miss`/`bypass`) | `route` is an FPC allowlist template (e.g. `/products/{slug}`), never a raw path. Counted only for requests that enter the FPC wrapper. Terminal disposition only — backend Get failures use `shopanda_fpc_backend_get_errors_total`, not an outcome label. |
| `shopanda_fpc_render_duration_seconds` | histogram | `route` | Miss-path render time (what a hit avoids). |
| `shopanda_fpc_purge_total` | counter | `trigger` (`tag_invalidation`/`manual_url`/`unknown`) | **Keys deleted**, not soft-TTL observations. Soft expiry deletes the key and surfaces as a miss. Scrape serve **and** worker — tag invalidation often runs on the worker bus. |
| `shopanda_fpc_backend_get_errors_total` | counter | _(none)_ | FPC requests that observed a cache backend Get failure (at most one increment per request). Prefer this over the process-local admin `backend_get_errors` for historical/cluster rates. |

**Example Grafana/PromQL queries** (no dashboards ship — build your own from these):

```promql
# Error rate by route (RED: errors)
sum(rate(shopanda_http_requests_total{status_class="5xx"}[5m])) by (route)
  / sum(rate(shopanda_http_requests_total[5m])) by (route)

# p95 latency by route (RED: duration)
histogram_quantile(0.95, sum(rate(shopanda_http_request_duration_seconds_bucket[5m])) by (le, route))

# Checkout failure rate
sum(rate(shopanda_checkout_result_total{outcome="failed"}[5m]))
  / sum(rate(shopanda_checkout_result_total[5m]))

# Job failures by type
sum(rate(shopanda_job_failures_total[15m])) by (job_type)

# FPC hit rate by route template (exclude bypass from denominator)
sum(rate(shopanda_fpc_requests_total{outcome="hit"}[5m])) by (route)
  / sum(rate(shopanda_fpc_requests_total{outcome=~"hit|miss"}[5m])) by (route)

# FPC miss render p95
histogram_quantile(0.95, sum(rate(shopanda_fpc_render_duration_seconds_bucket[5m])) by (le, route))

# FPC keys deleted by trigger (sum across serve+worker scrapes)
sum(rate(shopanda_fpc_purge_total[15m])) by (trigger)

# FPC backend Get failures (sum across serve scrapes)
sum(rate(shopanda_fpc_backend_get_errors_total[5m]))
```

**Historical note:** the OpenTelemetry tracing gap noted here through PR-1023 is closed by PR-1024 — see the next section.

## Tracing (OpenTelemetry)

- **Disabled by default** (`tracing.enabled: false`). No exporter, no background export goroutine, no cost — the same "enabling nothing costs nothing" posture as metrics.
- When enabled, spans export via **OTLP/HTTP** to `tracing.endpoint` (host:port, no scheme — e.g. `localhost:4318`, not `http://localhost:4318`; a scheme prefix is rejected at startup, not left to fail at first export).
- **Two spans per checkout, one per HTTP request:** every HTTP request gets a span named `HTTP {method}` with `http.route` (the matched template, e.g. `/products/{id}` — never the raw URL) and `http.response.status_code` attributes. Every `checkout.Workflow.Execute` call gets a root span `checkout.execute` plus one child span per step (`checkout.step.<name>`), each with its own error status on failure.
- **No raw URLs or path segments in span attributes** — same reasoning as the metrics label policy above, applied to what leaves the process via OTLP instead of via `/metrics`. A customer ID, order ID, or reset token embedded in a path never gets exported.
- **`tracing.insecure: true` (cleartext OTLP export) is validated, not just discouraged in a comment.** Startup rejects it unless `SHOPANDA_DEV_MODE` is truthy or the endpoint resolves to a loopback host — same posture as `database.sslmode=disable`. Use TLS (the default) against anything that isn't a same-host/local collector.
- **Sampling:** `tracing.sample_ratio` (0.0–1.0) defaults to `1.0` (sample everything) when left unset. Setting it to `0` is a deliberate "instrument the code, export nothing" state, not the same as leaving it unset — both survive distinctly through config loading. Values above `1` are clamped down to `1` (typo defense — `150` is far more likely to mean "150%, i.e. everything" than a real attempt to oversample); negative values are rejected at startup.
- **Headers** (`tracing.headers`, a map) are sent with every OTLP export request — use this for a collector API key (Grafana Cloud, Honeycomb, etc. commonly require one). Redacted (`***`) wherever config values are surfaced through `Get()`/`GetOrDefault()`.
- Both `serve` and standalone `worker` processes call the same `tracing.Setup`, tagged with a distinct `service.name` resource attribute (`shopanda-api` / `shopanda-worker`) so a collector can tell them apart. The worker process doesn't currently instrument any job handler — `Setup` is wired for parity and future use, not because job spans exist yet.
- Env overrides: `SHOPANDA_TRACING_ENABLED`, `SHOPANDA_TRACING_ENDPOINT`, `SHOPANDA_TRACING_INSECURE`, `SHOPANDA_TRACING_SAMPLE_RATIO`. No env mapping for `headers` (a map) — set it in YAML.
- **Local collector (Jaeger):**
  ```bash
  docker run -d --name jaeger -p 16686:16686 -p 4318:4318 jaegertracing/all-in-one:latest
  ```
  Then set `tracing.enabled: true`, `tracing.endpoint: "localhost:4318"`, `tracing.insecure: true` (loopback, so this is allowed without `SHOPANDA_DEV_MODE`) — traces appear at `http://localhost:16686`.
- **Grafana Cloud (or any TLS OTLP/HTTP collector requiring an API key):** `tracing.endpoint: "otlp-gateway-<region>.grafana.net:443"`, `tracing.insecure: false` (the default), `tracing.headers: {Authorization: "Basic <base64 instance-id:api-key>"}`. Consult your collector's OTLP/HTTP ingest docs for the exact header format — this varies by vendor.
- **Known limitation:** DB query spans are not implemented (see PR-1024's "Scope decisions" — no shared `*sql.DB` access wrapper exists yet to hang them on) and no job/worker-level span exists yet.

## Container releases (GHCR)

Version tags (`v*`) publish `ghcr.io/<owner>/${SHOPANDA_IMAGE_NAME:-shopanda}`. Product forks must set repository variable `SHOPANDA_IMAGE_NAME` to their slug. **Pin deploys** to `sha-<full40gitsha>` or `@sha256:…` digest — not the version tag alias. See [DEPLOYMENT.md](docs/guides/DEPLOYMENT.md#pull-from-ghcr-releases) and [PRODUCT_SITES.md](docs/guides/PRODUCT_SITES.md).

The `sha-<commit>` tag is never overwritten: the Release workflow refuses to re-push it if it already exists in GHCR (rebuilding the same commit can still yield different image content, since Alpine packages are installed unpinned at build time). A release re-run for an already-released commit fails fast in the "Guard — sha tag must stay immutable" step — this is expected; cut a new commit/tag if you need to publish a fix.

## Supply chain

- Dependabot: weekly PRs for Go modules, Actions, and Docker digests (`.github/dependabot.yml`).
- `CI / govuln`: pinned fail-closed `govulncheck`; exceptions only via [`GOVULN_BASELINE.md`](docs/GOVULN_BASELINE.md). Details in [DEVELOPER.md](docs/guides/DEVELOPER.md#supply-chain-dependabot--govulncheck).

## Outbound webhooks (SSRF)

- Endpoint URLs must be **https**. Loopback, RFC1918, link-local (including cloud metadata `169.254.169.254`), IPv6 ULA, IANA special-purpose IPv4 (CGNAT, TEST-NET, benchmarking `198.18/15`, reserved `240/4`, …), and well-known NAT64 (`64:ff9b::/96`) destinations are rejected at create/update (literal IPs) and again at delivery (DNS resolution). Non-canonical IP hosts (`127.1`, decimal/hex forms) are rejected at create/update.
- Delivery dials only addresses that pass the allow check after resolve; if **any** A/AAAA record is disallowed, delivery fails (DNS-rebinding safe). Redirects remain disabled. `HTTP_PROXY` / `HTTPS_PROXY` are **not** honored for webhook delivery (would bypass destination IP checks).
- Admin API returns validation errors for blocked URLs; failed deliveries surface `ssrf: …` / `webhook post: …` in job errors and worker logs.

## HTTP body limits and security headers

- Default request body cap is **1 MiB** (`http.max_body_bytes` / `SHOPANDA_HTTP_MAX_BODY_BYTES`). Oversized JSON/API bodies return **413** with `error.code=payload_too_large`.
- Admin media uploads (`POST /api/v1/admin/media`, `.../upload`): a file may be **10 MiB** by default (`http.media_max_body_bytes`), a PDF **20 MiB** (`http.media_pdf_max_bytes`, PR-1962c). The upload routes accept a body of the larger of the two plus 64 KiB for the form framing; a file over its own limit is refused with 422 and the limit in the message. The media caps are independent of the JSON default (raising `max_body_bytes` does not raise media).
- Every response sets `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: strict-origin-when-cross-origin`. HSTS is added only on TLS or trusted-proxy HTTPS.

## No shipping methods at checkout

Check the delivery country against active shipping zones and any method-specific country restrictions. Check that the provider is registered and the effective global or store setting enables it. For store-specific order limits, compare the discounted item subtotal in the store currency against both bounds. The rates API defers the total check because it does not receive a subtotal. It rejects a currency different from the current store currency. Stored rate overrides apply only in their store currency. Inspect `checkout_method.quote_failed` for methods that could not quote. `checkout_method.global_money_ignored` identifies global shipping settings with amounts that need a store-specific override. A settings or zone lookup failure returns a server error, and an invalid stored order limit is logged as `checkout_method.invalid_order_limits`.

## Checkout cancel and timeouts

Checkout uses the HTTP request context. Client disconnects and the server **WriteTimeout** (30s, not configurable — see [DEPLOYMENT.md](docs/guides/DEPLOYMENT.md#http-boundary)) cancel in-flight catalog, pricing, reserve, and PSP **initiate** calls. Logs: `checkout.step.failed` with a context cancel/deadline error.

Compensating work is **detached** (~30s bound) so cancel does not skip it:

| Already committed | Still runs after cancel |
| --- | --- |
| Inventory reserved for earlier cart lines | `Release` those reservations |
| Store credit redeemed, then order save/apply failed | Re-`Issue` the credit |
| PSP already accepted/captured | Persist payment status (avoids a retry minting a new payment ID / double charge) |
| Order saved | Copy cart-item extension snapshots onto the order |

If a shopper closes the tab after the PSP succeeds, you may still see a completed payment and a pending/paid order; do not treat a 499/504 at the proxy as “no charge.” Inventory leftover after a failed checkout stops counting against availability immediately (stock queries filter `expires_at > now()` at read time) even if a detached release itself failed — but the reservation row itself only actually flips to `released` status via a scheduled job (`inventory.reservation_expiry`, every 15 minutes, matching the reservation TTL) that sweeps everything expired as of the sweep time. Between expiry and the next sweep, the row still reads `active` even though it no longer reserves anything — don't treat `active` status alone as proof a reservation is still live; check `expires_at` too. On a deployment upgrading from before this job existed, the sweep also picks up the entire historical backlog of already-expired rows (the query has no "only new" filter), not just newly-expired ones. It processes in bounded batches (500 rows/transaction, `FOR UPDATE SKIP LOCKED`) so a large backlog never holds locks on `stock`/`reservations` rows for more than one batch's duration — concurrent checkout `Reserve` calls on the same variants are not blocked for the sweep's full length. Each invocation is itself capped at 10 minutes; if a backlog is large enough that one tick doesn't finish, it logs `more_remaining: true` and picks up where it left off on the next scheduled tick 15 minutes later — expect several ticks, not one long one, to fully drain a very large backlog.

### Reservation lifecycle

Stock is subtracted when checkout reserves it. What happens next:

| Stage | Hold | Ends when |
| --- | --- | --- |
| Checkout, before the order is saved | 15 min, `order_id` empty | Checkout fails (released at once) or the sweep releases it after 15 min |
| Order saved (`create_order`) | Linked to the order (`reservations.order_id`), expiry moved to **24 h** (payment window) | One of the rows below |
| `order.paid` | `confirmed`; stock stays subtracted | Final |
| `order.failed` (unpaid checkout compensation, `payment.failed`) | `released`; stock added back once, `inventory.stock.updated` published | Final |
| 24 h pass, order not paid | Sweep releases it; stock added back | Final |
| Sweep finds an expired hold whose order is `paid` | Sweep **confirms** it instead (safety net if `order.paid` handling was missed); not counted as released | Final |

- If a hold expired or was released before `create_order` could link it, checkout fails with a conflict ("reserved stock is no longer held") and the order is marked failed.
- An admin cancel does not release stock at once (`order.cancelled` is not published); the hold returns after the 24 h window.
- A card payment that completes after 24 h is not deducted again.
- A payment that succeeds after its order failed (declined card, then a retry) holds the stock again as new `confirmed` reservations, or is refunded when the stock is gone — see "Late payment on a failed order (PR-1920)".
- Logs: `inventory.order_reservations.confirmed` / `inventory.order_reservations.released` with `order_id` and a count.
- Check a hold: `SELECT status, order_id, expires_at FROM reservations WHERE order_id = '<order id>';`

### Setting stock while units are reserved (PR-1950)

`stock.quantity` is the sellable quantity: a hold lowers it, a release adds it back. A number set in the admin inventory screen or by a warehouse stock sync means **units not yet sold** (the shelf count, reserved units included). The store subtracts the units held at that moment (all `active` reservations, expired or not) and stores the rest, never below 0.

- Admin inventory columns: **On hand** = sellable + held (the number to enter), **Reserved** = held, **Available** = sellable. Low stock and "in stock" follow Available.
- Audit `stock.update`: `quantity_before` / `quantity_after` are On hand numbers; `held` is the held units; `quantity_entered` appears when the entered number was below the held units.
- Log `inventory.set_below_held` (warn; `variant_id`, `sku`, `entered`, `held`, `source` = `admin` or `stock_sync`): fewer units were entered than are held, so 0 was stored. The holds stay; when they are released, stock goes up by their units. If the shelf really has fewer units, those orders cannot all ship: check the open orders for that SKU.
- CSV `import:stock`, the demo catalog seed and the plugin catalog-seed port take the same number and subtract held units the same way (PR-1954). They do not log `inventory.set_below_held`. CSV `export:stock` writes On hand (sellable + held), so an export imported back leaves stock unchanged.

### Coupon usage limits (PR-1912)

A coupon use is counted when checkout saves the order, not when the shopper applies the code.

- `create_order` adds one use (`coupons.usage_count + 1`) in the same transaction that saves the order, only while the coupon is active and under its limit (`usage_limit` 0 = unlimited). If not, no order is saved and checkout fails with a conflict ("coupon is no longer available"); store credit and reserved stock are given back. Concurrent checkouts cannot pass the limit.
- The order stores the code in `orders.coupon_code`.
- `order.failed` (unpaid checkout compensation, `payment.failed`) gives the use back once; `orders.coupon_released_at` records it, so a repeated `order.failed` changes nothing. Log: `checkout.coupon_use.released` with `order_id`.
- An admin cancel does not give the use back (`order.cancelled` is not published). Editing a coupon in admin never changes `usage_count`.
- Check: `SELECT code, usage_limit, usage_count, active FROM coupons WHERE code = 'SAVE10';` and `SELECT id, status, coupon_code, coupon_released_at FROM orders WHERE coupon_code = 'SAVE10';`

### Late payment on a failed order (PR-1920)

A declined card fails the payment and the order (stock released, store credit restored, coupon use given back). If the shopper retries on the same PaymentIntent and it succeeds, the success webhook (Stripe `payment_intent.succeeded` or the generic payment webhook) now does one of these:

| Situation | Result | Webhook `status` |
| --- | --- | --- |
| Stock and store credit still available | Order revived: one transaction moves the payment to `completed`, the order back to `pending`, holds the stock again (`confirmed` reservations linked to the order), takes the store credit again (ledger key `checkout:late-payment:<payment id>`) and counts the coupon use again; then the order becomes `paid` and `order.paid` is published | `revived` |
| Coupon used up meanwhile | Still revived (the shopper paid the discounted price); warn log `checkout.late_payment.coupon_exhausted` | `revived` |
| Too little stock or store credit, or the order has ticket/unit assignment lines | Nothing is taken back; the full payment is refunded through the provider, payment `refunded`, `payment.refunded` published, order stays `failed` | `refunded` |
| Provider has no refund API (e.g. manual) | Order stays `failed`, payment `completed`; refund by hand | `refund_unavailable` |
| Repeated or concurrent success | Revived or refunded once | `already_processed` |

- **Log to watch (error level):** `checkout.late_payment.refunded` with `order_id`, `payment_id`, `reason` and `refund_ref`. Also `checkout.late_payment.refund_failed` (provider error; the webhook answers 500 so the provider retries, and the retry refunds) and `checkout.late_payment.refund_unavailable` (refund by hand). A revive logs `checkout.late_payment.revived` (info).
- A refund first marks the payment `completed` (claim), so a retry or a parallel webhook never revives it. A `completed` payment whose order is `failed` is refunded on the next success webhook.
- A database error during the revive answers 500 and changes nothing; the provider retry tries again.
- If the success arrives before the decline compensation ran, the revive writes the compensation's restore entry (`checkout:payment-failed:<order id>`) itself, so the late compensation does not give the credit back.
- Stripe refunds use the key `refund:<payment_intent>:<amount>` (full amount, so one per payment) until PR-1922 changes it.
- Check: `SELECT status FROM payments WHERE order_id = '<order id>';`, `SELECT status, coupon_code, coupon_released_at FROM orders WHERE id = '<order id>';`, `SELECT status, quantity FROM reservations WHERE order_id = '<order id>';`

### Full refund outside returns (PR-1925)

A full refund from admin (`POST /api/v1/admin/orders/{id}/refund`) or from the Stripe dashboard (`charge.refunded` with the whole amount) marks the payment `refunded` and publishes `payment.refunded`. The handler (async) then, in one transaction:

- revokes every download grant of the order (`expires_at = now`, event `download.grant.revoked`, reason `payment_refunded`);
- voids every voucher that can still be used (event `voucher.voided`, reason `payment_refunded`); a partly used code keeps its `redeemed_count`;
- leaves fully redeemed vouchers as they are.

- **Log to watch (error level):** `refund.full_refund.redeemed_vouchers` with `order_id`, `payment_id`, `redeemed_codes` (used in full, still `redeemed`) and `partly_redeemed_codes` (now void). Staff follow up by hand. A change logs `refund.full_refund.revoked` (info) with counts.
- A partial Stripe refund (`partial_refund_acknowledged`) and return refunds do not change the payment status, so nothing happens. Returns revoke their own lines as before; anything already revoked or void is skipped, so a repeated event changes nothing (the redeemed-voucher line is logged again).
- The order status does not change (there is no refunded order status). The grant and voucher issuers refuse an order whose payment is `refunded`, so a later `order.paid` or a return reject/cancel retry does not issue again.
- A handler error is logged by the bus as `event.async_handler.failed` (`event_name` `payment.refunded`); there is no retry queue, and a re-delivered webhook answers `already_processed` without publishing again. Revoke by hand then (admin download grants / vouchers).
- Check: `SELECT status FROM payments WHERE order_id = '<order id>';`, `SELECT id, expires_at FROM download_grants WHERE order_item_id LIKE '<order id>/%';`, `SELECT code, redeemed_count, max_redemptions, voided_at FROM vouchers WHERE order_id = '<order id>';`

**Store credit on the admin full refund (PR-2104).** When the order used store credit, the admin full refund gives back the store credit used minus what refunded returns of the order already gave back (`store_credit_refund_amount`). Order of work: checks (a guest order with store credit gets 422 `order paid with store credit has no customer…`; nothing is sent) → provider refund (reference `full:<payment id>`) → store credit to the order's customer (key `full-refund:<payment id>`, note `full refund of payment <payment id> (order <order id>)`) → payment `refunded`. The response has `store_credit_amount`.

- **Store credit failed** (log `returns.full_refund.store_credit_failed`; admin sees 500 `card refunded, store credit not given back; retry the refund`): the payment stays `completed`. Press **Issue full refund** again: the provider gets the same reference (replays, within Stripe's 24 h key window) and the store credit is credited once.
- A full refund from the Stripe dashboard (`charge.refunded`) gives no store credit back. Issue it by hand (admin store credit) if the customer is owed it.
- Check: `SELECT amount, note, idempotency_key FROM store_credit_ledger WHERE idempotency_key = 'full-refund:<payment id>';`

### Who can file, read or cancel a return (PR-1933)

Only the signed-in customer who owns the order sees its returnable lines, files a return, lists its returns, and reads or cancels a return (API and account pages). Before PR-1933 a guest order (no customer) passed that check for any signed-in customer.

- **Guest order:** refused like another customer's order (request: 422 `order does not belong to customer`; returnable lines and order returns: 403 `order not found`). The buyer first claims the order into an account (claim email → register; this sets the order's customer), then files the return from that account.
- **Foreign order, any status:** a return request checks the owner before the payment status, so another customer's order gets 422 `order does not belong to customer` whether it is paid or not (PR-1999). Before, an unpaid foreign order answered `returns are only allowed for paid orders`.
- **Return with no customer** (filed on a guest order before PR-1933): account `GET` and cancel answer 403 `return not found`; the account page cancel answers 404. Admin returns (approve, reject, receive, refund) are unchanged and still handle it. Since PR-1996 such a return gets the order's customer when the order is claimed (any claim path), so the buyer then sees it in the account.
- **Buyer who already has an account** (PR-1996): Account → Orders shows "N orders were placed as a guest with your email address" with **Attach them to my account** when unclaimed guest orders carry the account email and that email is verified. The button links all of them at once (vouchers too) and is safe to press twice. Unverified email: no notice; a direct POST redirects with "We could not add your guest orders…" (log `storefront.account.guest_orders_attach_failed`). A guest order under a different email cannot be attached.
- Check: `SELECT id, customer_id FROM orders WHERE id = '<order id>';` and `SELECT id, customer_id, status FROM order_returns WHERE order_id = '<order id>';` (`customer_id = ''` = no customer).

### Return refund failed or retried (PR-1921)

**Refund** on a received return calls the payment provider first and marks the return `refunded` only after the provider accepted the refund.

- **Provider error** (network, 5xx, rejected): the admin call fails (500) and the return stays `received`. Press **Refund** again; the provider is called again.
- **Provider accepted, database write failed:** the server logs `returns.refund.commit_failed_after_provider` (error, with `return_id`, `order_id`, `amount`) and the return stays `received`. Press **Refund** again: the provider gets the same refund reference (the return id; Stripe key `refund:<payment_intent>:<return id>`) and replays the earlier refund instead of paying twice, then the return is marked `refunded`. Stripe keeps idempotency keys for 24 hours: retry within that time, or check the Stripe dashboard before a later retry.
- **Refund larger than the payment** (422 `refund exceeds the amount left on the payment`): the card part of the refund plus the card parts of earlier refunded returns of the order would exceed the captured amount. Nothing is sent. Since PR-1929 store credit on the order no longer causes this: the refund is split between card and store credit (see below).
- **Manual payments** (and stores without Stripe): nothing is sent; the return is marked `refunded` and the money is returned offline. Before PR-1921 a manual payment on a store with Stripe enabled was sent to Stripe and failed.
- Check: `SELECT id, status, refunded_at FROM order_returns WHERE order_id = '<order id>';`

### Shipping charge and VAT (PR-1913)

Orders charge the selected shipping rate (before PR-1913 it was shown but not charged).

- `quote_shipping` (after pricing, before stock is reserved) prices the rate. VAT on shipping uses the order's **main rate**: the VAT rate of the lines with the highest net value; a tie goes to the higher rate. A cart with nothing to ship (virtual/downloadable only) charges no shipping. With tax-inclusive pricing (`tax_mode` inclusive, PR-1913f) the configured cost contains its VAT: `shipping_tax_amount` = cost × rate / (10000 + rate) and `shipping_amount` = cost − that VAT, so the shopper pays the configured cost. Shipping and payment method minimum / maximum order totals then compare goods after discounts with their VAT; with exclusive pricing they compare the net.
- The order stores `shipping_amount` (net) and `shipping_tax_amount`. `tax_amount` already includes the shipping VAT, so OSS exports report one tax total; the OSS taxable base is goods + shipping.
- Charged amount = goods + shipping + tax − store credit. Store credit can cover goods and shipping, not tax.
- The invoice has a "Shipping" line (SKU `SHIPPING`); invoice total = goods + shipping + tax (before store credit). Account pages, admin order view, confirmation email and order JSON show the same numbers.
- An unavailable shipping method now fails checkout before an order exists (`selected shipping method is unavailable`, 422).
- `create_order: shipping not quoted` / `select_shipping: shipping not quoted` in logs means a custom wiring dropped the `quote_shipping` step: the core workflow always has it.
- Orders placed before migration 130 have `shipping_amount = 0` (shipping was not charged).
- Check an order: `SELECT total_amount, shipping_amount, shipping_tax_amount, tax_amount, store_credit_amount FROM orders WHERE id = '<order id>';`

### Product weight for shipping (PR-1992)

Products have **This item has weight** (`products.has_weight`) and a weight in whole grams (`products.weight_grams`, NULL = not entered); a variant may override it (`variants.weight_grams`, NULL = use the product weight).

- Product CSV (PR-2130): `has_weight`, `weight_kg` (product, kg, create-only — a different value on an existing product skips the slug like `status`) and `variant_weight_kg` (each new variant). Blank `has_weight` = default for the type; blank `weight_kg` = no weight; in one slug a blank next to a set value is a conflict. A bad kg value is `line N: weight_kg "…": weight must be …`. These three headers are reserved: an attribute column with one of those names is no longer imported as an attribute.
- Pounds in product CSV (PR-2215): import also takes `weight_lb` and `variant_weight_lb` (comma or dot, up to 3 decimals, rounded half up to whole grams). A row with both the kg and the lb cell of one weight set is `line N: weight_kg "…" and weight_lb "…": set either one, not both`. Rows of one product may mix kg and lb if the grams agree. `export:products` writes the columns of the **shop** `locale.weight_unit` (store-scoped values ignored; default from the default store's country): `weight_lb` / `variant_weight_lb` with up to 3 decimals for lb, else kg. A thousandth of a pound is under half a gram, so an lb export imports back to the same grams. All four weight headers are reserved. Consensus and update errors now read `weight_kg/weight_lb`.
- Migration 144 sets `has_weight = true` on existing products, `false` on virtual and downloadable ones, leaves `weight_grams` empty (the admin shows **Weight missing**), and copies old `variants.weight` (kg, 0 = unset) into `variants.weight_grams`.
- Storefront display (PR-2213): `locale.Formatter.Weight` in the store `locale.weight_unit` (default lb for US, LR, MM, else kg) and format locale: kg with up to 3 decimals; lb with up to 2 decimals, whole oz under 1 lb (1 lb = 453.59237 g, 1 oz = 28.349523125 g, rounded half up). Grams stay the stored value; CSV and API stay kg.
- Admin entry (PR-2214): the product form, variant rows and rate tiers use the **shop** `locale.weight_unit` (store-scoped values are ignored: weights are shared), read from `GET /api/v1/admin/regional` (`products.read`, `shipping.read` or `settings.read`; returns `format`, `time_zone`, `weight_unit`, `first_day_of_week`, defaults from the default store's country). With lb the browser converts the entry to grams (`round(lb × 453.59237)`) and sends kg text with 3 decimals; display is lb with up to 2 decimals. If the endpoint fails, the admin falls back to kg labels and kg entry, which the API takes as is.
- Migration 151 (PR-2145) drops the old `variants.weight` column. A binary from before PR-1992 still reads it and fails once it is gone: upgrade every running binary before migration 151 runs.
- Shipping methods get the cart weight with each quote (`WeightGrams` + `WeightKnown`; `GET /api/v1/shipping/rates` returns `weight_grams` + `weight_unknown` for the caller's own cart). A line whose product ships by weight but has no weight makes the weight unknown; it is never counted as 0.
- Products that still miss a weight: admin **Products** → **Only products missing a weight** (`GET /api/v1/admin/products?weight_missing=true`, PR-2115). Same rule in SQL: `SELECT p.slug FROM products p WHERE p.has_weight AND p.type NOT IN ('virtual','downloadable') AND p.weight_grams IS NULL AND (NOT EXISTS (SELECT 1 FROM variants v WHERE v.product_id = p.id) OR EXISTS (SELECT 1 FROM variants v WHERE v.product_id = p.id AND v.weight_grams IS NULL));` Products without variants are listed too: they cannot be sold yet, but they will need a weight. Any other `weight_missing` value than `true`/`1`/`false`/`0`/empty → 422.

### Countries the shop sells to

Checkout and saved addresses list countries from **active** shipping zones (**Operations → Shipping**). A country that is not on an active zone is refused at checkout (`this shop does not sell to that country`). Migration 137 inserts one zone, `Default`, with `DE`, `FR`, `IT`, `NL`, `ES`, and `US` only when `shipping_zones` is empty. Add `PL` on an active zone to offer Poland. With no active zone, the country menu is empty and checkout cannot continue.

- Migration 152 (PR-2146) drops two legacy shipping fields, so upgrade every running binary before it runs (like migration 151):
  - The zone free-shipping threshold (`shipping_zones.free_shipping_threshold`, `free_shipping_currency`). It was never used at checkout; free shipping is the **Free shipping** method (PR-2010). To note old values first: `SELECT name, free_shipping_threshold, free_shipping_currency FROM shipping_zones WHERE free_shipping_threshold > 0;`
  - The kg bounds of rate tiers (`shipping_rate_tiers.min_weight`, `max_weight`). Tiers use `min_grams` / `max_grams` since PR-2011 (migration 148 copied them).
- The admin zone API no longer returns `free_shipping_threshold` / `free_shipping_currency` and ignores them in a request.

### Discounts on the order, invoice and refunds (PR-1917)

Promotions and coupons now lower what the shopper pays (before PR-1917 the order charged the full price plus VAT on the discounted amount).

- Each order line stores its discount: its catalog discounts plus its share of cart discounts (split by line value). `order_items.unit_price` stays the shelf price; the line net is `unit_price × quantity − discount_amount`.
- `orders.total_amount` is the goods **net** total; `orders.discount_amount` is the sum of the line discounts. Charged amount = net goods + shipping + tax − store credit. Store credit is capped at net goods + shipping. The OSS base is net goods + shipping.
- Invoice lines show unit price, discount and net (PDF column "Discount", "Net"); invoice total = order total before store credit.
- A return refunds the returned share of the line net: net × returned units / line units, rounded half-up, fixed when the return is requested. The return that brings the line to all units returned gets exactly what is left, so all returns of a line refund the line net. Rejected or cancelled returns free their share. Since PR-1926 the return also refunds the line VAT (see below).
- Orders and returns placed before migration 131 have zero discounts and `refund_amount = unit_price × quantity` (what they refunded before).
- Check an order: `SELECT o.total_amount, o.discount_amount, i.variant_id, i.unit_price, i.quantity, i.discount_amount FROM orders o JOIN order_items i ON i.order_id = o.id WHERE o.id = '<order id>';`
- Check return refunds: `SELECT r.id, r.status, i.variant_id, i.quantity, i.refund_amount FROM order_returns r JOIN order_return_items i ON i.return_id = r.id WHERE r.order_id = '<order id>';`

### Tax-inclusive order lines (PR-1913b)

Migration 158 adds `order_items.tax_included` (default false) and `invoice_items.included_tax_amount` (default 0). Every order before it was priced with VAT on top and keeps false / 0. A line with `tax_included = true` was priced with VAT inside its shelf price: its net is `unit_price × quantity − discount_amount − tax_amount`, and the order's `total_amount` is that net, so `total_amount + shipping + fees + tax_amount` is what the shopper paid in both modes. Its invoice line stores the same VAT in `included_tax_amount`, and the PDF says the unit prices include VAT. Checkout prices inclusive when the store's `tax.included` is on (PR-1913g). Check: `SELECT variant_id, quantity, unit_price, discount_amount, tax_amount, tax_included FROM order_items WHERE order_id = '<order id>';`

### VAT and shipping in return refunds (PR-1926)

A return refund now includes the VAT paid on the returned units, and the shipping (with its VAT) when the whole order comes back (decision D9). Before PR-1926 only the line net was refunded.

- Each order line stores its VAT (`order_items.tax_amount`, from the checkout pricing; an exploded bundle's VAT is split over its component lines by net value). A return line stores `refund_tax_amount`: line VAT × returned units / line units, rounded half-up, fixed when the return is requested; the return that brings the line to all units returned gets exactly what is left.
- **Shipping:** the return that makes every order line fully returned (counting returns that still hold units, i.e. not rejected or cancelled) also refunds `shipping_amount` + `shipping_tax_amount` (`order_returns.shipping_refund_amount`, `shipping_tax_refund_amount`). Only one such return per order; if it is rejected or cancelled, the next completing return carries the shipping. A partial return refunds no shipping.
- **Fees** (PR-1927) are never refunded by a return. VAT added on the cart rather than on a line (for example a plugin's VAT on its fee) is not refunded either.
- Refund sent to the provider = Σ (`refund_amount` + `refund_tax_amount`) + shipping refund + shipping VAT refund (`total_amount` in the return JSON).
- **Orders placed before migration 133** have no line VAT. When every line has 0 and the order's goods VAT (`tax_amount − shipping_tax_amount`) is positive, a new return spreads that goods VAT over the lines by line net (largest remainder); stored orders are not changed. If the goods VAT is larger than the goods net it is not spread and the return refunds net only. Returns requested before migration 133 keep `refund_tax_amount = 0` and no shipping refund; the last return of a line then gets all VAT left on that line.
- With store credit on the order the refund is split between card and store credit (PR-1929, below).
- Check: `SELECT r.id, r.status, r.shipping_refund_amount, r.shipping_tax_refund_amount, i.variant_id, i.quantity, i.refund_amount, i.refund_tax_amount FROM order_returns r JOIN order_return_items i ON i.return_id = r.id WHERE r.order_id = '<order id>';` and `SELECT variant_id, quantity, discount_amount, tax_amount FROM order_items WHERE order_id = '<order id>';`

### Return refunds split between card and store credit (PR-1929)

An order paid partly with store credit is refunded the same way (decision D10). Before PR-1929 the whole refund went to the card, so a full return with store credit on the order was refused (422) and the store credit was never given back.

- Split: with G = order grand total (goods net + shipping + fees + tax) and C = store credit used, all refunds of the order so far give back `round_half_up(refunded × C / G)` as store credit; this return gets that minus what earlier returns gave back (never above what is left of C, never above this refund), and the card gets the rest. All returns of an order together return exactly C to store credit and G − C to the card.
- Order of work: split → provider refund of the card part (skipped when 0; reference = return id) → store credit of the store credit part to the order's customer (skipped when 0; idempotency key `return-refund:<return id>`, ledger note `return refund <return id> (order <order id>)`) → return marked `refunded` with the split stored (`order_returns.card_refund_amount`, `store_credit_refund_amount`).
- **Store credit failed** (log `returns.refund.store_credit_failed`, with `provider_sent`): the return stays `received`. Press **Refund** again: the provider gets the same reference (replays) and the store credit is credited once. If another return of the same order was refunded between the failed attempt and the retry, the split can change; the ledger then refuses the key (`idempotency key … already used for …`) and Stripe may refuse the changed amount. Check the ledger and Stripe, then settle by hand.
- **Order paid wholly by store credit** (no payment row): everything goes back as store credit; no provider call.
- **Manual payments:** the card part is settled offline as before; the store credit part is still credited.
- **Guest order with store credit** (should not exist): 422 `order paid with store credit has no customer…`; nothing is sent. Handle by hand.
- 422 `refund exceeds the amount left on the payment` now means a real over-refund of the card part.
- Returns refunded before migration 136 count as all card (the migration sets `card_refund_amount` to their refund total).
- The admin full refund (`POST /admin/orders/{id}/refund`, outside returns) also gives store credit back since PR-2104 (see "Full refund outside returns").
- Check: `SELECT id, status, card_refund_amount, store_credit_refund_amount FROM order_returns WHERE order_id = '<order id>';` and `SELECT amount, note, idempotency_key FROM store_credit_ledger WHERE idempotency_key LIKE 'return-refund:%' AND customer_id = '<customer id>';`

### Plugin pricing fees on the order (PR-1927)

Fees that plugin pricing steps add (`AdjustmentFee`) are now charged (before PR-1927 the cart showed them but the order dropped them).

- The order stores `orders.fee_amount`: the pricing fee total (cart-level and line-level fees together). Charged amount = net goods + shipping + fees + tax − store credit. Store credit is capped at net goods + shipping + fees.
- Core tax does not tax fees. A plugin that adds VAT for its fee adds a tax adjustment, which is part of `tax_amount`. The OSS taxable base stays net goods + shipping (fees not included).
- The invoice has one "Fees" line (SKU `FEES`); invoice total = order total before store credit. Account pages, admin order view, confirmation email and order JSON (`fee_amount`) show the same numbers.
- `create_order: pricing fee total … is negative` in logs: a plugin step added a negative fee; checkout refuses the order. Fix the plugin (use a discount adjustment instead).
- Returns do not refund fees. Orders placed before migration 134 have `fee_amount = 0`.
- Check an order: `SELECT total_amount, shipping_amount, fee_amount, tax_amount, store_credit_amount FROM orders WHERE id = '<order id>';`

Plugin authors: [PLUGIN_COMPOSITION.md](docs/guides/PLUGIN_COMPOSITION.md) (forward `ctx` vs detached compensate/persist).

### Stacked promotions and currency (PR-1914)

- Promotions stack in priority order (lower number first). Each one is computed on what is left of the line (catalog) or the cart (cart promotion) after the earlier ones and is capped at it, so a line or a cart never goes below zero. Two 60% promotions on 10.00 give 6.00 + 2.40 off, not 12.00.
- `min_cart_total` is checked against the cart value after line discounts, before cart promotions.
- A fixed amount and a `min_cart_total` carry a currency and apply only to carts in that currency.
- **After upgrade:** fixed-amount and minimum-cart-total promotions saved before PR-1914 have no currency and **do not apply** until an admin sets one (Marketing → Promotions → edit → Currency). Renaming or deactivating them still works without a currency.
- Find them: `SELECT id, name, type FROM promotions WHERE (actions->>'type' = 'fixed' AND actions->>'currency' IS NULL) OR (conditions->>'type' = 'min_cart_total' AND conditions->>'currency' IS NULL);`

### Calendar boundaries (PR-2212)

- **Dashboard "today"** and the **OSS report** days (`from`/`to`, default quarter) are midnights in the time zone of the admin's selected store, else the shop `locale.time_zone`. `app export:oss` uses the shop zone. Before PR-2212 they were UTC midnights. Orders carry no store, so the counts are shop-wide either way.
- **Promotion start/end:** the admin sends local `2026-07-01T00:00`; the server reads it in the shop time zone and stores UTC. API clients that send RFC 3339 with an offset are unchanged. Responses add `start_at_local`, `end_at_local` and `time_zone`. Promotions saved before PR-2212 from the admin form were entered as UTC: one saved as "00:00" now shows as 01:00 or 02:00 in Warsaw. Check them: `SELECT id, name, start_at, end_at FROM promotions WHERE start_at IS NOT NULL OR end_at IS NOT NULL;`
- **Scheduler:** cron specs are read in **UTC** on every host, whatever `TZ` the process has (`audit.retention` `0 3 * * *` = 03:00 UTC). Before PR-2212 they followed the process time zone; containers are usually UTC, so most installs see no change.

### Shopper dates and format locale (PR-2211)

- Dates on storefront account pages and in emails are taken in the store time zone (`store::<id>::locale.time_zone`, else the shop `locale.time_zone`, default `Europe/Warsaw`). Before PR-2211 they were UTC days.
- `locale.format` (store, then shop) replaces store language + country for money and dates on the storefront, in emails, in cart recovery and on new invoices. Unset = language + country, as before.
- Invoices seal `time_zone` (shop value at issue, migration 155) next to `format_locale`. `''` (issued before PR-2211) renders the UTC date; re-rendered PDFs do not move.
- Invoices also seal `label_language` (migration 157, PR-2237b): the order language, else the store's. The PDF labels ("INVOICE", "Subtotal:", "Qty") come from the language packs in that language; a `locale.format` setting changes only numbers and dates. `''` (issued before PR-2237b) uses the language of `format_locale` (`pl-PL` → Polish), else English. Without a pack for the language the labels stay English. The PDF stored at issue keeps the words it was rendered with; an admin re-download renders again with the current packs.
- Full-page cache: a changed format locale shows on cached product and listing pages after their TTL; there is no purge on save. Account pages are not cached.
- A config error while reading the settings is logged (`locale.settings.resolve` on the storefront, `notification: regional settings lookup failed` in emails) and the store defaults are used. Cart recovery and invoice issue fail instead of guessing: the recovery job errors and runs again; the invoice is not issued with an unsealed date.

### Promotion time zone (PR-2105)

- The date, weekday and time of day conditions of promotion rules use the time zone of the cart's store: `store::<id>::locale.time_zone`, else the shop `locale.time_zone` (admin **Settings → Localization → Regional settings**; default `Europe/Warsaw`). Before PR-2105 they used UTC; from PR-2105 to PR-2210, one shop value `marketing.promotions.time_zone`.
- **PR-2210 upgrade:** migration 154 copies `marketing.promotions.time_zone` to `locale.time_zone`. The old key is kept and still read while `locale.time_zone` is unset, until the end of Phase 22.
- First day of the week (PR-2216): the promotion rules editor orders its weekday boxes by the shop `locale.first_day_of_week` (from `GET /api/v1/admin/regional`; Monday if that read fails). Stored weekday keys stay `mon`…`sun`, saved in that order. Themes get the request store's value as `.Layout.Locale.FirstDayOfWeek`; full-page cached pages pick up a change after their TTL or `POST /api/v1/admin/cache/clear` `{"prefix":"fpc:"}` (no tag purge on regional settings).
- **After upgrade:** a rule written in UTC (for example 23:00 to mean midnight in Poland) now moves by one hour in winter and two in summer. Find rules that use these conditions and check their values: `SELECT id, name FROM promotions WHERE (conditions::text || actions::text) ~ '"type": "(date|weekday|time_of_day)"';`
- The admin refuses an unknown zone name. A bad value written straight into the config table is ignored and the default is used.
- The binary embeds time zone data (`time/tzdata`), so the Alpine image needs no `tzdata` package.
- Plugin condition types get `Cart.Now` in the same zone (same moment as before, different location).

## Async event handler panics

- A panic in an `OnAsync` handler (core or plugin, including a plugin `WithEventJobID` callback) is recovered and logged as `event.async_handler.panicked` (error, with `event_id`, `event_name` and the panic value); the process keeps running and the event's other async handlers still run (PR-1940).
- Whatever that handler was doing is not done: for `RegisterOnEvent` the sync job is **not enqueued** for that event. Fix the plugin, then trigger the sync again (admin or the plugin's own CLI).
- Sync (`On`) handler panics are not caught by the bus; they reach the publisher (HTTP recovery middleware, job worker recovery).

## SQS job queue (PR-1942)

With `queue.driver=sqs`:

- **Visibility heartbeat.** While a job runs, the worker extends its message's visibility to 300 s every 60 s, so a long job is not handed to a second worker. The heartbeat stops when the job completes or fails. A failed extension logs `job_queue.sqs.visibility_extend_failed` (with `job_id`) and is retried on the next beat; several in a row mean the job may become visible again and run twice — check SQS reachability and IAM (`sqs:ChangeMessageVisibility`).
- **Attempts count crashes.** A claim's attempt is the stored attempt count (earlier failures) plus SQS's `ApproximateReceiveCount`. A job that kills the worker (OOM, kill) therefore uses up its tries. When a received job is already past `max_retries`, it is moved to the failed queue without running (dropped if no failed queue is configured) and `job_queue.sqs.attempts_exhausted` is logged.
- **Not-ready jobs.** A job received before its `run_at` is sent again with a delay (at most 900 s) and the received copy is deleted; a second message for a job already running here is sent again with a 60 s delay. Expect more `SendMessage`/`DeleteMessage` calls than before for delayed retries longer than 15 minutes.
- Not verified against a real SQS queue; tested with a fake client only.

## Event bus drain (SIGTERM)

After HTTP connections drain, `serve` stops the embedded scheduler and job worker and **drains async event handlers**, waited **in parallel**. Handler budget is **10 seconds** (`Drain`); `ShutdownBackground` waits **11 seconds** (10s + 1s slack) so `event.bus.drain.timeout` can be logged before the process exits. Event-bus policy is **wait-then-cancel** (not cancel at t=0):

1. Stop starting new `OnAsync` goroutines. In-flight `Publish` still runs **sync** handlers (errors still abort that publish); it does not fail only because the bus is draining.
2. Wait for in-flight `OnAsync` handlers with a **live** context for most of the Drain budget (~9s). Core handlers (order confirmation, webhook enqueue) do a DB lookup + queue insert — they should finish here.
3. Cancel remaining handlers, then wait the last ~1s so they can return. If they still outlive the 10s Drain budget, log `event.bus.drain.timeout` (and `background.shutdown.timeout` if scheduler/worker also overran). The process then exits; remaining handlers are abandoned.

The grace/cancel split is **hardcoded**, not configurable: remainder is `min(DrainTimeout/5, 1s)` (so 10s → 9s grace + 1s after cancel). Plugin authors who need a longer live-context window must keep `OnAsync` bodies short or enqueue a job; there is no env/config override.

`OnAsync` does **not** use the HTTP request context — a shopper abort does not cancel webhooks/notifications already dispatched. Plugin handlers should use the received `ctx` for DB/HTTP/queue calls so a straggler after grace does not block exit.

**Limitation:** there is no outbox/retry. Work that is still in the handler when grace ends is cancelled and not retried (same as a crash). Keep `OnAsync` bodies short (enqueue a job, don’t call the PSP inline). Ignoring `ctx` after cancel can still delay or drop the last second of shutdown.

### Customer cannot download a digital product

**Symptom:** `POST /api/v1/account/downloads/{grantID}` returns 401 / 403 / 404 / 422 / 409 / 500, or the customer says the link “does nothing.” (Delivery is **POST**, not GET — prefetch must not burn slots.)

**Check:**
```bash
# Grant row (must exist; customer_id must match the logged-in customer)
psql "$DATABASE_URL" -c "select id, customer_id, expires_at, download_limit, download_count, asset_id from download_grants where id = '<grant-id>';"

# Live vs expired: expires_at <= now() means revoked or timed out (PR-1075 revoke sets expires_at = now)
# Exhausted: download_count >= download_limit → 422 validation ("download limit reached")
# Wrong / empty customer_id → 403 (guest grants until account-link rebind)
# Asset path: prefer private/downloads/… for grant targets (upload with private_download=1)
psql "$DATABASE_URL" -c "select id, path, filename from assets where id = '<asset-id>';"
```

**Fix:**
| HTTP | Cause | Operator action |
| --- | --- | --- |
| 401 | Not signed in | Customer must authenticate |
| 403 | Grant owned by another customer, or guest `customer_id` empty | Confirm account; guest rebind is a follow-up (PR-1075) — do not invent a re-issue without paid/link context |
| 404 | Unknown grant id, missing asset row, or missing blob (Head/Read miss) | Confirm grant + `assets` + object in storage; missing blob does **not** increment `download_count` |
| 422 | Expired or download limit reached | Support: open the order or customer detail → Download grants → **Re-issue** (or `POST /api/v1/admin/download-grants/{id}/reissue` with `expiry_days`/`expires_at` + `reason`; defaults to reset count). Requires `downloads.write`. Do not rely on paid redelivery — it will not resurrect a revoked grant |
| 409 | Concurrent atomic claim race | Customer retries once |
| 500 | Presign / storage failure | Check API logs for `download delivery … failed`; do not hand out permanent `/media/...` URLs |

Delivery never returns a permanent public media URL (local streams; S3 uses a short-lived signed redirect with `private, no-store`, Location host-restricted to AWS path/virtual-hosted or MinIO endpoint — not CDN BaseURL alone). New Attach rejects non-`private/downloads/` assets; legacy `uploads/` joins remain deliverable until re-uploaded privately. **Residual risk:** keep `private/downloads/` off public `/media` aliases. See [DEVELOPER.md — Storefront download delivery](docs/guides/DEVELOPER.md#storefront-download-delivery-pr-1077).

## Common references

- [EU compliance fields](docs/guides/COMPLIANCE_EU.md) — Omnibus, WEEE, EPR, GPSR
- Omnibus reads catalog `price_history` for the SKU on the page. Exploding a kit onto order lines does not change that, and checkout does not `Record`. History starts at the next CSV import or admin price PUT. Older admin edits are not backfilled.

| Surface | History used |
| --- | --- |
| Fixed kit PDP/PLP | Parent variant's `price_history` |
| Dynamic kit PDP/PLP | No block (the headline sum is not one SKU's prior-30-day price) |
| Leaf / component PDP/PLP | That variant's `price_history` |
| Admin price PUT and CSV price import | Append a snapshot for the variant just written. PUT fails closed if the history repo is unwired. |
- [Runtime modes](docs/guides/RUNTIME_MODES.md) — `serve`, `worker`, `scheduler`, `app dev`
- [Commercial B2B module](docs/COMMERCIAL.md) — license-gated `plugins/b2b`
