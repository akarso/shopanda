# Phase 19 — Correctness audit findings (2026-12)

Adversarial audit of seven risk areas: checkout and orders, payments and refunds, cart/pricing/tax/promotions, inventory and returns, jobs/events/scheduler, auth/RBAC, plugin SDK and extensions.

- Line references are against `dev` at `505e600b`.
- **Verified** means the finding was re-checked against the code by a second reader, or a reproduction test was run and failed. **Traced** means one reader followed every hop but no second check was made.
- Each finding maps to one PR in [`ROADMAP.md`](ROADMAP.md).
- Not covered: CMS, themes, import/export, media, most of the admin UI. Admin-shell layout notes from the same review belong to Phase 16.

## Summary

| ID | Severity | Finding | PR |
| --- | --- | --- | --- |
| F01 | critical | A paid order stays `pending` | PR-1902 |
| F02 | critical | Cart stays `active` after checkout; resubmit makes a second order | PR-1903 |
| F03 | critical | Reservations are never confirmed; the expiry sweep puts sold stock back | PR-1904 |
| F04 | critical | Promotion and coupon discounts never reach the order or the charge | PR-1910, PR-1917 |
| F05 | high | Checkout pricing drops the cart coupon code | PR-1911 |
| F06 | high | Coupon `usage_limit` is never enforced | PR-1912 |
| F07 | high | Shipping cost is shown but not charged | PR-1913 |
| F08 | high | Stripe: declined attempt then a successful retry is ignored | PR-1920 |
| F09 | high | Return is marked refunded before the provider refund | PR-1921 |
| F10 | high | Stripe refund idempotency key collides for equal amounts | PR-1922 |
| F11 | high | Concurrent return requests can return more than ordered | PR-1923 |
| F12 | high | A demoted admin keeps the old role until the token expires | PR-1930 |
| F13 | high | Enrolled admin MFA is skipped when the policy flag is off | PR-1931 |
| F14 | high | MFA login attempt guard is an unsynchronized map | PR-1932 |
| F15 | high | A panic in a plugin `WithEventJobID` callback kills the API process | PR-1940 |
| F16 | high | Kafka driver strands, and can lose, delayed retries | PR-1941 |
| F17 | medium | Any signed-in customer can file or cancel returns on a guest order | PR-1933 |
| F18 | medium | Full-row customer update can undo password change, revoke, disable, demotion | PR-1934 |
| F19 | medium | `DELETE /admin/customers/{id}` deletes admins, including the last one | PR-1935 |
| F20 | medium | Role permissions and extension field registry change only in one process | PR-1936, PR-1937 |
| F21 | medium | Stacked promotions can exceed the line/cart total | PR-1914 |
| F22 | medium | Absolute stock set while reservations are held inflates stock on release | PR-1950 |
| F23 | medium | SQS: no visibility extension; attempts not persisted on redelivery | PR-1942 |
| F24 | medium | RabbitMQ: one channel, no reconnect | PR-1943 |
| F25 | medium | Guest-cart merge overwrites an ExclusiveString and merges two designs | PR-1952 |
| F26 | medium | Payment webhook with no configured secret skips verification | PR-1924 |
| F27 | medium | Full refund outside returns leaves download grants and vouchers active | PR-1925 |
| F28 | low | Exclusive VAT truncated per line, always under-collected | PR-1915 |
| F29 | low | Search `in_stock` and admin "Available" subtract reservations twice | PR-1951 |
| F30 | low | Cron ticks on the minute boundary; a clock step double-fires or skips | PR-1944 |
| F31 | low | Attempt counter reuse after `Retry`/`ReplaceFailed` | PR-1945 |
| F32 | low | Plugin `DiscardEmptyGuestCart` deletes a pre-existing empty cart | PR-1953 |
| F33 | low | Coupon-bound cart promotions unreachable; coupon lookup case-sensitive | PR-1916 |
| F34 | low | Two test packages do not compile, so their tests never run | PR-1901 |
| F35 | high | Return refunds leave out VAT; shipping is never refunded on a full return | PR-1926 |
| F36 | medium | Plugin pricing fees never reach the order or the charge | PR-1927 |
| F37 | critical | The database refuses Stripe payments (and non-flat-rate shipments) | PR-1928 |
| F38 | high | A return on an order paid partly with store credit cannot be refunded; store credit is never given back | PR-1929 |
| F39 | medium | With admin MFA required, an admin without TOTP cannot log in at all | deferred |
| F40 | medium | Kafka and RabbitMQ: attempt count lost when a worker dies mid-job | deferred |

