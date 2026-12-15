// Package i18n holds the core language packs embedded in the binary
// (PR-2231): packs/<language>.yaml, the lowest layer of the message catalog
// above the msgid itself. See docs/guides/LANGUAGE_PACKS.md.
package i18n

import "embed"

// Packs is the core pack directory "packs".
//
//go:embed packs/*.yaml
var Packs embed.FS

// PacksDir is the directory of the core packs in Packs.
const PacksDir = "packs"
