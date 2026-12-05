# Design direction

Status: decisions recorded (PR-1301; D10–D14 in PR-1302). Opened 3 Dec 2026. D1–D9 answered the same day.

D1–D9 are answered below. Later PRs implement the token block. A new aesthetic choice still stops and gets appended here.

Swatches: [`../preview/index.html`](../preview/index.html). Findings that prompted the questions: [`DESIGN_AUDIT.md`](DESIGN_AUDIT.md).

| # | Decision | Options | Recommendation | Chosen |
| --- | --- | --- | --- | --- |
| D1 | Admin personality | A1 Neutral tool · A2 Warm, matches storefront · A3 Branded | A1 Neutral tool | **A1 Neutral tool** — 3 Dec 2026 |
| D2 | Storefront personality | S1 Refined clay · S2 Forest on the same paper · S3 Ink, no second color | S1 Refine the current warm editorial look | **S3 Ink** — 3 Dec 2026 |
| D3 | Admin base CSS | Keep Pico v2 and vendor it · Drop Pico for an own base layer | Keep Pico and vendor it | **Keep Pico, vendor it** — 3 Dec 2026 |
| D4 | Typography | T1 Current installed stack · T2 Newsreader display + system body · T3 Fraunces display + system body. Admin: system UI stack in every option | Admin system UI. Storefront: Newsreader (T2) + system body | **T2 Newsreader + Latin Extended** — 3 Dec 2026 |
| D5 | Accent | Admin `#0b5f86` from A1 · Storefront ink `#1a1814` from S3 | Lock both. No second storefront color | **Both locked** — 3 Dec 2026 |
| D6 | Admin density | Comfortable everywhere · Compact tables, comfortable forms | Compact tables, comfortable forms | **Compact tables, comfortable forms** — 3 Dec 2026 |
| D7 | Dark mode | None · Admin only · Admin and storefront | Admin only | **Admin and storefront** — 3 Dec 2026 |
| D8 | Icons | None · Small vendored sprite for nav and status | Small sprite | **Small Lucide subset** — 3 Dec 2026 |
| D9 | Accessibility target | Best effort · WCAG 2.2 AA for contrast, focus, and keyboard | WCAG 2.2 AA | **WCAG 2.2 AA** — 3 Dec 2026 |
| D10 | Admin control density | Pico defaults (~50px, 16px) · Compact controls 36px, 14px UI text | Compact controls | **Compact controls** — 5 Dec 2026 |
| D11 | Admin top bar | Solid accent bar · Light bar with a hairline | Light bar | **Light bar** — 5 Dec 2026 |
| D12 | Admin sidebar | Fixed 220px · Collapsible to an icon rail, groups collapsible | Collapsible rail + groups | **Collapsible rail + groups** — 5 Dec 2026 |
| D13 | Storefront structure | Bordered card per section, pill controls · Open sections, 4px controls, one-row header | Open sections | **Open sections** — 5 Dec 2026 |
| D14 | Demo imagery | Better placeholder now · Ship CC0 demo photos | Placeholder now; photos as a separate optional PR | **Placeholder now** — 5 Dec 2026 |

## Recorded answers

### D1 — Admin personality

**Chosen:** A1 Neutral tool. 3 Dec 2026.

The admin stays a cool gray work surface (`#f4f6f8` page, `#ffffff` panels, text `#1c2430`, muted `#526170`, accent `#0b5f86`). A2 and A3 were declined.

### D2 — Storefront personality

**Chosen:** S3 Ink. 3 Dec 2026. The maintainer picked this over the S1 recommendation.

The storefront has no second accent. Page `#f7f4ef`, panels `#fffcf8`, text and buttons `#1a1814`, muted `#5e584f`. White on the ink button is 17.73:1. Text on the paper is 16.16:1. Muted on the paper is 6.41:1. S1 and S2 were declined.

### D3 — Admin base CSS

**Chosen:** Keep Pico v2 and vendor it. 3 Dec 2026.

Pico stays the admin component base. The CDN link goes away; the stylesheet ships in the binary. A1 tokens map onto Pico’s variables. Dropping Pico was declined.

### D4 — Typography

**Chosen:** T2 Newsreader for storefront display, system UI for the admin, system sans for storefront body. 3 Dec 2026.

Every self-hosted file includes Latin Extended, at every weight that ships. Newsreader ships two weights, 400 and 600, each as a Latin file plus a Latin Extended file. The Latin file covers `ó` / `Ó`. The Latin Extended file covers `ą ć ę ł ń ś ź ż` and their capitals. Checked in the preview files: each Latin file is missing those eight letters; each extended file has them. Together the pair covers the Polish alphabet. Admin text and storefront body stay on the operating-system fonts, which already include those letters. T1 and T3 were declined.