## Critical

### F01 — A paid order stays `pending` (verified)

- **Where:** `internal/application/checkout/initiate_payment_step.go:205`, `internal/interfaces/http/payment_webhook.go:198` (also used by the Stripe handler) only call `orderapp.PublishPaid`. No `order.paid` subscriber changes the order. `Order.MarkPaid` (`internal/domain/order/order.go:212`, confirmed → paid only) is reached only through `StatusService.ApplyStatus` (admin and integration).
- **Path:** sync payment (manualpay, $0) or `payment_intent.succeeded` → payment `completed` → `order.paid` published → order row still `pending`.
- **Consequence:** invoice generation fails ("order must be paid", `internal/application/invoice/service.go:144`); returns are refused (`internal/application/returns/service.go:392`); the OSS VAT report (`order_repo.go:419`, `status='paid'`) omits every checkout order; a paid order can still be failed by `FailIfPending`.
- **Why tests miss it:** invoice and returns tests build orders with a `paidOrder()` fixture; payment tests assert only the event.
- **Test:** manualpay checkout through the workflow with a stateful order repo → `FindByID(id).Status() == paid`.

### F02 — Cart stays `active` after checkout (verified)

- **Where:** `internal/application/checkout/service.go:78` checks `IsActive`; nothing calls `Cart.Checkout()` (`internal/domain/cart/cart.go:85`) in production code.
- **Path:** `StartCheckout` → workflow succeeds → cart untouched. A double click, F5 on the confirm POST, an API client retry, or two parallel requests run the whole workflow again.
- **Consequence:** duplicate orders and charges, a second reservation and a second store-credit redeem; the shopper still sees the full cart after paying.
- **Why tests miss it:** `mockCartRepo.Save` is a no-op; `TestService_StartCheckout_InactiveCart` sets `checked_out` by hand.
- **Test:** stateful cart repo, two `StartCheckout` calls → exactly one order, cart `checked_out`.

### F03 — Reservations are never confirmed (verified)

- **Where:** `ReserveInventoryStep` reserves with a 15-minute TTL (`internal/application/checkout/reserve_inventory_step.go:175`); `ReservationRepo.Confirm` (`internal/infrastructure/postgres/reservation_repo.go:148`) has no production caller; the `*/15` sweep (`internal/platform/runtime/reservation_expiry.go`) releases every `active` reservation past `expires_at` and adds the quantity back (`reservation_repo.go:322-371`).
- **Path:** reserve (stock −N) → order created and paid → reservation still `active` → sweep → stock +N.
- **Consequence:** sold units return to stock 15–30 minutes after every sale; the store oversells without bound; a later return restocks the same unit a second time.
- **Why tests miss it:** checkout mocks implement `Confirm` as a no-op; no test runs checkout and then the sweep.
- **Test (Postgres):** stock 5 → checkout qty 2 → `ReleaseExpiredBefore(now + 16m)` → stock 3.

### F04 — Discounts never reach the order or the charge (verified)

- **Where:** order lines are built from `pi.UnitPrice` only (`internal/application/checkout/create_order_step.go:691`); `Order.TotalAmount` is Σ unit×qty (`internal/domain/order/order.go:94`); `PayableAmount` = total + tax − credit (`order.go:143`). `DiscountsTotal`/`GrandTotal` are read only inside `internal/domain/pricing` and the plugin view.
- **Path:** promotion step adds a discount adjustment → `FinalizeStep` computes `GrandTotal` → `CreateOrderStep` ignores adjustments → `InitiatePaymentStep` charges the undiscounted amount. Plugin pricing fees are dropped the same way.
- **Consequence:** every promotion is a no-op at payment; the shopper pays full price.
- **Why tests miss it:** checkout tests build pricing contexts without adjustments.
- **Test:** pipeline with a 500 discount on a 2×1000 cart → `Order.PayableAmount() == pctx.GrandTotal` (today 2000 vs 1500).
- **Note:** tax is computed on gross line totals (`internal/application/tax/rate_table_calculator.go:110`); once discounts apply, the tax base must be the net amount. With `tax_mode=inclusive` (plugin only) included VAT would also be added on top.

