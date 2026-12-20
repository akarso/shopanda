# Commercial Licensing

> **Draft.** This describes the intended product split. It is not a price list and **not legal advice**. Final terms will be published before paid sales.

Shopanda uses an **open core** model:

- **Open core (GPL v3).** A complete store for a direct-to-consumer shop: everything in this repository outside `plugins/b2b/`.
- **Paid modules (commercial licence).** Optional plugins that add a whole way of selling (to companies, by subscription) or a whole operation (a warehouse, an ERP). Each module is licensed on its own.

**Principle:** if a small direct-to-consumer shop needs it to sell, it stays free. A module is paid when it serves a business model or an operation that most small shops do not have.

---

## Editions

| Edition | Audience | Licence | Source |
| --- | --- | --- | --- |
| **Shopanda (open core)** | D2C merchants, developers, agencies | [GPL v3](../LICENSE) | This repository, outside `plugins/b2b/` |
| **Shopanda + modules** | Merchants who need one or more paid modules | Commercial, per module | `plugins/b2b/` in this repository today; new modules may live in private repositories |

Modules run in the **same binary** as the open core and are switched on by config and licence key. There is no separate fork.

---

## What stays open (always)

- Catalog, cart, checkout (guest and account), orders, inventory, promotions, vouchers and coupons
- **Store credit**, and gift cards (planned)
- **Simple customer segments** (a VIP or staff discount, a newsletter offer). See [Open questions](#open-questions).
- **Saved payment methods** in the payment plugins (planned), so a shopper does not type the card again
- **Stock in more than one location** (planned), so a shop with a shop floor and a back room can sell from both
- Multi-store with store-scoped pricing and tax
- SSR storefront, admin, REST API, CSV import and export
- Core plugins: Meilisearch, Redis, RabbitMQ, Kafka, SQS, Stripe, manual payment, S3
- Reviews, back-in-stock alerts, returns (RMA), invoices, payment ledger, navigation builder, content blocks
- GDPR consent, data export and delete, price history, EU compliance baseline (Omnibus, WEEE, EPR, GPSR)
- Multi-admin users with roles, MFA, audit export, shipping zones, internationalisation

The items marked *planned* are core ports that paid modules build on (see [Modules](#modules)). They ship in the open core because a small shop needs them as well.

---

## Modules

Each module is a plugin. It uses only the public plugin SDK, and it needs a licence key of its own.

### B2B

For merchants who sell to companies.

| Feature | Status |
| --- | --- |
| Customer groups | Done (PR-500) |
| Group price lists (contract and tier prices) | Done (PR-501) |
| Company accounts with roles (buyer, approver, finance) | Planned |
| Quotes / RFQ → order | Planned |
| Purchase order number, payment on account, net terms, credit limit | Planned |
| Order approval before submit | Planned |
| Catalog per company: hidden SKUs, minimum order quantity, prices only after login | Planned |
| Quick order by SKU or CSV upload; reorder from a past order | Planned |
| Sales rep ordering on behalf of a customer | Planned |
| Promotion conditions on customer groups | Planned. Today rules have no group condition. |

### Subscriptions

Recurring orders and payments: coffee, cosmetics, pet food, boxes.

- Subscription plans on a product: interval, discount, minimum number of cycles
- The shopper can skip, pause, swap a product, change the date or cancel
- Off-session charges on the saved payment method
- Dunning: retries and reminders after a failed charge, then pause or cancel
- Admin: list of subscriptions, upcoming renewals, failed charges

**Core needs first:** saved payment methods and off-session charges in the payment port.

### Loyalty

- Points for orders and actions (review, sign-up, birthday)
- Tiers with their own benefits
- Referral codes and rewards
- Points paid out as store credit or vouchers, so the reward lands in a free core feature

**Core needs first:** nothing new. Loyalty builds on order events, store credit and vouchers.

### WMS (warehouse)

For merchants who run their own warehouse.

- Bin locations
- Pick lists, packing, shipping labels
- Barcode scanning
- Goods receipt against a supplier delivery
- Stocktakes and adjustments with a reason
- Transfers between locations

**Core needs first:** stock per location, with orders reserving from a chosen location. Today each variant has one stock level. This is the largest module; it ships after the others.

### Connectors

Ready-made integrations, licensed one by one:

- ERP and accounting systems
- Marketplaces
- Carriers beyond the core shipping methods

These are not limited to B2B: many D2C shops need an accounting or a marketplace connector.

### Support and hosting

Paid support with response times and a hosted edition (licence plus operations) are planned. They are separate from the module licences.

---

## How licensing works (technical)

1. Build or run the standard Shopanda binary.
2. Enable the module in config:

   ```yaml
   plugins:
     b2b:
       enabled: true
       license_key: "YOUR-KEY"
   ```

   Or via environment:

   ```env
   SHOPANDA_PLUGINS_B2B_ENABLED=true
   SHOPANDA_PLUGINS_B2B_LICENSE_KEY=YOUR-KEY
   ```

3. On startup the module validates its key during `Init`.
4. Invalid or missing key: the module fails init and **the open core keeps running**.
5. Valid key: the module registers its routes, permissions and pipeline steps.

New modules follow the same pattern under `plugins.<module>`.

### Development keys (stub)

Until online validation ships, keys starting with `DEV-` (e.g. `DEV-local`) are accepted for local development. Production keys will be issued on purchase.

**Do not ship `DEV-` keys to production.**

The check is a licence gate, not copy protection: the B2B source is in this repository today. The model relies on merchants paying for a licence, updates and support, not on hiding code.

---

## Architecture rules

| Rule | Rationale |
| --- | --- |
| Module code lives only in its plugin (`plugins/b2b/` today) | A clear boundary for licensing |
| Modules import only `pkg/pluginsdk` and `pkg/extapi`, never `internal/*` | Enforced by `TestImportBoundary` |
| Core exposes **ports**; modules implement on them | No module types in `internal/domain` |
| No `if b2b` (or any module) branches in core | Keeps commercial logic out of the GPL tree |
| A port a module needs ships in the open core first, usable without the module | One-way dependency; free users get the port |
| The open core builds and passes CI without any licence key | Module PRs may depend on earlier core PRs, never the reverse |

---

## Pricing (product intent)

A **monthly fee per self-hosted deployment, per module**, with bundles for B2B plus Connectors. Exact prices, trials and support tiers will be announced before general availability.

Contact for early access and commercial terms: *(add your sales/contact address before launch)*.

---

## Open questions

To settle before paid sales:

1. **GPL and paid modules in one binary.** A proprietary module linked into a GPL v3 binary is a legal question. It works only if the project owns the copyright of the core (or has the right to relicense it). Get legal review, and decide between a module licensed under the GPL with a paid subscription for updates and support, and a proprietary module.
2. **Contributor agreement for the open core.** Without one, outside contributions to the core make point 1 harder. Today a contributor agreement is planned only for modules.
3. **Where modules live.** Keep `plugins/b2b/` in this repository, or move modules to private repositories once design partners sign up.
4. **Where simple segments end and B2B begins.** Proposed: a free segment is a customer tag usable in promotion rules; group price lists, company accounts and per-company catalogs stay B2B. Until this is decided, customer groups stay in the B2B module.

---

## Contributing

Contributions to the open core (GPL) are welcome under the project's contribution guidelines. Modules may accept contributions under a separate contributor agreement once commercial terms are final. Until then, treat `plugins/b2b/` as source-available scaffolding.

---

## FAQ

**Can I use the open core for free in production?**
Yes, under GPL v3. You must comply with its obligations (source offer, etc.).

**Can I fork and remove the modules?**
Yes. Every module is optional at runtime.

**Can I run a module without paying?**
No. Running a module without a valid licence is not permitted once commercial terms are in effect. `DEV-*` keys are for development only.

**Do I have to buy B2B to get subscriptions or loyalty?**
No. Each module is licensed on its own.

**Will modules move to a private repository?**
Possibly, after design partners and legal review. The plugin SDK and the core ports stay stable either way.

---

## Related docs

- [B2B plugin README](../plugins/b2b/README.md)
- [Plugin authoring (three tiers)](guides/DEVELOPER.md#three-tier-extension-model)
- [EU compliance](guides/COMPLIANCE_EU.md)