### D5 — Accent

**Chosen:** both accents locked. 3 Dec 2026.

Admin primary is `#0b5f86` (white on it is 7.01:1). Storefront text and buttons are ink `#1a1814` (white on the button is 17.73:1). The storefront has no second accent color.

### D6 — Admin density

**Chosen:** compact tables, comfortable forms. 3 Dec 2026.

Lists (orders, products, and the other tables) use a tighter row height, type size, and cell padding. Forms, settings, and the product editor keep the looser field spacing. Comfortable spacing on tables was declined.

### D7 — Dark mode

**Chosen:** admin and storefront. 3 Dec 2026. The maintainer picked this over the admin-only recommendation.

Both surfaces get a dark scheme. Each follows `prefers-color-scheme: dark` and has a manual toggle. The admin toggle is stored in `localStorage`. The storefront toggle’s storage and placement are settled in PR-1326. Light stays the default when the system scheme is light and no toggle is set. Admin dark is PR-1315. Storefront dark is PR-1326.

### D8 — Icons

**Chosen:** a small vendored sprite. 3 Dec 2026.

Navigation and status only. A Lucide subset, ISC license, filed next to the asset with the license. No icon font. Buttons that already have a clear text label do not gain an icon. PR-1310 adds the admin sprite. Storefront use of the same subset lands with the header work in PR-1321.

### D9 — Accessibility target

**Chosen:** WCAG 2.2 AA. 3 Dec 2026.

The bar is contrast, visible focus, and keyboard use. Text 4.5:1. Large text and UI boundaries (borders, focus rings) 3:1. A visible `:focus-visible` ring. A keyboard path through navigation, lists, the product page, cart, and checkout. A screen-reader pass of every admin widget is a spot-check, not this bar.

### D10 — Admin control density

**Chosen:** compact controls. 5 Dec 2026. Changes D6: tables were already compact; forms keep their field spacing but not Pico’s control size.

UI text is `--font-size-sm` (14px): body, labels, tables, nav. Inputs, selects, and buttons are 36px tall (`--admin-control-height`), with a 28px small size for row actions. Field spacing stays `--space-4`. The page title is 1.375rem / 600. The page action sits in the title row, right-aligned; a back link becomes a breadcrumb above the title. Scope chips show only the exceptions (“Translatable”, “Store”); “Global” is the unmarked default.

`--pico-font-size` stays fixed at 1rem, so rem tokens keep their size; body text and controls use `--font-size-sm` (PR-1316). No Pico breakpoint ladder.

### D11 — Admin top bar

**Chosen:** light bar. 5 Dec 2026.

48px, `--surface-raised` with a 1px `--border-subtle` bottom line. `--border-subtle` is a new decorative separator token (`#d5dbe1` light, `#2a3340` dark); it never outlines a control, so it is exempt from the 3:1 boundary rule. Control outlines keep `--border`. The accent appears in the active nav item, primary buttons, links, and focus only. Store, language, and currency become one scope button (“Shopanda Demo · pl · PLN”) that opens a popover with the three selects; the element IDs stay. The theme toggle and the user menu sit on the right.

### D12 — Admin sidebar

**Chosen:** collapsible rail and collapsible groups. 5 Dec 2026.

Expanded 232px. A “Collapse” button at the foot of the sidebar switches to a 56px icon rail; the choice is stored in `localStorage` (`shopanda-admin-nav`). In the rail each link keeps its text for assistive tech and shows it as a tooltip on hover and focus. Groups are disclosure buttons (`aria-expanded`); the group holding the current page opens, the others are closed by default and remember what the user opened. 641–1023px starts as the rail. Up to 640px the off-canvas drawer stays, and focus returns to the menu button when it closes. In the rail all groups show their icons, separated by rules (PR-1317).

### D13 — Storefront structure

**Chosen:** open sections. 5 Dec 2026.

Sections sit on the page, separated by space and 1px `--border-subtle` rules (`#e2dbd1` light, `#3a352f` dark; decorative only); a bordered surface is kept only where it groups a task (order summary, sign-in card, filter panel on phones). Controls use `--radius-control` (4px): primary filled ink, secondary outline, tertiary text link. Pills stay for chips and badges only. The header has two rows (amended in PR-1329, because merchant nav length is unknown): wordmark, search field with an icon, account icon, and cart icon with its count and preview toggle; then the primary nav and a “Categories” menu. On phones: menu, wordmark, account, cart, then the search field.

