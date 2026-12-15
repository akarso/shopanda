package theme_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	themeapp "github.com/akarso/shopanda/internal/application/theme"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
)

// PR-1334: static_url gives templates a content-versioned /static URL that
// falls back to the parent theme's file.
func TestLoad_StaticURLVersionsInheritedFiles(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "parent")
	child := filepath.Join(root, "child")
	mustWrite(t, filepath.Join(parent, "theme.yaml"), "name: parent\nversion: \"0.1.0\"\n")
	mustWrite(t, filepath.Join(parent, "templates", "home.html"), `<script src="{{ static_url "js/app.js" }}"></script><link href="{{ static_url "/css/missing.css" }}">`)
	mustWrite(t, filepath.Join(parent, "static", "js", "app.js"), "console.log(1)")
	mustWrite(t, filepath.Join(child, "theme.yaml"), "name: child\nversion: \"0.1.0\"\nparent: ../parent\n")

	engine, err := themeapp.Load(child)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := engine.Render(&buf, "en", "home", nil); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !regexp.MustCompile(`src="/static/js/app\.js\?v=[0-9a-f]+"`).MatchString(out) {
		t.Fatalf("inherited static file must get a version: %s", out)
	}
	if !regexp.MustCompile(`href="/static/css/missing\.css"`).MatchString(out) {
		t.Fatalf("missing file must fall back to the plain path: %s", out)
	}
}

func TestNewEngine_StaticURLWithoutOptionIsPlainPath(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "home.html")
	mustWrite(t, page, `{{ static_url "js/app.js" }}`)
	resolved := domtheme.NewResolvedTemplates()
	resolved.PageFiles["home"] = page
	engine, err := domtheme.NewEngine(resolved, domtheme.Theme{Name: "t"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := engine.Render(&buf, "en", "home", nil); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "/static/js/app.js" {
		t.Fatalf("static_url = %q", buf.String())
	}
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
