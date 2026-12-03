# Phase 12 PR Specs

| PR | Track | Status | Spec |
| --- | --- | --- | --- |
| PR-1048 | — | done | [Allow zero-price products](PR-1048.md) |
| PR-1049 | A | done | [`Type` field + migration](PR-1049.md) |
| PR-1050 | A | done | [Type-driven shipping/tax requirements](PR-1050.md) |
| PR-1051 | A | done | [Admin API type field support](PR-1051.md) |
| PR-1052 | A | done | [CSV import/export: type field](PR-1052.md) |
| PR-1053 | A | done | [Admin GUI: type selector + type-specific sections](PR-1053.md) |
| PR-1054 | B | done | [Enforce `Status = active` in core read paths](PR-1054.md) |
| PR-1055 | B | done | [Four-axis visibility model](PR-1055.md) |
| PR-1056 | B | done | [Admin vs. public/storefront API split](PR-1056.md) |
| PR-1057 | B | done | [Enforce visibility in storefront read paths](PR-1057.md) |
| PR-1058 | B | done | [Cart/checkout purchasability gate + hook point](PR-1058.md) |
| PR-1059 | B | done | [Visibility admin GUI](PR-1059.md) |
| PR-1060 | C | done | [Bundle domain model](PR-1060.md) |
| PR-1061 | C | done | [Grouped domain model](PR-1061.md) |
| PR-1062 | C | done | [Bundle/grouped pricing rollup](PR-1062.md) |
| PR-1063 | C | done | [Stock rollup per type](PR-1063.md) |
| PR-1064 | C | done | [Order line explosion + returns integration](PR-1064.md) |
| PR-1065 | C | done | [Omnibus catalog history for kits](PR-1065.md) |
| PR-1066 | C | done | [Bundle/grouped admin API + CSV + GUI](PR-1066.md) |
| PR-1067 | D | done | [`LinkedProduct` catalog eligibility](PR-1067.md) |
| PR-1068 | D | done | [`RequiresLinkedParent` purchasability gate](PR-1068.md) |
| PR-1069 | D | done | [`ProductAssignment` instance domain](PR-1069.md) |
| PR-1070 | D | done | [Assignment flow: cart-time + post-purchase](PR-1070.md) |
| PR-1071 | D | done | [Admin API for assignment](PR-1071.md) |
| PR-1072 | D | done | [Returns integration for assigned children](PR-1072.md) |
| PR-1073 | D | done | [CSV import/export + admin GUI](PR-1073.md) |
| PR-1074 | E | done | [`Downloadable` type + file asset attachment](PR-1074.md) |
| PR-1075 | E | done | [`DownloadGrant` domain](PR-1075.md) |
| PR-1076 | E | done | [Tax class seam + digital rate-table wiring](PR-1076.md) |
| PR-1077 | E | done | [Storefront download delivery endpoint](PR-1077.md) |
| PR-1078 | E | done | [Admin API + CSV + GUI for downloadable management](PR-1078.md) |
| PR-1079 | F | done | [Search index schema extension](PR-1079.md) |
| PR-1080 | F | done | [On-save reindex trigger generalization](PR-1080.md) |
| PR-1081 | F | done | [CSV visibility columns + Phase 12 consistency tests](PR-1081.md) |
| PR-1082 | F | done | [GraphQL read parity](PR-1082.md) |
| PR-1083 | F | done | [RUNBOOK.md + admin GUI consolidation pass](PR-1083.md) |
| PR-1084 | — | done | [Public catalog price and availability](PR-1084.md) |
| PR-1085 | — | done | [Default PDP linked-parent stamp](PR-1085.md) |
| PR-1086 | — | done | [Downloadable grant settings CSV](PR-1086.md) |
| PR-1087 | — | done | [Bundle leaf linked-parent stamp](PR-1087.md) |
| PR-1088 | — | done | [Configurable options](PR-1088.md) |
| PR-1089 | — | done | [Mirror a standard tax rate into digital](PR-1089.md) |
| PR-1090 | — | done | [Tax an unexploded downloadable bundle as digital](PR-1090.md) |
| PR-1091 | — | done | [Tax settings screen](PR-1091.md) |
| PR-1092 | — | planned | [Tax-domain sign-off (not a code change)](PR-1092.md) |
| PR-1093 | — | done | [Tax an exploded downloadable bundle](PR-1093.md) |
| PR-1094 | — | done | [Configurable variant binding and storefront selector](PR-1094.md) |
| PR-1095 | — | done | [Close the assignment-CSV follow-up](PR-1095.md) |
| PR-1096 | — | in progress | [Per-ticket choice on an exploded kit](PR-1096.md) |
| PR-1097 | — | in progress | [Purge the kit page cache after bundle-component CSV](PR-1097.md) |

Roadmap: [`../ROADMAP.md`](../ROADMAP.md)

**Ordering rule:** PR-1048 ships standalone, first. Track A (PR-1049–1053) before everything else — `Type` is referenced by every later track. Track B (PR-1054–1059) before Tracks C/D/E — bundle, linked-child, and downloadable salability rules are all built on `Purchasable`. Tracks C, D, and E have no dependency on each other. Track F (PR-1079–1083) depends on C/D/E being substantially complete and on Phase 11 Track B (search indexing) already having shipped.

Continues Phase 11's PR numbering as originally planned (highest prior at draft time: PR-1047). **Collision:** Phase 11 later shipped its own PR-1048 / PR-1049 under `docs/phase-11-jobs-search-cache/prs/` for different work. Phase 12 roadmap ids stay as written; disambiguate by phase folder. Consider renumbering Track A+ before implementing PR-1049.