Listing: filters in a 240px left column from 900px up, groups as disclosures with one Apply; under 900px a “Filters (n)” button opens them. Breadcrumb above the title. Product page: gallery 7/12, buy box 5/12 and sticky; details as open sections below, specifications as a two-column definition list capped at 72ch.

### D14 — Demo imagery

**Chosen:** placeholder now. 5 Dec 2026.

The card and gallery placeholder is a `--accent-soft` tile with a small image icon, not the product name. Shipping CC0 demo photos with the seed is a separate optional PR, not part of this phase.

## Tokens

PR-1310 and PR-1320 implement this block. Later page PRs consume the semantic names. Ratios below are the pairs that have to hold.

Shared scales. Spacing is a 4px step. Type is a short ramp, not a modular formula.

| Token | Value | Use |
| --- | --- | --- |
| `--space-1` … `--space-8` | 4, 8, 12, 16, 24, 32, 48, 64px | Padding, gaps, page inset |
| `--font-size-xs` | 0.75rem | Captions, kicker labels |
| `--font-size-sm` | 0.875rem | Admin UI, compact table cells |
| `--font-size-md` | 1rem | Body, form fields |
| `--font-size-lg` | 1.25rem | Section titles |
| `--font-size-xl` | 1.75rem | Storefront display, Newsreader 600 |
| `--font-size-2xl` | 2.25rem | Storefront page title, Newsreader 600 |

Admin tables use `--font-size-sm` and `--space-2` of vertical cell padding (D6). Admin forms use `--font-size-md` and `--space-4` between fields.

| Token | Admin | Storefront |
| --- | --- | --- |
| `--radius-control` | 6px | 4px |
| `--radius-surface` | 8px | 8px |
| `--radius-chip` | 999px | 999px |
| `--shadow-popover` | `0 8px 24px rgb(0 0 0 / 0.12)` | same |
| `--overlay` | `rgb(0 0 0 / 0.65)` | same, dialogs and the media modal |

Cards and panels separate with a 1px border, not a drop shadow. The popover shadow is for the cart panel, menus, and dialogs. In the dark scheme the popover shadow is `0 8px 24px rgb(0 0 0 / 0.4)`.

### Admin — light (A1)

| Role | Token | Value | Contrast |
| --- | --- | --- | --- |
| Page | `--surface` | `#f4f6f8` | — |
| Panel | `--surface-raised` | `#ffffff` | — |
| Text | `--text` | `#1c2430` | 14.42:1 on the page |
| Muted | `--text-muted` | `#526170` | 5.87:1 on the page, 6.36:1 on white |
| Border | `--border` | `#7a8796` | 3.38:1 on the page, 3.66:1 on white |
| Button fill | `--accent` | `#0b5f86` | white label 7.01:1 |
| Button label | `--accent-contrast` | `#ffffff` | — |
| Link / focus | `--focus-ring` | `#0b5f86` | 6.47:1 on the page, 7.01:1 on white |
| Danger | `--danger` | `#9f2d2d` | 6.71:1 on the page, 7.27:1 on white |
| Warning | `--warning` | `#8a5a00` | 5.47:1 on the page, 5.93:1 on white |
| Success | `--success` | `#1d6b3a` | 6.03:1 on the page, 6.53:1 on white |
| Danger soft | `--danger-soft` | `#f2e2e2` | 14% danger on white. Badge and banner fill, not text |
| Warning soft | `--warning-soft` | `#ece5d6` | 16% warning on white |
| Success soft | `--success-soft` | `#dbe7df` | 16% success on white |
| Accent soft | `--accent-soft` | `#e2ecf0` | 12% accent on white |
| Wash | `--surface-wash` | `#ededee` | Neutral secondary and hover fill |
| Accent hover | `--accent-hover` | `#095172` | 85% accent mixed toward black. White label 8.64:1 |
| Overlay | `--overlay` | `rgb(0 0 0 / 0.65)` | Media modal and Pico dialog scrim |
| Selection | `--selection` | `rgb(11 95 134 / 0.25)` | Text selection highlight |

Soft fills and the wash are static hexes, not `color-mix`, so a browser without `color-mix` still paints status chips. The header store, language, and currency selects use a 15% fill and a 40% border of `--accent-contrast`. The same white alpha is the fallback when relative color syntax is missing. Shell geometry (`--admin-sidebar-width` 220px, `--admin-header-height` 56px) and the type/space/radius/shadow scales live on plain `:root`. Color tokens live on the light selector.