## High

### F05 — Checkout pricing drops the coupon code (verified)
- **Where:** `internal/application/checkout/recalculate_pricing_step.go:52` forwards only `tax_country`, `tax_mode`, `tax_classes`, `store_id`; the cart path sets `coupon_code` (`internal/application/cart/service.go:1413`).
- **Consequence:** coupon-bound promotions are skipped at checkout even after F04 is fixed.
- **Test:** cart with `ApplyCoupon("SAVE10")`, probe pricing step → sees `coupon_code=SAVE10`.

### F06 — Coupon usage limit never enforced (verified)
- **Where:** `Coupon.Redeem()` (`internal/domain/promotion/coupon.go:57-76`) has no production caller; `usage_count` is only written by the admin upsert.
- **Consequence:** single-use or limited coupons are unlimited once F04/F05 make them apply.
- **Fix shape:** atomic `UPDATE … SET usage_count = usage_count + 1 WHERE usage_count < usage_limit` at order commit, released when the order fails.

### F07 — Shipping cost is not charged (verified)
- **Where:** `internal/application/checkout/select_shipping_step.go:72-90` stores `rate.Cost` only on the shipment; the order has no shipping amount; payment uses `PayableAmount`.
- **Consequence:** shipping revenue is lost on every physical order; the payment page shows a total the charge does not match.

### F08 — Stripe failed → succeeded is ignored (verified, repro fails)
- **Where:** `internal/interfaces/http/stripe_webhook.go:144-158` returns `already_processed` for any non-pending payment; `Payment.Complete` works only from `pending`.
- **Path:** card declined → `payment_intent.payment_failed` → payment and order failed, store credit restored → shopper retries on the same PaymentIntent → `payment_intent.succeeded` ignored.
- **Consequence:** money captured, order `failed`, nothing fulfilled, store credit given back.

### F09 — Return refunded before the provider call (verified, repro fails)
- **Where:** `internal/application/returns/service.go:669-683` commits `refunded` and then calls `refunder.Refund`; `:649-651` returns early on `refunded`.
- **Consequence:** provider failure (network, 5xx, refund larger than the card capture when store credit paid part, manual payment sent to Stripe) leaves the return `refunded` with no money sent; retry is a no-op.

### F10 — Refund idempotency key collision (verified, repro fails)
- **Where:** `internal/infrastructure/stripepay/provider.go:170` uses `refund:<payment_intent>:<amount>`.
- **Consequence:** two returns of the same value on one order within 24 h: Stripe replays the first refund; the customer is under-refunded while both returns show `refunded`.

### F11 — Concurrent return requests over-return (traced)
- **Where:** `validateReturnQuantities` (`internal/application/returns/service.go:404`) runs outside any lock; `persistNewReturnLocked` (`:885-918`) does not re-check quantities.
- **Consequence:** two returns covering more than was ordered → double restock and double refund.

### F12 — Demoted admin keeps the old role (verified)
- **Where:** `internal/application/auth/token_parser.go:69` takes the role from token claims; `internal/application/adminuser/service.go:131-152` and `customer_repo.go:240` bump the token generation only on disable.
- **Consequence:** demotion has no effect for up to `auth.jwt_ttl` (24 h); the demoted user can create a new admin meanwhile.

### F13 — Enrolled admin MFA skipped when policy is off (traced)
- **Where:** `internal/application/mfa/service.go:104-118` checks only `security.admin_mfa_required` (default false), never enrollment.
- **Consequence:** an admin who enrolled is still logged in with the password alone.

