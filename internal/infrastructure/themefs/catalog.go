package themefs

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/akarso/shopanda/internal/domain/theme"
)

// ScanLogger receives warnings for skipped theme directories.
type ScanLogger interface {
	Warn(msg string, fields map[string]interface{})
}

// Scan lists one-level child directories of themesDir that contain a valid theme.yaml.
// Invalid YAML or missing name is skipped (and logged when log is non-nil).
// Results are sorted by code.
func Scan(themesDir string, log ScanLogger) ([]theme.CatalogEntry, error) {
	root := strings.TrimSpace(themesDir)
	if root == "" {
		root = "themes"
	}
	root = filepath.Clean(root)

	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("themefs: scan themes dir: %w", err)
	}

	out := make([]theme.CatalogEntry, 0, len(entries))
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		code := ent.Name()
		if !theme.SafeThemeCode(code) {
			if log != nil {
				log.Warn("theme.catalog.skip_unsafe_code", map[string]interface{}{
					"code": code,
				})
			}
			continue
		}
		dir := filepath.Join(root, code)
		meta, err := loadThemeYAML(filepath.Join(dir, "theme.yaml"))
		if err != nil {
			if log != nil {
				log.Warn("theme.catalog.skip_invalid", map[string]interface{}{
					"code":  code,
					"error": err.Error(),
				})
			}
			continue
		}
		shotInfo, shotErr := os.Lstat(filepath.Join(dir, "screenshot.png"))
		hasShot := shotErr == nil && shotInfo != nil && shotInfo.Mode().IsRegular()
		out = append(out, theme.CatalogEntry{
			Code:          code,
			Name:          meta.Name,
			Parent:        strings.TrimSpace(meta.Parent),
			HasScreenshot: hasShot,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out, nil
}
