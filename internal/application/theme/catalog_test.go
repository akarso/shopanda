package theme_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	domconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/legal"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

type memConfigRepo map[string]interface{}

func (m memConfigRepo) Get(_ context.Context, key string) (interface{}, error) {
	v, ok := m[key]
	if !ok {
		return nil, nil
	}
	return v, nil
}
func (m memConfigRepo) Set(_ context.Context, key string, value interface{}) error {
	m[key] = value
	return nil
}
func (m memConfigRepo) SetMany(_ context.Context, entries map[string]interface{}) error {
	for k, v := range entries {
		m[k] = v
	}
	return nil
}
func (m memConfigRepo) Delete(_ context.Context, key string) error {
	delete(m, key)
	return nil
}
func (m memConfigRepo) All(context.Context) ([]domconfig.Entry, error) { return nil, nil }

func writeThemeDir(t *testing.T, dir, yamlBody string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeLoadableTheme(t *testing.T, dir, name string) {
	t.Helper()
	writeThemeDir(t, dir, "name: "+name+"\n")
	if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "templates", "home.html"), []byte(`{{ define "content" }}ok{{ end }}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCatalog_ListActivateFallback(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLoadableTheme(t, filepath.Join(root, "default"), "default")
	writeLoadableTheme(t, filepath.Join(root, "child"), "child")
	// child needs parent for Load — rewrite with parent pointing at sibling default
	writeThemeDir(t, filepath.Join(root, "child"), "name: child\nparent: ../default\n")
	if err := os.MkdirAll(filepath.Join(root, "child", "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "child", "templates", "home.html"), []byte(`{{ define "content" }}c{{ end }}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fallback := filepath.Join(root, "default")
	cfg := memConfigRepo{}

	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: fallback,
		Config:    cfg,
		ProbeLoad: func(path string) error {
			_, err := themeapp.Load(path)
			return err
		},
	}

	list, err := cat.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	foundDefault := false
	for _, e := range list {
		if e.Code == "default" {
			foundDefault = true
		}
	}
	if !foundDefault {
		t.Fatalf("expected default in %+v", list)
	}

	active, err := cat.Activate(context.Background(), "store-1", "child")
	if err != nil {
		t.Fatal(err)
	}
	wantPath := filepath.Join(root, "child")
	if active.Code != "child" || active.Path != wantPath || active.Warning != "" {
		t.Fatalf("active=%+v want code=child path=%s", active, wantPath)
	}
	key := legal.ScopedConfigKey("store-1", domtheme.ActiveThemeConfigKey)
	if cfg[key] != "child" {
		t.Fatalf("config %s=%v", key, cfg[key])
	}

	_, err = cat.Activate(context.Background(), "store-1", "missing")
	if err == nil {
		t.Fatal("expected validation error")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation {
		t.Fatalf("want validation, got %v", err)
	}

	cfg[key] = "gone"
	resolved, err := cat.Resolve(context.Background(), "store-1")
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Code != "gone" || resolved.Path != fallback || resolved.Warning == "" {
		t.Fatalf("resolved=%+v", resolved)
	}
	if !strings.Contains(resolved.Warning, "missing") {
		t.Fatalf("warning=%q", resolved.Warning)
	}
}

func TestCatalog_Activate_LoadFailDoesNotPersist(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeThemeDir(t, filepath.Join(root, "default"), "name: default\n")
	writeThemeDir(t, filepath.Join(root, "broken"), "name: broken\n")
	// broken has theme.yaml but no templates → Load fails
	cfg := memConfigRepo{}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: filepath.Join(root, "default"),
		Config:    cfg,
		ProbeLoad: func(path string) error {
			_, err := themeapp.Load(path)
			return err
		},
	}
	_, err := cat.Activate(context.Background(), "store-1", "broken")
	if err == nil {
		t.Fatal("expected load validation error")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Code != apperror.CodeValidation {
		t.Fatalf("want validation, got %v", err)
	}
	key := legal.ScopedConfigKey("store-1", domtheme.ActiveThemeConfigKey)
	if _, ok := cfg[key]; ok {
		t.Fatalf("config must be unchanged, got %v", cfg[key])
	}
}

func TestCatalog_InferCode_OutsideThemesDir(t *testing.T) {
	t.Parallel()
	themesDir := t.TempDir()
	outside := t.TempDir()
	writeLoadableTheme(t, filepath.Join(outside, "elsewhere"), "elsewhere")
	cat := &themeapp.Catalog{
		ThemesDir: themesDir,
		ThemePath: filepath.Join(outside, "elsewhere"),
		Config:    memConfigRepo{},
	}
	active, err := cat.Resolve(context.Background(), "store-1")
	if err != nil {
		t.Fatal(err)
	}
	if active.Code != "" {
		t.Fatalf("code=%q want empty for path outside themes_dir", active.Code)
	}
	if active.Path != filepath.Join(outside, "elsewhere") {
		t.Fatalf("path=%q", active.Path)
	}
}

func TestCatalog_Resolve_NonStringConfigWarning(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	fallback := filepath.Join(root, "default")
	writeLoadableTheme(t, fallback, "default")
	cfg := memConfigRepo{
		legal.ScopedConfigKey("store-1", domtheme.ActiveThemeConfigKey): 42,
	}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: fallback,
		Config:    cfg,
	}
	active, err := cat.Resolve(context.Background(), "store-1")
	if err != nil {
		t.Fatal(err)
	}
	if active.Warning == "" || !strings.Contains(active.Warning, "non-string") {
		t.Fatalf("warning=%q", active.Warning)
	}
	if active.Code != "default" {
		t.Fatalf("code=%q", active.Code)
	}
}