### F14 — MFA attempt guard data race (verified)
- **Where:** `internal/application/mfa/service.go:20-36` — process-wide `map[string]int` without a mutex, read before token verification.
- **Consequence:** concurrent map read/write is a fatal runtime error (process exit); the per-token limit is also reset by every password login; the map grows without bound.

### F15 — Plugin `WithEventJobID` panic kills the process (verified)
- **Where:** `internal/platform/event/bus.go:170-178` async goroutines have no `recover`; `internal/application/integration/sync_runtime.go:105` calls the plugin callback.
- **Consequence:** a callback panicking on an unexpected payload exits every replica handling the event.

### F16 — Kafka delayed retries stranded (verified)
- **Where:** `internal/infrastructure/kafka/job_queue.go:172` returns without committing a fetched message that is not due; kafka-go does not fetch it again until restart/rebalance; a later due message's commit then skips it for good.
- **Consequence:** with `queue.driver=kafka`, failed jobs are not retried and can be lost.

## Medium

- **F17 — Guest order returns have no owner check (verified).** `assertOrderCustomer` (`returns/service.go:853`) passes when `ord.CustomerID == ""`; same pattern in `storefront/return_account.go:53,117`. Any signed-in customer who knows the order id can read its lines, file returns, cancel the buyer's return.
- **F18 — Customer full-row update loses security writes (traced).** `customer_repo.go:113-116` writes `password_hash, token_generation, role, status` from a stale read (`auth.Service.UpdateProfile`, email change flows). A concurrent profile update can restore an old password, token generation, status or role.
- **F19 — Customer delete removes admins (traced).** `customer_admin.go:211-231` → `CustomerRepo.Delete`, gated only by `customers.write`; skips last-admin and self checks.
- **F20 — Per-process role permissions and field registry (traced).** `adminrole/service.go:184` and `extension/field_service.go:104-168` update only in-memory state of the serving process; other replicas and the worker keep the old permissions or visibility until restart.
- **F21 — Stacked promotions exceed totals (traced).** `catalog_promotion_step.go:249` and `cart_promotion_step.go:46-57` cap each promotion separately on the gross amount; `FinalizeStep` does not clamp. Fixed amounts and `min_cart_total` carry no currency.
- **F22 — Absolute stock set with held reservations (traced).** `inventory_admin.go:156-160` and `stock_sync_service.go:323` set `stock.quantity` absolutely while holds are already subtracted; a later release adds them on top. Needs a decision on what `stock.quantity` means (D4).
- **F23 — SQS visibility and attempts (traced).** `sqs/job_queue.go:25,191-209`: 300 s visibility, never extended; redelivery reuses the stored attempt count, so a crashing job never reaches `max_retries`.
- **F24 — RabbitMQ has no reconnect (traced).** `rabbitmq/job_queue.go`: one channel created at start, no `NotifyClose`; after a broker hiccup every enqueue fails until restart.
- **F25 — Guest-cart merge vs ExclusiveString (traced, repro fails).** `cart/service.go:818-827` + `extension/value_service.go:481` (`CopyTarget` skips exclusivity) → one line, quantity merged, design B lost.
- **F26 — Webhook without secret is unverified (traced).** `infrastructure/webhook/hmac.go:34-39` skips verification when no secret is configured; `POST /api/v1/payments/webhook/{provider}` is public. If the Stripe secret is missing, `/webhook/stripe` falls through to this handler.
- **F27 — Full refund keeps digital goods (traced).** `payment.refunded` has no subscriber; download grants and vouchers stay active. Needs a product decision (D5).

## Low

- **F28 — VAT truncation.** `internal/domain/tax/calculate.go:33` truncates per line; always up to one minor unit short.
- **F29 — Reservations subtracted twice.** `postgres/search_engine.go:351-360`, `stock_repo.go:233-241`: `quantity − active reservations` although reserve already lowered `quantity`.
- **F30 — Cron minute boundary.** `infrastructure/cron/scheduler.go:149-165,212-216`: no "last evaluated minute"; a small clock step double-fires or skips.
- **F31 — Attempt reuse.** `postgres/job_queue.go:470-499` reset attempts to 0; a stale worker's `Complete/Fail(id, n)` can match a new claim.
- **F32 — Discard deletes an existing empty cart.** `pkg/pluginsdk/port_adapt.go:1296-1344` returns no "created" flag; `plugins/extref/design_line.go:126-135` discards a cookie cart it did not create.
- **F33 — Coupon edge cases.** `ApplyCoupon` accepts only catalog promotions (`cart/service.go:1066,2054`), so coupon-bound cart promotions are unreachable; coupon lookup is case-sensitive.
- **F34 — Tests that do not compile.** `internal/application/inventory/stock_sync_service_test.go:117` and `internal/application/search/invalidation_internal_test.go:84`: `undefined: jobs`. Both packages' tests never run (this hid F03's sweep tests).

