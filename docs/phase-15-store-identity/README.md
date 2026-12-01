# Phase 15 — Store identity & appearance

Give a merchant Magento-like store information (legal identity, addresses, tax IDs, contact emails) and a WordPress-like Appearance area (activate a theme, upload a logo, set title/tagline) plus an admin editor for transactional email templates. No SSH, no YAML, no theme fork for a logo.

## Why this phase

Phase 6 shipped a working admin. Phase 14 finished theme packaging (`theme:init`, inheritance, headless). A merchant can now set seller identity, branding, and the overridable transactional emails from admin:

| Surface | Current behavior |
| --- | --- |
| Store address | Four roles: general, invoice, shipping origin, returns. Invoice reads fall back to general. Returns reads fall back to shipping origin, then general |
| Tax IDs | `{type, value}` rows. Core catalog plus `RegisterTaxIdentifierType`. Imprint-public types render in the footer |
| Contact emails | General, sales, and support on Store Information. SMTP From stays the envelope sender |
| Phone / legal name | Store Information |
| Invoice PDF | Seller block from identity and the invoice address |
| Email templates | Editor for `order_confirmed`, `order_shipped`, `invoice_created`, `cart_recovery`, always on the default store. Password reset, claim, and voucher stay file or builtin |
| Themes | Appearance activates a child of `frontend.themes_dir`. `frontend.theme_path` is the fallback. This process reloads only when the activated store is the default store |
| Logo / tagline | Site Identity title, tagline, logo, and favicon. An empty title keeps the store name. Legal pages are seeded inactive (PR-1230). The footer renders the menu and identity (PR-1231) |

This phase closes that merchant-presence gap. It does **not** add Magento layout XML, a WordPress customizer iframe, or a country-specific plugin pack.

## Design principles

- **Registry, not country columns.** Tax IDs are `{type, value}` rows. Core ships a catalog of types (NIP, EU VAT, EIN, …) with country applicability. Plugins register more. Admin shows types for the store country plus “add other.”
- **Address roles, not one blob.** Four Magento-like roles: `general`, `invoice`, `shipping_origin`, `returns`. Structured fields (line, city, region, postcode, country).
- **Identity ≠ branding.** Store Information is legal/contact. Appearance → Site Identity is title, tagline, logo, favicon.
- **Filesystem stays the theme source.** Admin activates a discovered directory. `frontend.theme_path` remains the deploy fallback.
- **Email resolution stays `DB → file → builtin`.** A locale row wins, then the empty-locale row, then the file. A render error on a DB body fails the send.
- **Reuse media, CMS, and SMTP.** Logo upload goes through the existing media library. Legal pages are seeded CMS pages. SMTP From stays the envelope sender.
- **One PR = one responsibility**, reviewable in ~10–20 minutes.

See [`ROADMAP.md`](ROADMAP.md), [`specs/`](specs/), and [`prs/`](prs/).

## Status

**Shipped** (PR-1200–1240). Independent of Phase 12 catalog work and Phase 13 plugin runtime. Do not start a merchant site without Track A (identity on invoices) at minimum.

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 2 | File email templates + `EmailData` | Shipped — file loader is wired in `cmd/`; the admin editor is this phase |
| Phase 5 | EU compliance flags (Omnibus / WEEE / EPR / GPSR / OSS) | Shipped — stays separate from seller tax IDs |
| Phase 6 | Merchant-complete admin | Shipped — email editor backlog is this phase |
| Phase 7 Track F / 14 | Theme inheritance, slots, `theme:init`, headless | Shipped — Appearance activate is this phase |
| **Phase 15** | Store identity, email template admin, Appearance | **Shipped** (PR-1200–1240) |
