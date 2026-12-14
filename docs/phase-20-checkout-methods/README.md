# Phase 20 — Payment and shipping methods in admin

Merchants manage payment and shipping methods in the admin, Magento-style: a list of shipping methods and a list of payment methods, each with an on/off switch, title, sort order, allowed countries, min/max order total, and method-specific fields (for example the flat-rate amount or manual-payment instructions), with store scope. Checkout follows these settings. Plugins declare method settings through an explicit schema and can add their own methods, including async payments settled by their own webhook.

- Design (approved 2026-12-05): [`DESIGN.md`](DESIGN.md)
- Implementation plan, per PR: [`PLAN.md`](PLAN.md)
- Order and status: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**Active.** PR-2000–2009 are done: method settings storage, open method codes, schema registration, checkout following shipping and payment settings, the admin API and screens, and plugin methods through `pkg/pluginsdk` (incl. async payments). PR-2010 adds free shipping and a per-item flat rate. PR-2011 adds shipping by weight, priced from the shipping zones' rate tiers. All planned PRs are done; follow-up candidates are listed at the end of `PLAN.md` (store pickup, encrypted secrets, manual instructions in the order email). Phase 19 (correctness) runs in parallel; this phase does not edit its docs.
