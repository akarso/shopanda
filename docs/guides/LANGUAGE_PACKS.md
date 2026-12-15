# Language packs

A language pack holds the shop's own wording (buttons, labels, messages) in one language. Product, category and CMS content is translated separately in the admin; packs cover the text that ships with the code and the theme.

## File format

One YAML file per language, named after the language: `pl.yaml`, `pt-BR.yaml`.

```yaml
language: pl
messages:
  "Add to cart": "Dodaj do koszyka"
  "Hello, {name}": "Witaj, {name}"
  "{count} item":
    one: "{count} produkt"
    few: "{count} produkty"
    many: "{count} produktów"
    other: "{count} produktu"
```

- `language` is a BCP 47 tag (`pl`, `pt-BR`; case does not matter). The file name must match it, ignoring case.
- Each key (the **msgid**) is the English source text, exactly as the code or template writes it. A missing translation shows the English text.
- A value is either a string or a map of plural forms.
- Unknown top-level keys, an empty msgid, an empty text and a msgid listed twice are errors.

## Plurals

Plural forms follow CLDR: `zero`, `one`, `two`, `few`, `many`, `other`. `other` is required; list the forms your language uses (Polish: `one`, `few`, `many`, `other`; English: `one`, `other`). The count picks the form by the language's CLDR rules (Polish 1 → `one`, 2–4 and 22–24 → `few`, 0, 5–21 → `many`). A form the pack leaves out falls back to `other`. Looking a plural message up without a count gives `other`.

## Placeholders

