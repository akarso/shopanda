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

1. Merchant override in the database (later PR).
2. The active theme's `i18n/<lang>.yaml` (later PR).
3. Installed packs from `i18n.packs_dir`.
4. Core packs built into the binary (`i18n/packs/*.yaml`).
5. The msgid itself.

Each layer tries the full language chain before the next layer: for `pl-PL` that is `pl-PL`, then `pl`. So an installed `pl.yaml` wins over a core `pl-PL.yaml`.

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
