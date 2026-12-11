# Phase 20 — Payment and shipping methods in admin

Merchants manage payment and shipping methods in the admin, Magento-style: a list of shipping methods and a list of payment methods, each with an on/off switch, title, sort order, allowed countries, min/max order total, and method-specific fields (for example the flat-rate amount or manual-payment instructions), with store scope. Checkout follows these settings. Plugins declare method settings through an explicit schema and can add their own methods, including async payments settled by their own webhook.

- Design (approved 2026-12-05): [`DESIGN.md`](DESIGN.md)
- Implementation plan, per PR: [`PLAN.md`](PLAN.md)
- Order and status: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**Active.** PR-2000 introduces method settings storage. PR-2001 opens shipping and payment method codes. PR-2002 adds explicit schema registration. PR-2003 applies shipping settings at checkout. PR-2004 does the same for payment settings. Phase 19 (correctness) runs in parallel; this phase does not edit its docs.
