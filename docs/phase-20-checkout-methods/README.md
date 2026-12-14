# Phase 20 — Payment and shipping methods in admin

Merchants manage payment and shipping methods in the admin, Magento-style: a list of shipping methods and a list of payment methods, each with an on/off switch, title, sort order, allowed countries, min/max order total, and method-specific fields (for example the flat-rate amount or manual-payment instructions), with store scope. Checkout follows these settings. Plugins declare method settings through an explicit schema and can add their own methods, including async payments settled by their own webhook.

- Design (approved 2026-12-05): [`DESIGN.md`](DESIGN.md)
- Implementation plan, per PR: [`PLAN.md`](PLAN.md)
- Order and status: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**Done.** PR-2000–2011: method settings storage, open method codes, schema registration, checkout following shipping and payment settings, the admin API and screens, plugin methods through `pkg/pluginsdk` (incl. async payments), free shipping and per-item flat rate, and shipping by weight from the shipping zones' rate tiers. Follow-ups (pending plugin payments that never settle, manual instructions in the order email, store pickup, encrypted secrets) are tracked in Phase 21 (`docs/phase-21-follow-ups/`, PR-2100).
