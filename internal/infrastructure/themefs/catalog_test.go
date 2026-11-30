package themefs_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/akarso/shopanda/internal/infrastructure/themefs"
)

func TestScan_IncludesDefaultAndChild(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTheme(t, filepath.Join(root, "default"), "name: default\n")
	writeTheme(t, filepath.Join(root, "child"), "name: child\nparent: ../default\n")
	writeTheme(t, filepath.Join(root, "_starter"), "name: starter\nparent: ../default\n")
	if err := os.WriteFile(filepath.Join(root, "default", "screenshot.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// invalid yaml skipped
	if err := os.MkdirAll(filepath.Join(root, "bad"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bad", "theme.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	entries, err := themefs.Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries=%d want 3: %+v", len(entries), entries)
	}
	if entries[0].Code != "_starter" || entries[1].Code != "child" || entries[2].Code != "default" {
		t.Fatalf("order/codes: %+v", entries)
	}
	if !entries[2].HasScreenshot {
		t.Fatal("default should have screenshot")
	}
	if entries[1].Parent != "../default" {
		t.Fatalf("child parent=%q", entries[1].Parent)
	}
}

func TestScan_MissingDir(t *testing.T) {
	t.Parallel()
	entries, err := themefs.Scan(filepath.Join(t.TempDir(), "nope"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("got %v", entries)
	}
}

func TestScan_ScreenshotMustBeRegularFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "default")
	writeTheme(t, dir, "name: default\n")
	if err := os.Mkdir(filepath.Join(dir, "screenshot.png"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := themefs.Scan(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].HasScreenshot {
		t.Fatalf("directory named screenshot.png must not count: %+v", entries)
	}

	root2 := t.TempDir()
	dir2 := filepath.Join(root2, "default")
	writeTheme(t, dir2, "name: default\n")
	target := filepath.Join(root2, "real.png")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir2, "screenshot.png")); err != nil {
		t.Skip("symlink not supported")
	}
	entries, err = themefs.Scan(root2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].HasScreenshot {
		t.Fatalf("symlink screenshot.png must not count: %+v", entries)
	}
}

func writeTheme(t *testing.T, dir, yamlBody string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
}