Type: `ui-sans-serif, system-ui, "Segoe UI", sans-serif`. `--pico-font-size` is fixed at `--font-size-md` (16px). Pico’s own stylesheet would raise the root size from 106.25% at 576px to 131.25% at 1536px. A1 does not use that ladder. A later PR must not drop the admin override back under Pico’s breakpoint rules.

Chrome sizes use the scale: nav labels `--font-size-xs` (was 0.7rem), meta and badges `--font-size-sm` (was 0.8–0.85rem), the wordmark `--font-size-md` (was 1.1rem), stat figures `--font-size-xl` (was 1.5rem).

Pico color mapping is on the light selector so it overrides Pico’s theme block. Font family, the fixed 16px size, and radius are on plain `:root`:

| Pico variable | Semantic token |
| --- | --- |
| `--pico-background-color` | `--surface` |
| `--pico-card-background-color` | `--surface-raised` |
| `--pico-color` | `--text` |
| `--pico-muted-color` | `--text-muted` |
| `--pico-muted-border-color` | `--border` |
| `--pico-primary` | `--accent` |
| `--pico-secondary-background` | `--surface-wash` |
| `--pico-primary-background` | `--accent` |
| `--pico-primary-inverse` | `--accent-contrast` |
| `--pico-primary-hover` / hover background / hover border | `--accent-hover` |
| `--pico-text-selection-color` | `--selection` |
| `--pico-form-element-invalid-*` | `--danger` |
| `--pico-form-element-valid-*` | `--success` |
| `--pico-ins-color` | `--success` |
| `--pico-del-color` | `--danger` |
| `--pico-mark-background-color` | `--warning-soft` |
| `--pico-mark-color` | `--text` |
| `--pico-form-element-background-color` / active background | `--surface-raised` |
| `--pico-form-element-border-color` | `--border` |
| `--pico-form-element-color` | `--text` |
| `--pico-dropdown-background-color` | `--surface-raised` |
| `--pico-dropdown-border-color` | `--border` |
| `--pico-dropdown-box-shadow` | `--shadow-popover` |
| `--pico-modal-overlay-background-color` | `--overlay` |
| `--pico-border-radius` | `--radius-control` |

PR-1313 maps `--pico-form-element-selected-background-color` to `--accent-soft`. Contrast buttons rest on `--text` with a `--surface-raised` label; hover fills `--surface-wash` and keeps `--text`. Chevron, date, time, search, and close icon strokes use the border color (`#7a8796`) inside the SVG data URI, so PR-1315 has to replace those URIs for dark mode. Invalid and valid icon strokes use `--danger` and `--success`. The checkbox mark stays white on the accent fill.

### Storefront — light (S3)

| Role | Token | Alias kept for child themes | Value | Contrast |
| --- | --- | --- | --- | --- |
| Page | `--surface` | `--bg` | `#f7f4ef` | — |
| Panel | `--surface-raised` | `--panel`, `--panel-strong` | `#fffcf8` | — |
| Text | `--text` | `--text` | `#1a1814` | 16.16:1 on the page |
| Muted | `--text-muted` | `--muted` | `#5e584f` | 6.41:1 on the page, 6.88:1 on the panel |
| Border | `--border` | `--border` | `#8a7b70` | 3.72:1 on the page, 3.99:1 on the panel |
| Button fill | `--accent` | `--accent`, `--accent-deep` | `#1a1814` | white label 16.16:1 on `#f7f4ef` |
| Button label | `--accent-contrast` | — | `#ffffff` | — |
| Soft block | `--accent-soft` | `--accent-soft` | `#efeae3` | media placeholder, not text |
| Focus | `--focus-ring` | — | `#1a1814` | 16.16:1 on the page |
| Danger, warning, success | same hexes as admin light | — | `#9f2d2d`, `#8a5a00`, `#1d6b3a` | 6.63, 5.40, 5.95 on the page |

Display: Newsreader, weights 400 and 600, Latin file plus Latin Extended file for each weight. Body: `ui-sans-serif, system-ui, "Segoe UI", sans-serif`. The old 24px / 16px card radii and the clay accent `#b5542f` are not part of this direction.

### Dark scheme

Same role names. Applied when `prefers-color-scheme: dark` and the visitor has not chosen light, and when the toggle is set to dark. The light hexes of `--danger`, `--warning`, and `--success` fail on these backgrounds, so the dark scheme uses the light tints.

