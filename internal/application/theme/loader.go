package theme

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/akarso/shopanda/internal/domain/i18n"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/infrastructure/i18nfs"
	"github.com/akarso/shopanda/internal/infrastructure/themefs"
)

// Load resolves inherited templates from disk and builds a theme engine.
func Load(dir string, opts ...domtheme.Option) (*domtheme.Engine, error) {
	resolved, meta, err := themefs.ResolveRootTheme(dir)
	if err != nil {
		return nil, fmt.Errorf("theme: load: %w", err)
	}
	roots := append([]string(nil), resolved.StaticRoots...)
	staticURL := domtheme.WithStaticURL(func(rel string) string {
		return themefs.StaticURL(roots, rel)
	})
	packs, err := loadThemePacks(dir)
	if err != nil {
		return nil, fmt.Errorf("theme: load: %w", err)
	}
	scripts, err := scriptMsgids(dir)
	if err != nil {
		return nil, fmt.Errorf("theme: load: %w", err)
	}
	base := []domtheme.Option{staticURL, domtheme.WithScriptMessages(scripts)}
	if len(packs) > 0 {
		base = append(base, domtheme.WithThemePacks(i18n.NewPackLayer(packs...)))
	}
	return domtheme.NewEngine(resolved, meta, append(base, opts...)...)
}

// loadThemePacks reads <theme>/i18n/*.yaml for the theme and each parent
// (PR-2235), parent first so a child's pack wins. A theme without an i18n
// directory has none; an invalid pack is an error naming the file.
func loadThemePacks(dir string) ([]i18n.Pack, error) {
	chain, err := themefs.ThemeChain(dir)
	if err != nil {
		return nil, err
	}
	var packs []i18n.Pack
	for i := len(chain) - 1; i >= 0; i-- {
		i18nDir := filepath.Join(chain[i], "i18n")
		if info, err := os.Stat(i18nDir); err != nil || !info.IsDir() {
			continue
		}
		loaded, err := i18nfs.LoadDir(i18nDir)
		if err != nil {
			return nil, err
		}
		packs = append(packs, loaded...)
	}
	return packs, nil
}

// scriptMsgids collects the t('…') msgids of <theme>/static JS for the theme
// and each parent (PR-2236), so a page can carry their translations.
func scriptMsgids(dir string) ([]string, error) {
	chain, err := themefs.ThemeChain(dir)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, theme := range chain {
		ids, err := i18nfs.ScriptMsgids(filepath.Join(theme, "static"))
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out, nil
}
