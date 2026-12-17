# Deployment Guide

This guide is for operators who deploy, host, and maintain Shopanda.

For day-to-day store use after the application is running, see [Merchant Guide](MERCHANT.md).

Start with the simplest path first: one host, one PostgreSQL database, and the Shopanda binary. Docker is covered later as an optional packaging and deployment approach.

## Run As A Service

If you plan to run the Go binary under a service manager, see [Deploy On Bare Metal](#deploy-on-bare-metal) and [Example systemd units](#example-systemd-units). That section covers running `shopanda serve`, `shopanda worker`, and `shopanda scheduler` as long-lived host services.

## Quick Start Without Docker

Use this path when you want the simplest working deployment with the least tooling overhead.

### 1. Clone the repository

```bash
git clone https://github.com/akarso/shopanda.git
cd shopanda
```

### 2. Create configuration

If you want an interactive setup flow that writes `.env` for you, run:

```bash
./install.sh
```

The script asks whether this is a development machine or a server, and on a server whether shoppers arrive through a reverse proxy. It writes `sslmode=require` for a server and `sslmode=disable` for local development, turns the storefront on, and generates the media sign secret. It does not install PostgreSQL, build the binary, or start a service.

If you prefer manual configuration, copy the example file instead:

```bash
cp .env.example .env
```

At minimum, set:

- `SHOPANDA_AUTH_JWT_SECRET`
- `SHOPANDA_SERVER_PUBLIC_BASE_URL`
- database settings via either `DATABASE_URL` or the `SHOPANDA_DATABASE_*` variables

Generate a JWT secret with:

```bash
openssl rand -hex 32
```

If you want the seeded admin account on first setup, add this before running `setup`:

```bash
SHOPANDA_SEED_ADMIN_PASSWORD=change-me-now
```

If you prefer YAML over environment-only configuration, use `configs/config.yaml` or start from `configs/config.example.yaml`, but keep secrets in environment variables or another protected secret store rather than in YAML.

### 3. Build the binary

```bash
go build -o shopanda ./cmd/api
```

If you already have a compiled binary, skip this step.

Do **not** commit build outputs (`shopanda`, `api`, or other binaries) to git. Ship releases via a local/CI build or a container image (see [Deploy With Docker](#deploy-with-docker)). The root `api` binary is gitignored.

### 4. Run first-time setup

**Option A — CLI (operators):**

```bash
./shopanda setup
```

**Option B — Web wizard (merchants):**

Start the server first (step 5), then open `/setup` in a browser. The wizard runs migrations, seeds defaults, and creates the first admin account. Visiting `/admin` before setup completes redirects to `/setup`.

The setup command / wizard:

- checks database connectivity
- runs migrations
- runs default seeders unless `--skip-seed` is used (CLI only)
- prints store, admin API, and docs URLs (CLI) or links to `/admin` (web)

If you prefer explicit CLI commands instead of `setup`:

```bash
./shopanda migrate   # core migrations/ then every plugin.Migrator FS (no InitAll)
./shopanda seed
```

When the `stores` table is empty, `migrate` (and `setup`, also with `--skip-seed`) leaves one default store: code `default`, name `Sklep Domyslny`, currency PLN, country PL, language pl. A shop that already has any store is left alone. `seed` then skips the store, and the web installer can rename it.

`seed` also inserts inactive legal pages and footer links. See [RUNBOOK.md](../../RUNBOOK.md#legal-page-seed-shopanda-seed).

Run `migrate` (or `setup`) **before** `serve` / `worker` / `scheduler` so plugin-owned tables exist before processes boot. `InitAll` still applies the same `Migrator` FS idempotently before `Init` if migrate was skipped.

### 5. Start the application

Start the HTTP server:

```bash
./shopanda serve
```

Run a worker if you depend on async jobs such as email delivery:

```bash
./shopanda worker
```

Run the scheduler if you depend on recurring jobs:

```bash
./shopanda scheduler
```

### 6. Verify the deployment

```bash
curl http://localhost:8080/healthz
curl -f http://localhost:8080/readyz
open http://localhost:8080/docs
open http://localhost:8080/admin
```

Live endpoints in the current application:

- liveness: `/healthz` (process up; Docker `HEALTHCHECK`)
- readiness: `/readyz` (bounded DB ping; use for traffic / orchestrator readiness)
- API docs UI: `/docs`
- OpenAPI spec: `/docs/openapi.yaml`
- admin SPA: `/admin`

### 7. Docker is optional

If you prefer containers after the simple host-based path, skip ahead to [Deploy With Docker](#deploy-with-docker).

## Environment Variables

Shopanda supports both environment variables and YAML config. For production, use either:

- environment variables from your process manager, container platform, or shell
- a checked-in or mounted `configs/config.yaml`

Environment variables override YAML values.

`SHOPANDA_ENV_FILE` names an env file for the binary to read itself, for example `SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env ./shopanda migrate`. Its values apply only to variables not already set in the environment, so a service manager or a shell export still wins. When it is set, no `.env` is read, and a missing file is a startup error. Without it, the binary reads a `.env` beside the config file or in the working directory (a development convenience, logged as a warning).

Logs go to stdout for `serve`, `dev`, `worker` and `scheduler`. Every other command is a CLI run: it logs to stderr, so stdout carries only its output (`config:export > settings.yaml` is clean YAML), and it skips the boot lines `app.config.loaded` / `app.config.env_file`.

`help` (also `--help`, `-h`) works without a valid config. When the config does not load, it prints the core commands and the config error on stderr instead of the plugin commands.

### Server

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_SERVER_HOST` | No | `0.0.0.0` | Bind address |
| `SHOPANDA_SERVER_PORT` | No | `8080` | HTTP port |
| `SHOPANDA_SERVER_PUBLIC_BASE_URL` | Yes for real deployments | none | Public base URL used in generated links and external-facing flows |

### HTTP boundary

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_HTTP_MAX_BODY_BYTES` | No | `1048576` (1 MiB) | Default max request body for non-media routes |
| `SHOPANDA_HTTP_MEDIA_MAX_BODY_BYTES` | No | `10485760` (10 MiB) | Largest media upload other than a PDF |
| `SHOPANDA_HTTP_MEDIA_PDF_MAX_BYTES` | No | `20971520` (20 MiB) | Largest PDF a media upload takes (PR-1962c); the upload routes accept the larger limit plus 64 KiB |
| `SHOPANDA_HTTP_CORS_ALLOWED_ORIGINS` | No | empty | Comma-separated origins for storefront API prefixes. `*` is anonymous (no credentials) |
| `SHOPANDA_HTTP_CORS_ALLOW_CREDENTIALS` | No | `false` | Reflect credentials only with an explicit origin list (never with `*`) |

HTTP server timeouts are **fixed** (not env-configurable): **Read 10s**, **Write 30s**, **Idle 60s**. Checkout (and other handlers) use the request context, so WriteTimeout and client disconnect cancel in-flight checkout work. Keep reverse-proxy idle/read timeouts **at least 30s** (preferably a few seconds above WriteTimeout) so the proxy does not cut the connection first and hide the API error. Compensating checkout writes after cancel are documented in [RUNBOOK.md](../../RUNBOOK.md#checkout-cancel-and-timeouts).

Responses always include `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, and `Referrer-Policy: strict-origin-when-cross-origin`. `Strict-Transport-Security` is sent only when the request is TLS (`r.TLS != nil`) or `X-Forwarded-Proto: https` is honored from a peer in `rate_limit.trusted_proxies` — it is **absent** on plain HTTP without a trusted proxy. Terminate TLS at a reverse proxy and list that proxy under `trusted_proxies` so HSTS applies correctly.

### Database

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `DATABASE_URL` | Optional alternative | none | Full PostgreSQL DSN; overrides individual DB fields. When set, secure-by-default checks use **only** this DSN (YAML/`SHOPANDA_DATABASE_*` are not merged). Production DSNs must include an enforcing `sslmode` (`require` / `verify-ca` / `verify-full`). Missing `sslmode` is treated as insecure (`disable`) and is allowed only for local+`SHOPANDA_DEV_MODE` (same rule as structured config). |
| `SHOPANDA_DATABASE_HOST` | Yes unless `DATABASE_URL` is set | `localhost` | PostgreSQL host (validated only when `DATABASE_URL` is unset) |
| `SHOPANDA_DATABASE_PORT` | No | `5432` | PostgreSQL port |
| `SHOPANDA_DATABASE_USER` | Yes unless `DATABASE_URL` is set | `shopanda` | PostgreSQL user |
| `SHOPANDA_DATABASE_PASSWORD` | Yes unless `DATABASE_URL` is set | empty | PostgreSQL password (validated only when `DATABASE_URL` is unset) |
| `SHOPANDA_DATABASE_NAME` | Yes unless `DATABASE_URL` is set | `shopanda` | PostgreSQL database name |
| `SHOPANDA_DATABASE_SSLMODE` | No | `disable` (built-in) / compose `disable` when unset | Used only when `DATABASE_URL` is unset. Production requires `require`, `verify-ca`, or `verify-full`. `disable` / `prefer` / `allow` are allowed only when `SHOPANDA_DEV_MODE` is truthy **and** the DB host is local (`localhost`, `127.0.0.1`, `::1`, or compose service `postgres`). **Docker Compose** defaults to `disable` via `${SHOPANDA_DATABASE_SSLMODE:-disable}` because stock `postgres:17-alpine` has no TLS. |

### Logging

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_LOG_LEVEL` | No | `info` | Log level: `debug`, `info`, `warn`, `error` |
| `SHOPANDA_LOG_FORMAT` | No | `json` | Log format: `json` or `text` |

### Authentication

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_AUTH_JWT_SECRET` | Yes | none | JWT HMAC secret: ≥32 bytes after trim (installer `openssl rand -hex 32` / 64 hex chars accepted as-is). Required; weak/empty values refuse startup |
| `SHOPANDA_AUTH_JWT_TTL` | No | `24h` | Token lifetime |
| `SHOPANDA_AUTH_MFA_ENABLED` | No | `false` | Deploys admin TOTP MFA. When on, an admin who enrolled TOTP always enters a code at login (admin panel code step, `POST /api/v1/auth/login/mfa`). The database flag `security.admin_mfa_required` additionally challenges admins without TOTP, who then cannot log in (enroll every admin first). Off: nobody is challenged. |

### Mail

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_MAIL_DRIVER` | No | `smtp` | Mail backend |
| `SHOPANDA_MAIL_SMTP_HOST` | No | `localhost` | SMTP host |
| `SHOPANDA_MAIL_SMTP_PORT` | No | `587` | SMTP port |
| `SHOPANDA_MAIL_SMTP_USER` | No | empty | SMTP username |
| `SHOPANDA_MAIL_SMTP_PASSWORD` | No | empty | SMTP password |
| `SHOPANDA_MAIL_SMTP_FROM` | No | `noreply@localhost` | Sender address |

### Media Storage

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_MEDIA_STORAGE` | No | `local` | Media storage driver |
| `SHOPANDA_MEDIA_LOCAL_BASE_PATH` | No | `./var/media` | Local upload path (prefer non-webroot; never FileServer this directory — private/blobs and private/downloads share it) |
| `SHOPANDA_MEDIA_LOCAL_BASE_URL` | No | `/media` | Root-relative base for permanent `Storage.URL()` of public uploads. `serve` mounts `GET {base}/{key}` and refuses `private/downloads/` and `private/blobs/`. An absolute URL is served by that host, not by this process |
| `SHOPANDA_MEDIA_LOCAL_SIGN_SECRET` | Yes when `media.storage=local` and not `SHOPANDA_DEV_MODE` | empty | Shared HMAC secret (≥32 bytes) for local signed download URLs. Required for any multi-replica or rolling-restart local deploy; empty only allowed in DEV (ephemeral per-process key). Generate e.g. `openssl rand -base64 32`; do not leave empty outside DEV. |

### Cache

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_CACHE_DRIVER` | No | `postgres` | Cache backend |
| `SHOPANDA_CACHE_REDIS_KEY_PREFIX` | When `SHOPANDA_CACHE_DRIVER=redis` | empty | Redis key prefix. Required (non-empty) when the cache driver is redis — empty prefix would make SCAN/FlushAll match the whole Redis DB. |
| `SHOPANDA_CACHE_FULL_PAGE_ENABLED` | No | `false` | Storefront full-page HTML cache (allowlist; safe with default-theme PR-1045 fragments; storefront itself is still `SHOPANDA_FRONTEND_ENABLED`) |
| `SHOPANDA_CACHE_FULL_PAGE_TTL` | No | `5m` | Safety-net TTL for cached storefront pages |
| `SHOPANDA_CACHE_FULL_PAGE_EXPOSE_HEADER` | No | `false` | Send `X-Shopanda-Cache: HIT\|MISS` (also on when `SHOPANDA_DEV_MODE=true`) |

### Frontend

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_FRONTEND_ENABLED` | No | `true` | Built-in SSR storefront. Set `false` for a headless API; then `GET /` is a 404 whose message says the storefront is switched off and names this variable (`mode: headless` keeps the plain 404) |
| `SHOPANDA_FRONTEND_MODE` | No | `ssr` | `ssr` mounts HTML when enabled; `headless` skips HTML even if enabled |
| `SHOPANDA_FRONTEND_THEME_PATH` | No | `themes/default` | Fallback theme path when the default store has no activation |
| `SHOPANDA_FRONTEND_THEMES_DIR` | No | `themes` | Catalog root scanned for `*/theme.yaml` (admin activate) |
| `SHOPANDA_FRONTEND_CLAIM_URL` | Yes, for headless claim | empty | Absolute shopper claim page (no query). Required so claim emails can include the token `claim-register` needs. SSR defaults to `{public_base_url}/account/orders/claim` |
| `SHOPANDA_HTTP_CORS_ALLOWED_ORIGINS` | No | empty | Comma-separated browser origins for headless clients (`*` is anonymous) |
| `SHOPANDA_HTTP_CORS_ALLOW_CREDENTIALS` | No | `false` | Cookie CORS only with an explicit allowlist; `/api/v1` is not CSRF-checked |

Admin `PUT /api/v1/admin/themes/active` persists a store-scoped code and swaps that store's theme on this process (PR-2220: any store; a store without an activation uses the default store's theme). Other replicas pick it up on restart; at boot each process loads the theme of every store with an activation. Full-page cache keys are namespaced by theme token so an old-engine replica cannot refill keys for the new theme.

### Language packs

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_I18N_PACKS_DIR` | No | empty | Directory of installed language packs (`<language>.yaml`, config `i18n.packs_dir`), above the core packs in the binary. Read at startup; a missing directory or an invalid pack stops startup. See [LANGUAGE_PACKS.md](LANGUAGE_PACKS.md) |

### CDN

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_CDN_BASE_URL` | No | empty | Optional CDN base URL for asset delivery |

### Payments (Stripe)

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_PAYMENT_STRIPE_ENABLED` | No | `false` | Enable the Stripe core plugin (merchants switch it on or off for checkout in Operations → Payments) |
| `SHOPANDA_PAYMENT_STRIPE_SECRET_KEY` | When enabled | empty | Stripe secret key (`sk_…`) |
| `SHOPANDA_PAYMENT_STRIPE_PUBLISHABLE_KEY` | For SSR card confirm | empty | Stripe publishable key (`pk_…`) for Stripe.js on `/checkout/confirm` |
| `SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET` | When enabled | empty | Stripe webhook signing secret (`whsec_…`). The Stripe webhook route is mounted whenever the secret is configured, independently of checkout availability. Retain the Stripe API secret for refunds while checkout is disabled. Stripe enabled without the signing secret: the API refuses to start |

### Webhooks

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_WEBHOOKS_SECRET_<PROVIDER>` | For each provider that sends webhooks to `/api/v1/payments/webhook/{provider}` | empty | HMAC secret for `X-Webhook-Signature`. A provider without one is refused (401) |
| `SHOPANDA_WEBHOOKS_SECRET_MANUAL` | No | empty | Secret for `manual` provider webhooks |
| `SHOPANDA_WEBHOOKS_ALLOW_UNSIGNED_MANUAL` | No | `false` | `webhooks.allow_unsigned_manual`: accept unsigned `manual` webhooks when no secret is set. Local demos only: anyone who knows a payment id can mark it paid |

`stripe` is never handled on the generic `{provider}` route (404), even with `SHOPANDA_WEBHOOKS_SECRET_STRIPE` set; Stripe events go to `/api/v1/payments/webhook/stripe`, verified with `SHOPANDA_PAYMENT_STRIPE_WEBHOOK_SECRET`.

### Rate Limiting

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_RATE_LIMIT_ENABLED` | No | `true` | Enable request rate limiting |
| `SHOPANDA_RATE_LIMIT_DRIVER` | No | `memory` | `memory` (per-process token bucket) or `redis` (shared sliding window). Trimmed/lowercased. |
| `SHOPANDA_RATE_LIMIT_ON_ERROR` | No | `open` | `open` (admit), `closed` (deny), or `local` (in-process fallback). `/readyz` is always in-process. |
| `SHOPANDA_RATE_LIMIT_DEFAULT_RATE` | No | `10` | Default tokens per second (both drivers). |
| `SHOPANDA_RATE_LIMIT_DEFAULT_BURST` | No | `20` | Default burst size (redis window = burst/rate seconds) |
| `SHOPANDA_RATE_LIMIT_REDIS_URL` | No | cache Redis URL | Dedicated limiter Redis URL. Overrides `rate_limit.redis.url`. If both this and YAML url are empty, `cache.redis.url` is used. `REDIS_URL` fills cache (not the limiter) when cache URL is also empty. |
| `SHOPANDA_RATE_LIMIT_REDIS_KEY_PREFIX` | No | cache prefix or `shopanda` | Limiter key prefix (`-rl:` is appended). Independent of `cache.redis.key_prefix`. |
| `SHOPANDA_RATE_LIMIT_REDIS_POOL_SIZE` | No | `min(10*GOMAXPROCS, 64)` | Dedicated limiter pool size. `0` in YAML uses the default (at least 8, cap 64). |
| `SHOPANDA_AUTH_LOCKOUT_ENABLED` | No | `true` | Enable failed-login lockout (IP + account) |
| `SHOPANDA_AUTH_LOCKOUT_STORE` | No | `cache` | `cache` (shared via cache driver) or `memory` (single-instance only) |
| `SHOPANDA_AUTH_LOCKOUT_MAX_FAILURES` | No | `10` | Failures before temporary lockout |
| `SHOPANDA_AUTH_LOCKOUT_WINDOW` | No | `15m` | Lockout counter TTL (Go duration) |

Set `rate_limit.trusted_proxies` in YAML when behind a reverse proxy so both rate limiting and login lockout see the real client IP. **List every hop** (load balancer and CDN/edge ranges). ClientIP is the rightmost untrusted `X-Forwarded-For` hop across all header lines; omitting the CDN makes every shopper behind that edge share one rate-limit **and** one auth-lockout key. Hops may include a port (`1.2.3.4:5678`, `[2001:db8::1]:443`) — Azure Application Gateway and some other proxies append one. Configure it as a list of CIDR (or bare IP) entries — see [`configs/config.example.yaml`](../../configs/config.example.yaml). There is no `SHOPANDA_RATE_LIMIT_TRUSTED_PROXIES` env mapping.

**When to choose `redis` over `memory`:** use `SHOPANDA_RATE_LIMIT_DRIVER=redis` when more than one `serve` instance is reachable without a gateway/WAF that already enforces a global HTTP ceiling. `memory` is correct for a single instance or when the edge already rate-limits. Requires Redis 5+ and `rate_limit.redis.url` or `cache.redis.url` (single-node `redis://` / `rediss://` only — Cluster and Sentinel are not supported). Serve opens a **dedicated** limiter client (200ms I/O, no retries, pool `min(10*GOMAXPROCS, 64)` unless `rate_limit.redis.pool_size` is set) — it does not share the cache pool. The dedicated URL (`rate_limit.redis.url` / `SHOPANDA_RATE_LIMIT_REDIS_URL`) wins over cache Redis so an existing limiter backend is not silently retargeted. Set `rate_limit.redis.key_prefix` (or `SHOPANDA_RATE_LIMIT_REDIS_KEY_PREFIX`) to name limiter keys; otherwise the cache prefix or `shopanda` is used. When `cache.driver=redis`, `cache.redis.key_prefix` must be non-empty. Same rate/burst on redis is not the same as the memory token bucket: after a simultaneous burst, redis waits for the oldest entry to age out of the window (~2s at the default 10/20) instead of refilling ~100ms. `enabled: false` does not dial Redis. If Redis is unreachable at startup and **global** `on_error` is not `closed`, serve logs `ratelimit.redis.unavailable` (and `fail_closed_routes` when a `per_route` is `closed`) and starts with the circuit open instead of exiting. Per-route `closed` still 429s for the 5s hold. This does **not** skip cache startup: `cache.driver=redis` still PINGs via `ConnectURL` and fails the process if Redis is down. Plan fleet connections as limiter pool + cache pool per instance (see RUNBOOK).

**Auth vs general vs probes:** the example used to cap `/api/v1/auth` at 5/s burst 10. It now tightens login (burst 2), `/login/mfa` (burst 5), register, and password-reset with `on_error: local`, and leaves `/auth/me` and `/logout` on the default 10/s burst 20. Those prefixes are not in `defaults()`. Regenerating from the example is a real policy change (tighter login, looser me/logout). `/readyz` always uses an in-process limiter. `/healthz` is unmetered. Do not put payment webhooks on a tighter `per_route`. During a Redis outage, `local` is per-process — N instances admit N× the configured budget.

**Redis errors:** default `on_error=open`. Each Redis check is bounded at 200ms by the dedicated client. An already-cancelled request writes status 499 (no 429 body, no `ratelimit.rejected` log, no local-fallback consume, no circuit trip) so HTTP metrics record 4xx instead of 2xx. Redis I/O is detached from the request context. The circuit trips when ≥20 requests in 2s have ≥50% errors, **or** when ≥5 errors land within 2s with no successes (slower than that just pays 200ms each). Then it holds 5s and one request probes. A failed probe starts a new 5s hold. At ~3–9 req/s a 300ms stall with no successes in the same 2s can trip; at high RPS successes in the window keep a `BGSAVE` stall from tripping. Watch `shopanda_ratelimit_backend_errors_total` (`reason=error`, `circuit_open`, or `pool_timeout`) — sum over `limiter` for a factory-wide outage. The memory driver ignores request cancellation (HTTP/1.1 half-close is counted); redis does not.

**Multi-instance lockout:** keep `SHOPANDA_AUTH_LOCKOUT_STORE=cache` (default) so counters share the configured `cache.driver` (postgres or redis) via atomic increment. `store=memory` must only be used for single-instance deployments.

### Metrics (Prometheus)

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_METRICS_ENABLED` | No | `false` | Expose Prometheus metrics on a dedicated listener |
| `SHOPANDA_METRICS_LISTEN` | No | `127.0.0.1:9090` | Bind address for the metrics listener (only used when enabled). When **serve and worker** both run on one host with metrics enabled and this is left at the default, the worker process automatically shifts to `127.0.0.1:9091` to avoid colliding with serve. Set both explicitly for a different layout — bind failures fail startup. |
| `SHOPANDA_METRICS_ALLOW_INSECURE_BIND` | No | `false` | Allows a non-loopback/wildcard `metrics.listen` independently of `SHOPANDA_DEV_MODE` — use this instead of dev mode when you only need to relax the metrics bind, since dev mode also disables DB password/SSL checks. |

Metrics are served on a **separate listener** from the main app port, and are **never** wrapped by the main router's rate limit, auth, or CORS middleware — this endpoint has no auth of its own. The loopback-only default means enabling metrics does not expose anything publicly by itself. Startup **rejects** wildcard binds (`0.0.0.0`, `::`) and non-loopback addresses unless `SHOPANDA_DEV_MODE` or `SHOPANDA_METRICS_ALLOW_INSECURE_BIND` is truthy. Only change `metrics.listen` to a non-loopback address in dev, or use loopback + a local/on-host scraper in production. See [RUNBOOK.md](../../RUNBOOK.md#metrics-prometheus) for exposed metric names, label policy, colocated serve/worker ports, and example PromQL queries.

### Seeding

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_SEED_ADMIN_PASSWORD` | Optional | none | When set and `admin@example.com` does not yet exist, `setup` or `seed` creates the seeded admin user with this password. When unset, admin creation is skipped. A later seed does not change the password: use `app admin:set-password` (PR-1969). |

### Development and Testing

| Variable | Required | Default | Purpose |
| --- | --- | --- | --- |
| `SHOPANDA_DEV_MODE` | No | empty | Explicit truthy (`1` / `true` / `yes`) enables local-only relaxations: forbidden DB passwords `changeme`/`shopanda`, and non-enforcing sslmodes on local hosts. Absent/falsey → production-strict startup checks. **Docker Compose** defaults this to `true` via `${SHOPANDA_DEV_MODE:-true}` — omit/empty still enables it; set `false` / `0` / `no` explicitly to override |
| `SHOPANDA_DEV_LOG_RESET_TOKENS` | No | empty | When truthy **and** `SHOPANDA_DEV_MODE` is truthy, logs plaintext password-reset tokens. Never enable in production |
| `SHOPANDA_TEST_DSN` | No | empty | PostgreSQL DSN used by integration tests |

### Production checklist (secure-by-default)

When `DATABASE_URL` is set, apply the checklist to **that DSN only** (password/`sslmode`/`host` inside the URL). When unset, apply it to `SHOPANDA_DATABASE_*` / YAML fields.

- [ ] Strong DB password (not `changeme` / `shopanda`) — in `DATABASE_URL` or `SHOPANDA_DATABASE_PASSWORD`
- [ ] Enforcing TLS: `sslmode=require`, `verify-ca`, or `verify-full` (not `disable` / `prefer` / `allow` / missing)
- [ ] `SHOPANDA_DEV_MODE` unset or falsey (bare metal). On **docker compose**, set `SHOPANDA_DEV_MODE=false` (or `0`/`no`) explicitly — omitting it leaves the compose default `true`
- [ ] On production-like compose: also override `SHOPANDA_DATABASE_PASSWORD` (do not keep compose `changeme`)
- [ ] `SHOPANDA_DEV_LOG_RESET_TOKENS` unset
- [ ] Strong `SHOPANDA_AUTH_JWT_SECRET` (≥32 bytes; see auth section)

### External reference plugins (opt-in)

Reference plugins under `plugins/*demo` are disabled by default. Enable via YAML (`plugins.<name>.enabled`) or environment override. Each plugin must also be registered in `cmd/api/register_plugins.go` (compile-time).

| Variable | Default | Purpose |
| --- | --- | --- |
| `SHOPANDA_PLUGINS_PROMODEMO_ENABLED` | `false` | Enable `plugins/promodemo` — registers custom catalog promotion rule types (`min_line_total`, `line_bonus_percent`) |

See `configs/config.example.yaml` for YAML equivalents and other demo plugin flags (`SHOPANDA_PLUGINS_CARTDEMO_ENABLED`, `SHOPANDA_PLUGINS_MAILDEMO_ENABLED`, …).

### Security notes

- never reuse the sample database password (`changeme` / `shopanda`) in real environments — startup rejects them unless `SHOPANDA_DEV_MODE` is truthy
- treat `SHOPANDA_AUTH_JWT_SECRET` like a production credential; rotate it if leaked
- generate with `openssl rand -hex 32` (64 hex chars). The runtime keeps that string as HMAC/MFA key material (same as prior releases); strength checks require ≥32 bytes after trim
- prefer shell- or platform-injected secrets over committing secrets into YAML
- if you expose Meilisearch to the internet, set a real master key instead of the local-dev default
- never set `SHOPANDA_DEV_LOG_RESET_TOKENS` outside local debugging

## Deploy With Docker

### Build the image

```bash
docker build -t shopanda .
```

Prefer deploying a **CI-built GHCR image** (or a local `docker build`) over checking a compiled binary into the repository.

### Pull from GHCR (releases)

Pushing a git tag matching `v*` (for example `v1.2.3`) runs [`.github/workflows/release.yml`](../../.github/workflows/release.yml), which builds the Dockerfile and pushes to GitHub Container Registry.

Image name: `ghcr.io/<owner>/<image>` where `<image>` defaults to `shopanda`.
Override with repository variable **`SHOPANDA_IMAGE_NAME`** (product forks must set this — see [PRODUCT_SITES.md](PRODUCT_SITES.md)).

| Tag / reference | Role |
| --- | --- |
| `sha-<full40gitsha>` | **Immutable deploy pin** — the commit that built the image |
| `@sha256:<digest>` | **Immutable deploy pin** — content-addressed digest from the push |
| `v1.2.3` (version tag) | **Mutable alias only** — convenience for humans; may be retargeted; **do not** use as the production pin |

Examples (replace owner / digests):

```bash
# Preferred: pin by full commit SHA tag
docker pull ghcr.io/akarso/shopanda:sha-0123456789abcdef0123456789abcdef01234567

# Preferred: pin by digest (from the Release workflow summary / registry UI)
docker pull ghcr.io/akarso/shopanda@sha256:…

# Optional alias (not for deploy pins)
docker pull ghcr.io/akarso/shopanda:v1.2.3
```

Run a pinned image:

```bash
docker run --rm \
  -p 8080:8080 \
  --env-file .env \
  ghcr.io/akarso/shopanda:sha-<full40gitsha>
```

After deploy, verify liveness (`/healthz`) and readiness (`/readyz`) as in [Health checks](#health-checks).

Private packages: authenticate with a GitHub token that can `read:packages` (CI uses `GITHUB_TOKEN` with `packages: write` on push).

The current Dockerfile:

- uses a multi-stage build
- produces a static binary at `/usr/local/bin/shopanda`
- runs as non-root user `appuser`
- exposes port `8080`
- includes migrations, theme files, config, and OpenAPI assets
- performs container **liveness** checks against `/healthz` (not `/readyz`)

### Run a single container

```bash
docker run --rm \
  -p 8080:8080 \
  --env-file .env \
  shopanda
```

Run one-off tasks with the same image:

```bash
docker run --rm --env-file .env shopanda migrate
docker run --rm --env-file .env shopanda seed
docker run --rm --env-file .env shopanda setup
```

### Use Docker Compose for a fuller deployment

Current repository behavior:

- `docker-compose.yml` starts `app`, `worker`, `scheduler`, and `postgres` by default
- `mailpit` is available behind the `dev` profile (local SMTP capture at http://localhost:8025)
- `meilisearch` is available behind the `search` profile
- Postgres data persists in the `pgdata` named volume

Quick start:

```bash
cp .env.example .env
docker compose up -d
docker compose run --rm app migrate
docker compose run --rm app seed
```

For local email testing with Mailpit:

```bash
docker compose --profile dev up -d
```

### Minimum production checklist (Compose)

Before relying on the store in production:

1. Postgres migrated (`docker compose run --rm app migrate` or init job).
2. `app` (HTTP) reachable behind TLS termination.
3. Customer mail is a queued job sent by `serve`’s embedded consumer or the `worker` service. A dedicated `worker` is extra capacity. A Settings test and a template test send never enter that queue.
4. `scheduler` running continuously (cache cleanup and recurring tasks).
5. SMTP configured in `.env`. A test from `/admin/settings` only proves SMTP from the web process. Customer mail is the queued job, sent by `serve`’s embedded consumer or the `worker` service.
6. `SHOPANDA_SERVER_PUBLIC_BASE_URL` set to the public storefront URL.
7. Stripe keys + webhook secret if card payments are enabled.

### Persist uploaded media

If you use local media storage in containers, add a volume for `/app/var/media` (config default `SHOPANDA_MEDIA_LOCAL_BASE_PATH=./var/media`). The default compose file does not yet mount that path. Do **not** FileServer this directory — `private/downloads/` and `private/blobs/` live under the same root. `serve` publishes only non-private keys at the root-relative `media.local.base_url`. After the first private write, the process may `chmod` the media root to `0700` (including ancestors); plan operator access accordingly.

Recommended override:

```yaml
services:
  app:
    volumes:
      - media:/app/var/media

volumes:
  media:
```

Without this, uploaded files disappear when the application container is replaced.

### Local signed URL rollout (HMAC v1)

`GET /api/v1/media/local-signed/{token}` tokens are versioned. **New pods sign v1; old pods only verify v0.** On a mixed fleet, a new pod can mint a Location that an old pod rejects with 403 after `ClaimDelivery`. Roll out so every process that serves `local-signed` is upgraded **before** (or together with) processes that only sign, or accept brief post-claim 403s until the fleet is uniform. Shared `SHOPANDA_MEDIA_LOCAL_SIGN_SECRET` is still required across replicas.

### Background processes in Compose

The default compose file already runs background processes as separate services from the same image:

| Service | Command | Role |
| --- | --- | --- |
| `app` | `serve` | HTTP server plus embedded job worker (admin, storefront, REST API) |
| `worker` | `worker` | Dedicated job consumer (transactional email, cache cleanup) |
| `scheduler` | `scheduler` | Cron dispatcher (enqueues recurring jobs) |

All three share the same `.env` and database connection settings.

The `serve` command starts an embedded worker goroutine in the same process as HTTP (`cmd/api/main.go`). The dedicated `worker` service runs additional job consumers from the same image. Both use `FOR UPDATE SKIP LOCKED` on the Postgres queue, so concurrent consumers are safe.

Scale `app` horizontally for HTTP capacity; each replica also runs an embedded worker, so background job load grows with web replicas. Scale the `worker` service independently when email or async throughput needs more capacity. Keep a single `scheduler` replica.

**Emails require a queue consumer and SMTP.** Orders complete in `app`, but confirmation and password-reset emails are queued jobs. `serve`’s embedded consumer or the `worker` service sends them. A test from `/admin/settings` only proves SMTP from the web process.

For bare-metal or custom orchestration without Compose, run the same three commands as separate processes — see [Example systemd units](#example-systemd-units).

### Kafka job queue

With `queue.driver=kafka` (`SHOPANDA_QUEUE_KAFKA_BROKERS`, `SHOPANDA_QUEUE_KAFKA_TOPIC_PREFIX`), retries and future-dated jobs wait in the delay topic `<prefix>.jobs.delay`. Set that topic's retention longer than the longest retry delay (backoff caps at 5 minutes plus jitter) and longer than any planned worker downtime; the Kafka default of 7 days is enough. A waiting job is rewritten to the delay topic every few seconds, so the topic grows with the number of waiting jobs until retention removes old copies. See RUNBOOK "Kafka job queue: delayed jobs".

## Deploy To Cloud Platforms

These examples are intentionally minimal and use the current runtime contract: one image, commands for `serve`, `worker`, and `scheduler`, plus PostgreSQL.

### Railway

Use Railway when you want the least amount of infrastructure work.

Recommended layout:

- web service running `shopanda serve`
- worker service running `shopanda worker`
- scheduler service running `shopanda scheduler`
- Railway PostgreSQL plugin or managed external Postgres

Set at least:

- `SHOPANDA_AUTH_JWT_SECRET`
- `SHOPANDA_SERVER_PUBLIC_BASE_URL`
- database connection settings or `DATABASE_URL`
- optional `SHOPANDA_SEED_ADMIN_PASSWORD` if you want `setup` to create the seeded admin user on first boot

After deploy, run:

```bash
shopanda setup
```

in a one-off Railway shell or job.

### Fly.io

Use separate process groups for web, worker, and scheduler.

Example `fly.toml` shape:

```toml
app = "shopanda"
primary_region = "ams"

[build]
  dockerfile = "Dockerfile"

[env]
  SHOPANDA_SERVER_PORT = "8080"

[http_service]
  internal_port = 8080
  force_https = true
  auto_stop_machines = false
  auto_start_machines = true

[[vm]]
  memory = "512mb"
  cpu_kind = "shared"
  cpus = 1
```

If you split worker and scheduler into separate Fly apps or process groups, keep the same environment and image, and change only the command.

### DigitalOcean App Platform

Use one web component and optional worker components from the same repository.

Suggested process layout:

- web component: `serve`
- worker component: `worker`
- scheduler component: `scheduler`

Back it with managed PostgreSQL and inject the same core secrets used elsewhere.

## Deploy On Bare Metal

Use bare metal or a VPS when you want full control and already have a reverse proxy and PostgreSQL available.

Use a dedicated unprivileged service account for the running processes. Root should install files and manage services, but `shopanda serve`, `shopanda worker`, and `shopanda scheduler` should run as a non-root user such as `shopanda`.

For the examples below, assume your deploy or checkout directory is `/srv/shopanda`. Replace that path with your actual working directory. The simplest setup is to keep the binary, migrations, themes, and `configs/config.yaml` in that working directory and keep only secrets outside it.

### Create the service user and secrets directory

Example Linux layout:

```bash
sudo groupadd --system shopanda
sudo useradd --system --gid shopanda --home-dir /srv/shopanda --shell /usr/sbin/nologin shopanda
sudo install -d -o root -g shopanda -m 0750 /etc/shopanda
sudo chown -R shopanda:shopanda /srv/shopanda
```

### Build the binary in place

```bash
cd /srv/shopanda
go build -o shopanda ./cmd/api
```

Do not separate the binary from its working directory unless you deliberately want a packaged layout. The current runtime expects files relative to where it starts, including:

- `migrations/` for `setup` and `migrate`
- `openapi.yaml` for `/docs/openapi.yaml`
- `themes/` if `SHOPANDA_FRONTEND_ENABLED=true`
- `templates/emails/` for transactional HTML (file templates overwrite builtins; resolved from cwd, then `/app/templates/emails` in containers; missing dir keeps builtins). Since PR-2237 the builtins are these same files, built into the binary, so a missing directory sends the same emails
- `i18n.packs_dir` on the `worker` as well as `serve` (PR-2237): both render emails in the order's or store's language

### Create the config and environment files

Keep non-secret config in the working directory:

```bash
cd /srv/shopanda
cp ./configs/config.example.yaml ./configs/config.yaml
sudoedit /srv/shopanda/configs/config.yaml
```

For environment variables used by the services, keep them outside the repository in `/etc/shopanda/shopanda.env`:

```bash
sudo cp ./.env.example /etc/shopanda/shopanda.env
sudo chown root:shopanda /etc/shopanda/shopanda.env
sudo chmod 0640 /etc/shopanda/shopanda.env
sudoedit /etc/shopanda/shopanda.env
```

Keep the file in plain `KEY=value` form with no spaces around `=`. If a value contains shell-sensitive characters, quote it, for example `SHOPANDA_DATABASE_PASSWORD='s%v2M+aa'`.

Security note: keep `configs/config.yaml` for non-secret configuration only. Put credentials, API keys, webhook secrets, SMTP passwords, JWT secrets, and other sensitive values only in `/etc/shopanda/shopanda.env` or another `0640`-protected secret store. Preserve the ownership and permission shown here for `shopanda.env`: `0640` owned by `root:shopanda`.

If you already ran `./install.sh`, you can copy the generated repo-root `.env` into `/etc/shopanda/shopanda.env` as the starting point instead of `.env.example`. After copying it, delete the production `.env` from the repository checkout so secrets are not left beside the codebase or one mistaken commit away from exposure. The service setup below reads `/etc/shopanda/shopanda.env`, not the repo-root `.env`.

Use the same `/etc/shopanda/shopanda.env` for `serve`, `worker`, and `scheduler` unless you intentionally need per-process overrides. Separate env files are usually unnecessary.

The binary does not look in `/etc/shopanda` by itself. The systemd units below pass the file with `EnvironmentFile=`. For CLI commands from a shell, set `SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env` (see [Environment Variables](#environment-variables)), as the commands below do; without it, commands fail on whatever the file would have set, such as `server.public_base_url: must be set explicitly when server.host is a wildcard bind address`.

The `shopanda` service account must be able to read `/etc/shopanda/shopanda.env` and write to `/srv/shopanda/var/media` (or your configured `SHOPANDA_MEDIA_LOCAL_BASE_PATH`) when local media storage is enabled. With local storage, `serve` and `worker` create that directory at startup if it is missing and write a test file there; if they cannot, they exit with `media storage: localfs: media.local.base_path <absolute path> is not writable by user <user>`. A relative path is resolved from the process working directory, so a root-owned install directory fails here.

### First-time setup

```bash
sudo -u shopanda sh -c 'cd /srv/shopanda && SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env exec ./shopanda setup'
```

If you prefer explicit steps:

```bash
sudo -u shopanda sh -c 'cd /srv/shopanda && SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env exec ./shopanda migrate'
sudo -u shopanda sh -c 'cd /srv/shopanda && SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env exec ./shopanda seed'
```

### Quick manual background run

Use this only for quick testing or temporary bring-up. For long-lived production processes, prefer the service manager examples below.

```bash
sudo -u shopanda sh -c 'cd /srv/shopanda && SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env nohup ./shopanda serve >>/tmp/shopanda-web.log 2>&1 &'
sudo -u shopanda sh -c 'cd /srv/shopanda && SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env nohup ./shopanda worker >>/tmp/shopanda-worker.log 2>&1 &'
sudo -u shopanda sh -c 'cd /srv/shopanda && SHOPANDA_ENV_FILE=/etc/shopanda/shopanda.env nohup ./shopanda scheduler >>/tmp/shopanda-scheduler.log 2>&1 &'
```

These commands return your terminal immediately and write logs to `/tmp/`. For long-lived services, prefer `systemd` so logs go to the journal.

### Example systemd units

Save these as:

- `/etc/systemd/system/shopanda-web.service`
- `/etc/systemd/system/shopanda-worker.service`
- `/etc/systemd/system/shopanda-scheduler.service`

Web service:

```ini
[Unit]
Description=Shopanda Web
After=network.target postgresql.service

[Service]
WorkingDirectory=/srv/shopanda
ExecStart=/srv/shopanda/shopanda serve
Restart=always
EnvironmentFile=/etc/shopanda/shopanda.env
User=shopanda
Group=shopanda

[Install]
WantedBy=multi-user.target
```

Worker service:

```ini
[Unit]
Description=Shopanda Worker
After=network.target postgresql.service

[Service]
WorkingDirectory=/srv/shopanda
ExecStart=/srv/shopanda/shopanda worker
Restart=always
EnvironmentFile=/etc/shopanda/shopanda.env
User=shopanda
Group=shopanda

[Install]
WantedBy=multi-user.target
```

Scheduler service:

```ini
[Unit]
Description=Shopanda Scheduler
After=network.target postgresql.service

[Service]
WorkingDirectory=/srv/shopanda
ExecStart=/srv/shopanda/shopanda scheduler
Restart=always
EnvironmentFile=/etc/shopanda/shopanda.env
User=shopanda
Group=shopanda

[Install]
WantedBy=multi-user.target
```

### Enable, start, and debug the services

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now shopanda-web.service shopanda-worker.service shopanda-scheduler.service
sudo systemctl status shopanda-web.service
sudo systemctl status shopanda-worker.service
sudo systemctl status shopanda-scheduler.service
sudo journalctl -u shopanda-web.service -f
sudo journalctl -u shopanda-worker.service -f
sudo journalctl -u shopanda-scheduler.service -f
```

When you change `/etc/shopanda/shopanda.env` or the unit files, restart the affected services:

```bash
sudo systemctl restart shopanda-web.service
sudo systemctl restart shopanda-worker.service
sudo systemctl restart shopanda-scheduler.service
```

### Short FreeBSD rc.d example

If you run Shopanda on FreeBSD, use the same working-directory approach but keep the service env file under `/usr/local/etc/shopanda.env`.

FreeBSD commonly stores third-party service scripts and related local configuration under `/usr/local/etc`, which is why the `shopanda_web` example uses `/usr/local/etc/rc.d/shopanda_web` and `/usr/local/etc/shopanda.env` even though the working directory remains `/srv/shopanda`. On Linux, the matching examples use `/etc/shopanda/shopanda.env` with the same working-directory layout.

Set the service flags in `/etc/rc.conf`:

```sh
shopanda_web_enable="YES"
shopanda_web_user="shopanda"
```

Save this as `/usr/local/etc/rc.d/shopanda_web`:

```sh
#!/bin/sh

# PROVIDE: shopanda_web
# REQUIRE: LOGIN postgresql
# KEYWORD: shutdown

. /etc/rc.subr

name="shopanda_web"
rcvar="${name}_enable"

: ${shopanda_web_enable:="NO"}
: ${shopanda_web_user:="shopanda"}

pidfile="/var/run/${name}.pid"
procname="/usr/sbin/daemon"
command="/usr/sbin/daemon"
command_args="-f -P ${pidfile} -u ${shopanda_web_user} /bin/sh -c 'cd /srv/shopanda && set -a && . /usr/local/etc/shopanda.env && set +a && exec /srv/shopanda/shopanda serve'"

load_rc_config "$name"
run_rc_command "$1"
```

Then enable and start it:

```sh
sudo service shopanda_web enable
sudo service shopanda_web start
sudo service shopanda_web status
sudo tail -f /var/log/messages
```

For `worker` and `scheduler`, duplicate the script as `shopanda_worker` and `shopanda_scheduler` and change only the service name and final Shopanda command.

## Configure TLS And HTTPS

### Caddy

Use Caddy when you want the simplest automatic TLS setup.

```caddyfile
shop.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### Nginx

Use Nginx when you already standardize on it for the rest of your infrastructure.

```nginx
server {
    listen 80;
    server_name shop.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Pair Nginx with Let's Encrypt or your normal certificate automation.

## Operate PostgreSQL Safely

### Set up the database

Requirements:

- PostgreSQL 15 or newer for migration 138 and later. Upgrade older database servers before running migrations. The deployment examples use PostgreSQL 17.
- a dedicated application database
- a dedicated application user
- network access from the Shopanda processes to PostgreSQL

Use either individual DB environment variables or `DATABASE_URL`.

### Consider connection pooling

For larger deployments, place PgBouncer between Shopanda and PostgreSQL, especially when running multiple web and worker instances.

If PgBouncer runs in transaction-pooling mode (the common mode for this topology), set `database.query_exec_mode: exec` (or `SHOPANDA_DATABASE_QUERY_EXEC_MODE=exec`). Shopanda's driver (pgx) otherwise defaults to server-side prepared statement caching, which does not survive transaction pooling and surfaces as `prepared statement "..." already exists` / `does not exist` errors under load. Leave this unset for a direct connection to PostgreSQL — it disables a real performance optimization and should only be set when a transaction-pooling proxy is actually in front of the database.

Plugin-owned schema (Phase 13 `migrate.RunPluginFS`) applies **one transaction per pending file**, each taking `pg_advisory_xact_lock` (lock **key** is per plugin; acquired for that file’s transaction only). That works with PgBouncer transaction pooling and preserves intentional lock-splitting across files (e.g. B2B `003` / `004`). Plugin SQL must be valid inside a transaction block: `RunPluginFS` **rejects** top-level `BEGIN`/`COMMIT`/`END`/`ROLLBACK`/`START TRANSACTION` and `CONCURRENTLY` DDL at load time. plpgsql `BEGIN` inside `$$` … `$$` is fine. B2B `Init` waits **5 minutes per file for the lock only** (same as `DefaultPluginLockWait`; DDL is not wall-clock capped); when `serve` and `worker` start together, one peer may restart while the other finishes a long first-boot migration — that is expected, and the holder is healthy. During a rolling deploy on an empty DB, avoid running an old `RunFS` B2B binary and a new `RunPluginFS` binary against the same fresh schema at once (both may attempt `001`). Core `migrations/` still apply one file per transaction via `migrate.Run` / `app migrate`. See RUNBOOK for B2B version-key reset and lock-wait behaviour.

### Back up the database

Simple logical backup:

```bash
pg_dump "$DATABASE_URL" > shopanda-$(date +%F).sql
```

Restore example:

```bash
psql "$DATABASE_URL" < shopanda-2026-04-22.sql
```

### Back up media files

If you use local media storage, back up the media path as well:

```bash
tar -czf shopanda-media-$(date +%F).tar.gz ./var/media
```

If you use S3-compatible storage, rely on bucket-level lifecycle and backup policies instead.

### Migration filename policy

`app migrate` / `setup` apply core SQL under `migrations/`, then every `plugin.Migrator` FS from the compile-time plugin set (no `Init`, no broker/Redis requirement). Boot `InitAllContext` on `serve` / worker / scheduler applies the same specs before each plugin `Init`; a Migrator or `depends_on` failure stops those processes (and every other `InitAll` caller via `InitSummaryError`). SIGTERM during boot wiring exits with `boot interrupted`. Short-lived CLIs use verify mode (pending versions → "run app migrate"). Keys are `plugin:{name}:{basename}`. Do **not** rename recorded plugin basenames.

Migrations under `migrations/` are plain, forward-only SQL files applied in filename order — there is no golang-migrate/goose (or similar) tool and **no down migrations**. Rollback means **restore from a backup** (see above), not reversing a migration.

Naming rule, enforced by a CI unit test (`internal/platform/migrate` — runs in `CI / unit`, no database required):

- every `*.sql` file must match `^([0-9]+)_.*\.sql$` — a numeric prefix, then `_`, then a description
- every numeric prefix must use the **same digit width** as the rest (currently 3 digits, e.g. `064_`) — migrations are applied in plain lexicographic filename order, so a mismatched width (e.g. `64_` next to `065_`) sorts and runs out of numeric order
- numeric prefixes are normalized as integers (leading zeros stripped: `007` and `7` collide) and must be **unique** across all files
- one historical exception is allowlisted by exact filename: `025_add_cart_merged_guest_id.sql` and `025_create_invoices.sql` both predate this check and share prefix `25`
- **never rename or delete** either of those two files — their filenames are recorded verbatim in every deployed `schema_migrations` table; renaming desyncs tracking and makes Shopanda re-attempt (and fail) an already-applied migration
- do **not** add new allowlist entries to resolve a new collision — renumber the new migration file instead; the check fails the build if a new file reuses an existing prefix, if an allowlisted filename is renamed/removed, or if a third file is added at an allowlisted prefix

## Catalog visibility enforcement

`catalog.visibility.enforce` (env `SHOPANDA_CATALOG_VISIBILITY_ENFORCE`) defaults to **false**. Leaving it off is the safe upgrade path after Phase 12 Track B migrations: existing products stay discoverable under mode=`auto` until you explicitly opt into AutoBasis gates. Enabling it also gates cart add/quantity-increase, guest-cart claim (blocked lines are dropped), and checkout on the `Purchasable` axis (PR-1058), so out-of-stock or unpriced products stop being sellable. See [RUNBOOK — Catalog visibility enforcement](../../RUNBOOK.md#catalog-visibility-enforcement-pr-1057) before flipping it on in production.

### Downloadable grant defaults (PR-1075)

When an order is paid, downloadable lines receive `DownloadGrant` rows. Global defaults:

| YAML | Env | Default |
| --- | --- | --- |
| `catalog.downloadable.default_expiry` | `SHOPANDA_CATALOG_DOWNLOADABLE_DEFAULT_EXPIRY` | `720h` (30 days) |
| `catalog.downloadable.default_download_limit` | `SHOPANDA_CATALOG_DOWNLOADABLE_DEFAULT_LIMIT` | `5` |

`default_expiry` is a Go duration string. Per-product overrides are rows in `downloadable_grant_settings` (admin editor is PR-1078; CSV is `import:downloadable-grant-settings` / `export:downloadable-grant-settings`). Delivery HTTP is PR-1077.

Migration `123_delete_nondownloadable_grant_settings.sql` deletes an override stored on a product that is not downloadable. Run it only after every serving process rejects a non-downloadable grant-settings `PUT`. Stop the previous `serve` and `worker` processes, then run `migrate`, then start this release. A previous process still running can insert a row after that `DELETE`. A rolling restart that migrates on the first new process is too early.

## Prices include tax (PR-1913g)

From this release the Settings → Tax "Prices include tax" setting (`tax.included`) decides whether checkout adds VAT on top or takes it out of the entered price, and with nothing stored it is **on**. Migration `159_pin_existing_stores_tax_exclusive.sql` stores `false` for every existing store that has no value of its own, so their prices do not change. Run `migrate` **before** this release serves traffic: a new process running before migration 159 prices existing stores tax-inclusive. Stop the previous `serve` and `worker`, run `migrate`, then start this release. After the upgrade, tell merchants whose prices are gross to tick the setting per store. Fresh installs need nothing: their first store has no stored value and prices tax-inclusive.

## Product page price with VAT (PR-1913d)

From this release the storefront product page always shows the price with VAT. A store with "Prices include tax" off (every store that existed before PR-1913g, unless the merchant ticked it) now shows the entered price plus VAT on the product page, in the Omnibus 30-day line and in JSON-LD, where it showed the net price before. Checkout amounts do not change. From PR-1913h product cards (category, search, recommendations) show the same gross price and the rate note; from PR-1913i the cart, mini cart and checkout show gross lines and, with a tax display switch on (the rate switch is on by default), a Net / VAT per rate / products total breakdown. Amounts charged do not change. The new switches (`tax.display_tax_rate`, on when unset; `tax.display_net_price`, `tax.display_tax_amount`) are admin settings stored in the database: no migration and no config file or env change. With full-page cache on, clear `fpc:` once after the upgrade so cached product pages pick up the new price and note; later tax settings saves purge them on their own.

## Product tax class (PR-1913e)

Migration `160_add_product_tax_class.sql` adds a nullable `products.tax_class` column, with a CHECK that allows only `standard`, `reduced`, `zero` and `digital`. Existing products get NULL, which means the shop default, so no price changes. The change is additive. Still, run `migrate` before this release serves traffic, because the new product queries read the column. No config key and no env change. With full-page cache on, clear `fpc:` after setting classes on many products, so cached pages and cards show the new rates.

## Search Index Maintenance

### Meilisearch: full reindex after upgrading past PR-1955

Before PR-1955, Meilisearch product documents were written with `price` 0 and `in_stock` false, so an "in stock" filter hid every product and price filters and sorting did nothing. Documents now carry the same price and stock the Postgres driver shows: price in the **default store's** currency (that store's price before the global one; any currency when no store is default) and `in_stock` from sellable stock (`stock.quantity > 0`, holds already subtracted) or the dynamic-bundle rule. With `search.engine: meilisearch`, run one full `search:reindex` after upgrading. Admin price edits and stock changes (admin, checkout holds, stock import/sync) reindex the product on their own. Two cases do **not**: `import:prices` (it publishes no events, to avoid one reindex job per row) and changing the default store or its currency. Run a full `search:reindex` after either. One index holds one price per product; per-store prices in Meilisearch are not supported.

### Meilisearch: full reindex required after upgrading past PR-1037

PR-1037 changed the indexed product document's category field from a
single `category_id` to a `category_ids` array, and added a second
Meilisearch index (`search.meilisearch.categories_index`, default
`categories`) for category documents. Deployments using
`search.engine: postgres` need **no product-document backfill and no full
product reindex** — the Postgres backend never stored category data on
the product document (category filtering is a live join), so the
`category_id` → `category_ids` rename has nothing to migrate there.
Standard database migrations still apply to every deployment regardless
of `search.engine`, including `072_add_categories_search_vector.sql`
(adds `categories.search_vector` + trigger, needed before Postgres can
index category documents at all) — these run automatically as part of
the normal `shopanda migrate` / setup step, not as a separate action.

Deployments using `search.engine: meilisearch` must, after upgrading:

1. Set `search.meilisearch.categories_index` (or
   `SHOPANDA_SEARCH_MEILI_CATEGORIES_INDEX`) — it defaults to `categories`
   if unset, but the index still needs the app to start once with the new
   version so its settings get configured.
2. Run a full product reindex (`search:reindex` with a full scan, or the
   admin API's "reindex all" action) so every product document is
   rewritten with `category_ids` instead of the now-unused `category_id` —
   existing documents keep their stale `category_id` field until
   re-indexed; Meilisearch does not migrate a changed document shape on
   its own.
3. Existing categories are not automatically indexed — trigger indexing
   for each one (e.g. by saving it once through the admin API, which
   publishes the category event this PR wires up) if you want existing
   categories searchable immediately, rather than waiting for the next
   edit.

### Meilisearch / search visibility schema (PR-1079)

PR-1079 adds denormalized visibility axes (`visible_in_catalog`,
`visible_in_search`, `visible_individually`, `purchasable`), `type`, and
`status` to the search index, and storefront Search/Suggest apply
`visible_in_*` filters **only when** `catalog.visibility.enforce` is on.

**Postgres vs Meili fail-open mismatch (read carefully):**

| Backend | Pre-reindex behavior |
| --- | --- |
| **Postgres** | Migration `110` adds `search_visible_*` / `search_purchasable` with `DEFAULT true` — unreindexed rows still match `= true` filters (fail-open). |
| **Meilisearch** | Existing documents lack the new attributes (visibility bools **and** often `status`). A strict `visible_in_search = true` or `status = "active"` would hide **every** unreindexed hit. Engines therefore filter with `(attr = true OR attr NOT EXISTS)` and `(status = "active" OR status NOT EXISTS)` so missing attrs fail open until reindex writes real values. `status` stays filterable. |

**Ordered deploy (required for Meili + enforce):**

1. **Migrate** — apply `110_add_products_search_visibility.sql` (and restart so Meili index settings pick up new filterables via `meili.New`).
2. **Full reindex** — `search:reindex` (or admin reindex-all) so every product document has `type`, `status`, and the four visibility bools. Prefer a low-write window.
3. **Enable filters** — only then set `catalog.visibility.enforce: true` / `SHOPANDA_CATALOG_VISIBILITY_ENFORCE=true`. Enforce is what attaches `visible_in_search` / `visible_in_catalog` to storefront Search/Suggest/HTML listings.

Do **not** flip enforce on before the Meili reindex completes: post-filter still fail-closes against live facts, but Total/Facets stay wrong until the index is current. Postgres-only deployments still need the reindex so denormalized columns leave the `DEFAULT true` placeholder for hidden products.

**Ongoing reindex (until PR-1080):** An initial deploy reindex is **not** enough. Until PR-1080 adds on-save reindex triggers for visibility-affecting changes, run a **full** `search:reindex` (or admin reindex-all) after any bulk or admin change that alters visibility axes, type, or status. Stale indexed visibility leaves Search/Suggest hits, `total`, and facets incorrect even when storefront post-filters drop bad product rows.

## Monitor The Deployment

### Health checks

Distinguish **liveness** from **readiness**:

| Probe | Endpoint | Meaning |
| --- | --- | --- |
| Liveness | `GET`/`HEAD` `/healthz` | Process is up (static 200, `Cache-Control: no-store`). Docker image `HEALTHCHECK` uses this. Mounted outside store/auth middleware. |
| Readiness | `GET`/`HEAD` `/readyz` | Database ping succeeds within ~2s → 200; else **503**. Dedicated **in-process** per-IP rate limit (defaults: same as `rate_limit.default`; never Redis — protects this instance's DB pool). Prefer restricting probe exposure via network policy / internal listener — do not leave an unauthenticated DB-ping endpoint fully public without a gateway. |

```bash
curl -f http://127.0.0.1:8080/healthz
curl -f http://127.0.0.1:8080/readyz
```

Do **not** point the container `HEALTHCHECK` at `/readyz` — a temporary DB blip would restart the process instead of only stopping new traffic.

### Logs

Structured JSON logs are the default:

- set `SHOPANDA_LOG_FORMAT=json` for machine-readable logs
- set `SHOPANDA_LOG_LEVEL` appropriately for the environment

This makes Shopanda suitable for log aggregation systems such as Loki, Datadog, ELK, or platform-native logging.

### Operator checks after deploy

After every deploy, verify:

1. `/healthz` returns success (liveness).
2. `/readyz` returns success (DB reachable).
3. `/docs` opens.
4. `/admin` loads.
5. a worker is running if you depend on async email or jobs.
6. a scheduler is running if you depend on recurring tasks.

## Related Guides

- [Merchant Guide](MERCHANT.md)
- [README](../../README.md)
- [Configuration Reference](../../configs/config.example.yaml)