| Role | Admin | Storefront |
| --- | --- | --- |
| Page | `#101418` | `#161410` |
| Panel | `#1a212b` | `#221f1b` |
| Text | `#e6edf3` (15.65:1) | `#f7f4ef` (16.77:1) |
| Muted | `#7d8fa3` (5.58:1 on the page, 4.88:1 on the panel) | `#b7aea3` (8.41:1 on the page, 7.50:1 on the panel) |
| Border | `#5c6f82` (3.57:1 on the page, 3.13:1 on the panel) | `#7a726a` (3.89:1 on the page, 3.47:1 on the panel) |
| Button fill | `#0b5f86`, white label 7.01:1 | `#f7f4ef`, label `#1a1814` at 16.16:1 |
| Link and focus | `#7eb6d6` (8.41:1 on the page) | `#f7f4ef` (16.77:1 on the page) |
| Danger | `#ffb4b0` | `#ffb4b0` (10.87:1 on the page) |
| Warning | `#f0c27a` | `#f0c27a` (11.13:1 on the page) |
| Success | `#8fd4a8` | `#8fd4a8` (10.64:1 on the page) |

`#0b5f86` as text on the admin dark page is 2.64:1, so the dark scheme uses it only as a button fill. Links and the focus ring use `#7eb6d6`. On the storefront the dark button inverts: light paper fill, ink label. That keeps S3 a one-color scheme.

### Admin dark contrast (PR-1315)

Ratios use the WCAG 2.2 relative-luminance formula. Page `#101418`, panel `#1a212b`. The pairs in the dark-scheme table above were remeasured and match those figures (text 15.65:1 on the page and 13.71:1 on the panel, muted 5.58 / 4.88, border 3.57 / 3.13, white on `#0b5f86` 7.01, link 8.41 on the page and 7.37 on the panel). Danger, warning, and success on the page are 10.93, 11.19, and 10.70.

`--link` is `#7eb6d6` in dark and `#0b5f86` in light, so light text that used the accent does not change. `--accent` stays the button and checkbox fill. Link hover is `#a9d0e6` (11.32:1 on the page, 9.91:1 on the panel). Button hover stays `#095172` (white label 8.64:1).

Soft fills are static hexes, an 18% mix of the role color into the panel. Each role color on its fill, and body text on that fill, clears 4.5:1.

| Fill | Hex | Role text | Body text `#e6edf3` |
| --- | --- | --- | --- |
| `--danger-soft` | `#433b43` | `#ffb4b0` 6.38:1 | 9.14:1 |
| `--warning-soft` | `#413e39` | `#f0c27a` 6.44:1 | 9.01:1 |
| `--success-soft` | `#2f4142` | `#8fd4a8` 6.21:1 | 9.09:1 |
| `--accent-soft` | `#2c3c4a` | `#7eb6d6` 5.16:1 | 9.59:1 |
| `--surface-wash` | `#262d37` | — | 11.75:1 |

The popover shadow on the dark scheme is `0 8px 24px rgb(0 0 0 / 0.4)`. Chevron, date, time, search, and close strokes use the dark border `rgb(92, 111, 130)`. Invalid and valid strokes use `rgb(255, 180, 176)` and `rgb(143, 212, 168)`.

### Storefront dark contrast (PR-1326)

WCAG 2.2 relative luminance. Page `#161410`, panel `#221f1b`, muted surface `#2c2823` (tiles, placeholders, hover).

| Pair | Page | Panel | Muted surface |
| --- | --- | --- | --- |
| Text `#f7f4ef` | 16.77 | 14.96 | 13.34 |
| Muted `#b7aea3` | 8.41 | 7.50 | 6.69 |
| Border `#7a726a` | 3.89 | 3.47 | — |
| Focus ring `#f7f4ef` | 16.77 | 14.96 | — |
| Ink label `#1a1814` on the paper button `#f7f4ef` | 16.16 | | |

| Role on its soft fill | Fill | Ratio | Same role on the page |
| --- | --- | --- | --- |
| Danger `#ffb4b0` | `#4a3a36` | 6.36 | 10.87 |
| Warning `#f0c27a` | `#473c2c` | 6.51 | 11.13 |
| Success `#8fd4a8` | `#364034` | 6.26 | 10.64 |

`--border-subtle` (`#34302a`, 1.40 on the page) is decorative only: section rules, header and footer lines, list separators. Every control keeps `--border`.

The toggle (PR-1326) sits in the header utility row as an icon button and cycles System → Light → Dark. The choice is stored in `localStorage` (`shopanda-theme`) and applied by an inline, nonce-carrying script before the stylesheet, so there is no flash and full-page cache entries stay scheme-neutral.
