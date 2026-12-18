# Vendored admin assets

Served from the binary under `/admin/vendor/`; never loaded from a CDN.

| File | Version | Source | Licence | SHA-256 |
| --- | --- | --- | --- | --- |
| `pico.min.css` | Pico CSS 2.1.1 | npm `@picocss/pico@2.1.1`, `css/pico.min.css` | MIT (`LICENSE.txt`) | — |
| `squire.js` | Squire 2.4.11 | npm `squire-rte@2.4.11` (`https://registry.npmjs.org/squire-rte/-/squire-rte-2.4.11.tgz`, integrity `sha512-i/3168n8XX13KUIcpSQM06w3g/y36wtxGaI99z3JHSONg1RcqdaYSImHJtJlfZ8O+0UlDRfdX6hpPaNiffDLJQ==`), `dist/squire.js`, unchanged; repository https://github.com/fastmail/Squire | MIT (`squire-LICENSE.txt`) | `c0d71ca85c640d2b4ed889b9188cd8ec203c2c7f36ff41a59503bd991ec457cc` |

`squire.js` (PR-1960c) is the rich text engine of the page body and rich text block editor (`../rich_text_editor.js`). It is loaded only when one of those forms opens. Squire's default paste and `setHTML` cleaning calls a global DOMPurify; the admin passes its own `sanitizeToDOMFragment` (the CMS allow-list), so DOMPurify is not vendored. The last line of `squire.js` names a source map that is not shipped; browser developer tools may report it missing.

To update: download the new `squire-rte` tarball, check its integrity against the npm registry, copy `dist/squire.js` and `LICENSE`, update this table, and run the admin tests.
