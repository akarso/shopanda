package theme

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	domconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/legal"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/infrastructure/themefs"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// Catalog discovers installed themes and resolves the store-scoped active theme.
type Catalog struct {
	ThemesDir string
	ThemePath string
	Config    domconfig.Repository
	Log       logger.Logger

	// ProbeLoad validates that path can be loaded (and optionally passes strict
	// slot checks) before Activate persists. Wire sets this; tests may stub it.
	ProbeLoad func(path string) error

	// ScanFn overrides themefs.Scan (tests).
	ScanFn func(themesDir string) ([]domtheme.CatalogEntry, error)
}

// Active describes the resolved load path for a store.
// Path is omitted from admin JSON (filesystem disclosure).
type Active struct {
	Code    string `json:"code"`
	Path    string `json:"-"`
	Warning string `json:"warning,omitempty"`
}

// List returns the on-disk theme catalog.
func (c *Catalog) List(_ context.Context) ([]domtheme.CatalogEntry, error) {
	if c == nil {
		return nil, fmt.Errorf("theme catalog: nil")
	}
	if c.ScanFn != nil {
		return c.ScanFn(c.themesDir())
	}
	return themefs.Scan(c.themesDir(), c.Log)
}

// Resolve returns the load path for storeID (store activation, else ThemePath).
func (c *Catalog) Resolve(ctx context.Context, storeID string) (Active, error) {
	if c == nil {
		return Active{}, fmt.Errorf("theme catalog: nil")
	}
	fallback := c.fallbackPath()
	stored, warning, err := c.readActiveCode(ctx, storeID)
	if err != nil {
		return Active{}, err
	}
	if stored == "" {
		active := Active{Code: c.inferCode(fallback), Path: fallback}
		if warning != "" {
			active.Warning = warning
		}
		return active, nil
	}
	dir, err := domtheme.DirForCode(c.themesDir(), stored)
	if err != nil {
		return Active{Code: stored, Path: fallback, Warning: "activated theme code is invalid; using frontend.theme_path"}, nil
	}
	if themeDirPresent(dir) {
		return Active{Code: stored, Path: dir}, nil
	}
	return Active{
		Code:    stored,
		Path:    fallback,
		Warning: "activated theme directory missing; using frontend.theme_path",
	}, nil
}

// Activate persists code for storeID after verifying catalog membership and ProbeLoad.
func (c *Catalog) Activate(ctx context.Context, storeID, code string) (Active, error) {
	if c == nil {
		return Active{}, fmt.Errorf("theme catalog: nil")
	}
	storeID = strings.TrimSpace(storeID)
	if storeID == "" {
		return Active{}, apperror.Validation("store scope required")
	}
	code = strings.TrimSpace(code)
	if !domtheme.SafeThemeCode(code) {
		return Active{}, apperror.Validation("unknown theme code")
	}
	entries, err := c.List(ctx)
	if err != nil {
		return Active{}, err
	}
	found := false
	for _, e := range entries {
		if e.Code == code {
			found = true
			break
		}
	}
	if !found {
		return Active{}, apperror.Validation("unknown theme code")
	}
	dir, err := domtheme.DirForCode(c.themesDir(), code)
	if err != nil {
		return Active{}, apperror.Validation("unknown theme code")
	}
	if c.ProbeLoad != nil {
		if err := c.ProbeLoad(dir); err != nil {
			if c.Log != nil {
				c.Log.Warn("theme.activate.probe_failed", map[string]interface{}{
					"code":  code,
					"path":  dir,
					"error": err.Error(),
				})
			}
			return Active{}, apperror.Validation("theme cannot be loaded")
		}
	}
	if c.Config == nil {
		return Active{}, fmt.Errorf("theme catalog: config repository required")
	}
	key := legal.ScopedConfigKey(storeID, domtheme.ActiveThemeConfigKey)
	if err := c.Config.Set(ctx, key, code); err != nil {
		return Active{}, fmt.Errorf("theme catalog: set active: %w", err)
	}
	return c.Resolve(ctx, storeID)
}

// ActiveCode returns the stored appearance.active_theme value (empty if unset).
func (c *Catalog) ActiveCode(ctx context.Context, storeID string) (string, error) {
	if c == nil {
		return "", fmt.Errorf("theme catalog: nil")
	}
	code, _, err := c.readActiveCode(ctx, storeID)
	return code, err
}