Placeholders are named in braces: `{name}`, `{count}`. Keep every placeholder of the msgid in the translation; the order may change. Templates fill them through `t` / `tn` (see [Translated text](THEME_SLOTS.md#translated-text-t-and-tn-pr-2232)): `{{ t "Hello, {name}" "name" .FirstName }}`, `{{ tn "{count} item" .Count }}` (`tn` fills `{count}`). A value is inserted once, never read as a placeholder again.

English plural forms (`1 item`, `2 items`) come from an `en` pack like any other language; without one the msgid is shown as written for every count.

## Precedence

Highest first. Each layer that has no text for the message falls through to the next:

1. Merchant override in the database ([PR-2239](#merchant-overrides-pr-2239)).
2. Storefront only: the theme's `theme.yaml` `storefront.messages`, when the request is in the store's primary language (PR-2121; superseded, see [THEME_SLOTS.md](THEME_SLOTS.md#account-page-messages-pr-2121)).
3. The active theme's `i18n/<lang>.yaml`; a child theme's files over its parent's (PR-2235).
4. Installed packs from `i18n.packs_dir`.
5. Core packs built into the binary (`i18n/packs/*.yaml`).
6. The msgid itself.

Each layer tries the full language chain before the next layer: for `pl-PL` that is `pl-PL`, then `pl`. So an installed `pl.yaml` wins over a core `pl-PL.yaml`.

## Merchant overrides (PR-2239)

A merchant can replace any text of the source pack in a language the stores offer (primary or extra), without editing a pack file. An override wins over every pack, the theme's `i18n/<lang>.yaml` and `theme.yaml` `storefront.messages`. It applies to the storefront, script text, emails and invoice labels. An override in `pl` also covers `pl-PL`.

In the admin: **Content → Storefront Wording** (`/admin/content/wording`, PR-2239b): pick a language, search, save or reset one text at a time; plural texts get one field per form. It uses this API (permission `content.read` to list, `content.write` to change):

| Request | Does |
| --- | --- |
| `GET /api/v1/admin/wording` | `{"languages": ["en", "pl"]}`: the store languages |
| `GET /api/v1/admin/wording/{language}` | Every msgid of `en.yaml`: `plural`, `pack` (`text` or `forms`, the pack text without the override; English when `translated` is false), `override` (or `null`), plus the language's `plural_forms` |
| `PUT /api/v1/admin/wording/{language}` | `{"msgid": "Add to cart", "text": "Kup teraz"}`, or `{"msgid": "{count} item", "forms": {"one": "…", "few": "…", "many": "…", "other": "…"}}` |
| `DELETE /api/v1/admin/wording/{language}?msgid=…` | Removes the override; the pack text applies again |

- A save is checked like `i18n check`: every placeholder of the msgid kept, no other ones, a plural msgid with exactly the forms the language uses. A failed check is a 422 naming the problem; a language no store offers is a 404.
- Overrides are stored in the `translations` table; plural forms as a JSON object.
- The saving process applies the change at once and purges cached pages in that language (tag `lang:<language>`). Other serve processes and the worker reload every 60 seconds.
- An override that no longer fits (its msgid left `en.yaml`, or its placeholders changed) is skipped and logged as `wording.override.skipped`; it stays in the table.



The binary ships two packs: `en.yaml` (the source, written by `extract`) and `pl.yaml`, a full Polish translation using the informal "Ty". A store whose language is `pl` (or `pl-PL`) shows Polish storefront text, emails and invoice labels without installing anything. Other languages are separate packs in `i18n.packs_dir`. An installed `pl.yaml` or a theme's `i18n/pl.yaml` still wins over the core one, message by message.

A test runs `check` on every core pack: no missing msgid, no unused one, right placeholders and plural forms. So a change that adds or edits a msgid must also update `i18n/packs/pl.yaml`; run `shopanda i18n check -strict i18n/packs/pl.yaml` to see what is missing.

## Storefront text from Go (PR-2235)

Labels, flashes, checkout notices and errors that storefront handlers build in Go go through the same catalog in the request language: `h.T(ctx, "Cart ({count})", "count", n)`, `h.Tn(ctx, "{count} item", n)`. `extract` finds these calls like template `t`.

Server error messages are written by services in English (`cart is empty`). The storefront looks up their sentence form (`Cart is empty.`); a pack translates that msgid. Without a translation the service's text is shown as before. The sentences a shopper can see are listed in the storefront's server message list, so `extract` puts them in `en.yaml`; add a message there when a service gains one.

Country names on checkout and in saved addresses come from CLDR in the request language (`Niemcy` for `DE` in `pl`), not from packs.

## Storefront script text (PR-2236)

Theme scripts call `t('…')` too. The server finds those msgids in the theme's `static/` JS when it loads the theme, and each page carries their translations in the page language as JSON (`<script type="application/json" id="i18n">`). A pack translates script text like any other msgid; `extract` already lists them in `en.yaml`. Details: [THEME_SLOTS.md](THEME_SLOTS.md#script-text-t-in-theme-js-pr-2236).

## Emails (PR-2237)

The default emails (`templates/emails/*.html`, built into the binary) write their subject and text through `t` / `tn`, like theme templates:

```html
<!-- Subject: {{ t "Order {id} — Shipped" "id" .Data.OrderID }} -->
<p>{{ t "This link expires in {time}." "time" .Data.ExpiresIn }}</p>
```

| Rule | Behavior |
| --- | --- |
| Language | The language the email template lookup uses: the order's language, else the store's (the sign-up page's for back-in-stock); an email without one reads the English pack |
| Precedence | A merchant template saved for the store and locale (Content → Email templates) still replaces the whole email; it may use `t` / `tn` too |
| Files on disk | A `templates/emails` directory next to the binary still replaces the built-in files at startup; keep `t` in copies of them, or they stay English |
| Text built in Go | Link lifetimes (`1 hour`, `45 minutes`) and the claim email's plain-text part use the same catalog |
| Theme packs | Not used: emails read installed and core packs only |
| Processes | `serve` and `worker` both render emails, so both need `i18n.packs_dir` |

## Invoice PDF (PR-2237b)

The invoice PDF labels (`INVOICE`, `Invoice #: {number}`, `Subtotal:`, `Qty`, …) come from the packs in the language sealed on the invoice at issue: the order's language, else the store's. A `locale.format` setting changes only how numbers and dates look, not the labels. Invoices issued before PR-2237b use the language of their format locale, else English. Theme packs are not used.

## Tooling: `i18n extract` and `i18n check`

Run both from the repository root. They read only files: no config or database is needed.

```sh
shopanda i18n extract          # rewrite i18n/packs/en.yaml from the code
shopanda i18n check pl.yaml    # compare a pack with en.yaml
```

**`extract`** scans:

| Where (default) | Flag | What counts as a message |
| --- | --- | --- |
| `themes/default/templates`, `templates/emails` (`*.html`) | `-templates` | `{{ t "…" }}`, `{{ tn "…" .Count }}` |
| `themes/default/static/js` (`*.js`, not `*.min.js`) | `-js` | `t('…')`, `tn('…', n)` with a quoted msgid (`''`, `""`, or a template literal without `${}`) |
| `internal`, `cmd` (`*.go`, not `_test.go`) | `-go` | a call to a function or method named `T` or `Tn`; the msgid is its first quoted-string argument |

Flags take comma-separated directories; `-go ""` skips Go. `testdata`, `vendor`, `node_modules` and dot directories are skipped. `-out` changes the file written (default `i18n/packs/en.yaml`).

- A msgid that is not a literal (`{{ t .Label }}`) cannot be extracted: it is printed as a warning with its file and line.
- Existing entries keep their text, so edited English stays. Entries no longer used are removed.
- A new plural msgid gets `one` and `other` set to the msgid; `extract` prints `fill in the plural forms` until `other` is changed (`"{count} items"`).
- A msgid used with both `t` and `tn` is an error naming both places.
- A test fails when `en.yaml` is out of date, so run `extract` after changing a template's text, then add the Polish text to `pl.yaml` ([Core packs](#core-packs-pr-2238)).

**`check <pack>`** (`-source` changes the source pack):

| Finding | Level |
| --- | --- |
| Placeholder not in the msgid, or a msgid placeholder missing (a plural form may leave out `{count}`) | error |
| Plain text where the source has plural forms, or the reverse | error |
| A plural form the language needs is missing (`pl`: `one`, `few`, `many`, `other`) | error |
| A msgid without translation | warning |
| A translation of a msgid no longer in the source | warning |
| A plural form the language does not use (`two` in `pl`) | warning |

It exits non-zero on errors; with `-strict` also on warnings (useful in CI for a complete pack).

## Installing a pack

1. Put the files in one directory, for example `i18n/` next to the binary.
2. Set `i18n.packs_dir` in `configs/config.yaml`, or `SHOPANDA_I18N_PACKS_DIR`.
3. Restart. Packs are read at startup only.

Only `*.yaml` files in that directory are read (not subdirectories). If the directory is set but missing, or a pack is invalid, the server does not start; the error names the file and the message, for example:

```
i18n packs_dir: invalid language pack i18n/pl.yaml: message "{count} item": plural form "other" is required
```

The startup log line `i18n.catalog.loaded` lists the installed and core languages.

A shopper sees a language only if the store offers it (store **Language** and **Other languages**, see [MERCHANT.md](MERCHANT.md)).