func TestCatalog_ScreenshotPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeLoadableTheme(t, filepath.Join(root, "default"), "default")
	png := filepath.Join(root, "default", "screenshot.png")
	if err := os.WriteFile(png, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat := &themeapp.Catalog{ThemesDir: root, ThemePath: filepath.Join(root, "default")}
	got, err := cat.ScreenshotPath(context.Background(), "default")
	if err != nil {
		t.Fatal(err)
	}
	gotAbs, _ := filepath.Abs(got)
	wantAbs, _ := filepath.Abs(png)
	if gotAbs != wantAbs {
		t.Fatalf("got=%q want=%q", gotAbs, wantAbs)
	}
	_, err = cat.ScreenshotPath(context.Background(), "missing")
	if err == nil {
		t.Fatal("expected not found")
	}
	_, err = cat.ScreenshotPath(context.Background(), "../x")
	if err == nil {
		t.Fatal("expected validation")
	}

	// No valid theme.yaml → not in catalog → not found even if screenshot exists
	orphan := filepath.Join(root, "orphan")
	if err := os.MkdirAll(orphan, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "screenshot.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = cat.ScreenshotPath(context.Background(), "orphan")
	if err == nil {
		t.Fatal("expected not found for unscanned theme")
	}

	// Symlink screenshot.png must not be served
	childDir := filepath.Join(root, "child")
	writeLoadableTheme(t, childDir, "child")
	writeThemeDir(t, childDir, "name: child\nparent: ../default\n")
	if err := os.MkdirAll(filepath.Join(childDir, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(childDir, "templates", "home.html"), []byte(`{{ define "content" }}c{{ end }}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "real.png")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(childDir, "screenshot.png")); err != nil {
		t.Skip("symlink not supported")
	}
	_, err = cat.ScreenshotPath(context.Background(), "child")
	if err == nil {
		t.Fatal("expected not found for symlink screenshot")
	}

	// Directory named screenshot.png
	defShot := filepath.Join(root, "default", "screenshot.png")
	_ = os.Remove(defShot)
	if err := os.Mkdir(defShot, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = cat.ScreenshotPath(context.Background(), "default")
	if err == nil {
		t.Fatal("expected not found for directory screenshot.png")
	}
}

func TestCatalog_ProbeLoadFixedClientMessage(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeThemeDir(t, filepath.Join(root, "x"), "name: x\n")
	cfg := memConfigRepo{}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: filepath.Join(root, "x"),
		Config:    cfg,
		ProbeLoad: func(string) error { return fmt.Errorf("theme: load: /abs/secret: boom") },
	}
	_, err := cat.Activate(context.Background(), "s", "x")
	if err == nil {
		t.Fatal("expected error")
	}
	var appErr *apperror.Error
	if !errors.As(err, &appErr) || appErr.Message != "theme cannot be loaded" {
		t.Fatalf("client message=%v", err)
	}
	if strings.Contains(err.Error(), "/abs/secret") {
		t.Fatalf("must not leak path: %v", err)
	}
}