// RestoreActive writes code back (or deletes the key when code is empty).
func (c *Catalog) RestoreActive(ctx context.Context, storeID, code string) error {
	if c == nil {
		return fmt.Errorf("theme catalog: nil")
	}
	storeID = strings.TrimSpace(storeID)
	if storeID == "" || c.Config == nil {
		return fmt.Errorf("theme catalog: restore requires store and config")
	}
	key := legal.ScopedConfigKey(storeID, domtheme.ActiveThemeConfigKey)
	code = strings.TrimSpace(code)
	if code == "" {
		return c.Config.Delete(ctx, key)
	}
	return c.Config.Set(ctx, key, code)
}

// ScreenshotPath returns the absolute path to screenshot.png for code when the
// theme is in the catalog with HasScreenshot, the directory resolves under
// themes_dir (no symlink escape), and the file is a regular file within
// MaxScreenshotBytes. Unknown/unsafe codes are validation errors.
func (c *Catalog) ScreenshotPath(ctx context.Context, code string) (string, error) {
	if c == nil {
		return "", fmt.Errorf("theme catalog: nil")
	}
	code = strings.TrimSpace(code)
	if !domtheme.SafeThemeCode(code) {
		return "", apperror.Validation("unknown theme code")
	}
	entries, err := c.List(ctx)
	if err != nil {
		return "", err
	}
	found := false
	for _, e := range entries {
		if e.Code == code && e.HasScreenshot {
			found = true
			break
		}
	}
	if !found {
		return "", apperror.NotFound("screenshot not found")
	}
	dir, err := domtheme.DirForCode(c.themesDir(), code)
	if err != nil {
		return "", apperror.Validation("unknown theme code")
	}
	absRoot, err := filepath.Abs(c.themesDir())
	if err != nil {
		return "", fmt.Errorf("theme catalog: themes dir: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", fmt.Errorf("theme catalog: themes dir resolve: %w", err)
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("theme catalog: theme dir: %w", err)
	}
	resolvedDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return "", apperror.NotFound("screenshot not found")
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedDir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", apperror.NotFound("screenshot not found")
	}
	if rel != code {
		// Must be exactly themes_dir/<code>, not a nested or escaped path.
		return "", apperror.NotFound("screenshot not found")
	}
	path := filepath.Join(resolvedDir, "screenshot.png")
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", apperror.NotFound("screenshot not found")
		}
		return "", fmt.Errorf("theme catalog: screenshot stat: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", apperror.NotFound("screenshot not found")
	}
	if info.Size() > domtheme.MaxScreenshotBytes {
		return "", apperror.Validation("screenshot too large")
	}
	return path, nil
}

func (c *Catalog) themesDir() string {
	dir := strings.TrimSpace(c.ThemesDir)
	if dir == "" {
		return "themes"
	}
	return dir
}

func (c *Catalog) fallbackPath() string {
	path := strings.TrimSpace(c.ThemePath)
	if path == "" {
		return "themes/default"
	}
	return path
}

func (c *Catalog) readActiveCode(ctx context.Context, storeID string) (code, warning string, err error) {
	storeID = strings.TrimSpace(storeID)
	if storeID == "" || c.Config == nil {
		return "", "", nil
	}
	v, err := c.Config.Get(ctx, legal.ScopedConfigKey(storeID, domtheme.ActiveThemeConfigKey))
	if err != nil {
		return "", "", fmt.Errorf("theme catalog: get active: %w", err)
	}
	if v == nil {
		return "", "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", "appearance.active_theme has a non-string value; using frontend.theme_path", nil
	}
	return strings.TrimSpace(s), "", nil
}

func (c *Catalog) inferCode(path string) string {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == "." {
		return ""
	}
	base := filepath.Base(path)
	if !domtheme.SafeThemeCode(base) {
		return ""
	}
	root, err := filepath.Abs(c.themesDir())
	if err != nil {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	// Only treat as catalog code when the path is exactly themes_dir/<code>.
	if rel != base {
		return ""
	}
	return base
}

func themeDirPresent(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(dir, "theme.yaml"))
	return err == nil
}