## Added during Phase 19 (2026-12)

Found while fixing Tracks B–D; not in the original audit run.

- **F35 — Return refunds leave out VAT (high, verified).** The refund sends only the returned lines' net amount (`order_return_items.refund_amount`, PR-1917); the order stores no per-line VAT, so the VAT the customer paid on returned goods is never refunded. Shipping is never refunded, even when the whole order comes back. Decision D9.
- **F36 — Plugin pricing fees are dropped (medium, verified).** `FeesTotal` from the pricing pipeline is not read by order creation, so a fee added by a plugin pricing step is shown in the cart but never charged.

- **F37 — The database refuses Stripe payments (critical, verified).** Migration 012 created `payments.method` with `CHECK (method IN ('manual'))` and no later migration widened it, so inserting a `stripe` payment fails with `payments_method_check`: card checkout cannot complete on Postgres. Unit tests use in-memory repositories, so nothing caught it. Migration 013 has the same mismatch for shipments (`flat_rate` only; the domain also accepts `weight_based` and `free_shipping`). Found by PR-1920.

- **F38 — Store credit is never given back by a return (high, verified).** For an order paid partly with store credit and partly by card, a return refund went all to the card. Since PR-1926 a return refunds net + VAT (+ shipping on a full return), so the refund can exceed what is left of the card payment; the PR-1921 guard then refuses the whole refund (422) and the admin cannot refund the return at all. The store credit the customer spent was never returned. Decision D10. Found while closing Track C.

- **F39 — Admin MFA policy locks out admins without TOTP (medium, traced).** With `auth.mfa_enabled` and `security.admin_mfa_required` on, `RequiredForLogin` (`internal/application/mfa/service.go:104`) issues an MFA challenge to every admin; for an admin who never enrolled, `validateCode` always fails, so the account cannot log in. The admin panel also has no code step at all (`dist/admin.js` login expects a token), so even enrolled admins cannot use the panel while the policy is on. PR-1931 adds the code step; letting unenrolled admins in to enroll is deferred (needs a forced-enrollment flow). Found while planning Track D.

- **F40 — Kafka and RabbitMQ lose the attempt count across a worker crash (medium, traced).** `kafka/job_queue.go` and `rabbitmq/job_queue.go` `Dequeue` increment `Attempts` only in memory; an uncommitted (Kafka) or unacked (RabbitMQ) message comes back after the process dies with the count it had before. A job that crashes the process (OOM, kill) is retried forever and never reaches `max_retries`. SQS has the same gap (F23) and is fixed by PR-1942 from the broker's receive count; Kafka and RabbitMQ have no such count on classic setups. Deferred (D16). Found while planning Track E.

## Checked and found correct (summary)

- Reserve: conditional decrement in one transaction; no oversell under concurrent checkouts.
- Workflow retry/compensation of `create_order` matches `AGENTS.md`; store-credit restore is idempotent.
- Stripe signature verification, return URL / HMAC flash, server-side PaymentIntent amount.
- Voucher redeem/unredeem CAS; store credit `FOR UPDATE` + idempotency keys; cart optimistic locking.
- Postgres and Redis job queues: claim, CAS outcomes, conflict resolution for `WithJobID` / `WithEventJobID`.
- JWT (fixed HS256, `exp`, generation check), admin route permission wrapping, password reset tokens, trusted-proxy `X-Forwarded-For`.
- Extension visibility on public outputs, PluginOnlyWrite enforcement, `order.line.display` sealing, image URL checks.
