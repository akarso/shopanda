package theme

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode"
)

// ActiveThemeConfigKey is the store-scoped config key for the activated theme code.
// Stored via legal.ScopedConfigKey(storeID, ActiveThemeConfigKey).
const ActiveThemeConfigKey = "appearance.active_theme"

// MaxThemeCodeLen caps theme directory names used as codes.
const MaxThemeCodeLen = 64

// MaxScreenshotBytes caps admin-served theme screenshot.png files (PR-1221).
const MaxScreenshotBytes = 2 << 20 // 2 MiB

// ErrUnsafeThemeCode is returned when a theme code is not a safe directory name.
var ErrUnsafeThemeCode = errors.New("unsafe theme code")

// CatalogEntry is one discovered theme under themes_dir.
type CatalogEntry struct {
	Code          string
	Name          string
	Parent        string
	HasScreenshot bool
}

// SafeThemeCode reports whether code is a single path segment suitable as a
// theme directory name (no traversal, no separators).
func SafeThemeCode(code string) bool {
	code = strings.TrimSpace(code)
	if code == "" || code == "." || code == ".." {
		return false
	}
	if len(code) > MaxThemeCodeLen {
		return false
	}
	if filepath.Base(code) != code {
		return false
	}
	if strings.ContainsAny(code, `/\`) {
		return false
	}
	for _, r := range code {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// DirForCode joins themesDir and code, ensuring the result stays under themesDir.
func DirForCode(themesDir, code string) (string, error) {
	if !SafeThemeCode(code) {
		return "", ErrUnsafeThemeCode
	}
	root := filepath.Clean(strings.TrimSpace(themesDir))
	if root == "" {
		root = "themes"
	}
	joined := filepath.Clean(filepath.Join(root, code))
	rel, err := filepath.Rel(root, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrUnsafeThemeCode
	}
	return joined, nil
}
