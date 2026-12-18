# Phase 19 — Correctness fixes

A December 2026 audit found that the checkout-to-payment path loses money and stock: orders never reach `paid`, sold stock returns to the shelf, discounts and shipping are not charged correctly, and a resubmitted checkout makes a second order. It also found refund, access-control and background-job defects.

This phase fixes them. It does not add merchant features.

- Findings: [`AUDIT.md`](AUDIT.md)
- Tracks, decisions and order: [`ROADMAP.md`](ROADMAP.md)
- PR specs: [`prs/`](prs/)

## Status

**Track G open.** Tracks A–F fix every audit finding except F39 and F40 (deferred). Track G's first batch (pain points, PR-1966–1999) is done; the 2026-12-16 batch (PR-1905–1908, PR-1918, PR-1947, PR-1948, PR-1948b, PR-1948c, PR-1957, PR-1957b, PR-1958, PR-1972b, PR-1972c, PR-1997b, PR-1918b, PR-1960b, PR-1960c, PR-1962b, PR-1962c, PR-1962c2, PR-1962c3, PR-1982b, PR-1982c, PR-1982d, PR-1983b, PR-1983c, PR-1983d, PR-1913b, PR-1913c, PR-1913d, PR-1913e, PR-1913f, PR-1913g, PR-1913h, PR-1913i, PR-1913j, PR-1906b, PR-1906c, PR-1906c2, PR-1906d, PR-1918i, PR-1918i2, PR-1906e, PR-1906f, PR-1971b: admin controls, message colours, product grid picker, select and enum options, SKU in the product list, paged Bulk Prices and Inventory with one Save, customer list with batch status and verification, the grid standard for every admin list, CMS HTML allow-list and rich text editor, SVG uploads and product PDF documents, in-stock filter, untracked stock, tax-inclusive prices, tax classes per store and product, storefront tax display (product page, cards, cart), links in admin hints, cache clear pickers, merchant wording, a usable audit log, note spacing and Extension Fields help, one place for store details, one current sidebar entry) is planned; PR-1960b, PR-1913b, PR-1913c, PR-1913f, PR-1913g, PR-1913d, PR-1913h, PR-1913i, PR-1913e, PR-1913j, PR-1906, PR-1906b, PR-1906d, PR-1906e, PR-1906f, PR-1907, PR-1905, PR-1908, PR-1958, PR-1971b, PR-1918, PR-1947, PR-1972b, PR-1972c, PR-1997b, PR-1918h, PR-1918c, PR-1918c2, PR-1918d, PR-1918d2, PR-1918d3, PR-1918e, PR-1918e2, PR-1918e3, PR-1918f, PR-1918f2, PR-1918f3, PR-1918g, PR-1918g2, PR-1918g3, PR-1918i, PR-1918i2, PR-1906c, PR-1906c2, PR-1962b, PR-1962c, PR-1962c2, PR-1962c3, PR-1982b, PR-1982c, PR-1982d, PR-1983b, PR-1983c, PR-1983d, PR-1948, PR-1948b, PR-1948c, PR-1957, PR-1957b and PR-1960c are done. PR-1960–1965, PR-1973 and PR-1989 are done and are not audit findings. Gaps the PR specs left open, F39 and F40 are tracked in Phase 21 (`docs/phase-21-follow-ups/`, PR-2100).

## Relationship

| Phase | Focus | Status |
| --- | --- | --- |
| Phase 10 | Platform excellence (audit-driven hardening) | Shipped |
| Phase 18 | Vouchers | Shipped |
| **Phase 19** | Correctness fixes from the 2026-12 audit | Track G open |
| Phase 21 | Follow-ups from Phases 19 and 20 | Planned |
