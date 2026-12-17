package email

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/mail"
)

// --- FileLoader tests ---

func TestFileLoader_Load(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "welcome.html",
		"<!-- Subject: Welcome {{.Data.Name}} -->\n<h1>Hello!</h1>")

	loader := NewFileLoader(dir)
	subject, body, err := loader.Load("welcome")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if subject != "Welcome {{.Data.Name}}" {
		t.Errorf("subject = %q, want %q", subject, "Welcome {{.Data.Name}}")
	}
	if body != "<h1>Hello!</h1>" {
		t.Errorf("body = %q, want %q", body, "<h1>Hello!</h1>")
	}
}

func TestFileLoader_Load_NotFound(t *testing.T) {
	dir := t.TempDir()
	loader := NewFileLoader(dir)
	_, _, err := loader.Load("nonexistent")
	if err == nil {
		t.Fatal("expected error for missing template")
	}
	if !errors.Is(err, mail.ErrTemplateNotFound) {
		t.Errorf("error = %v, want ErrTemplateNotFound", err)
	}
}

func TestFileLoader_Load_MissingSubject(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "nosubject.html", "<h1>No subject line</h1>")

	loader := NewFileLoader(dir)
	_, _, err := loader.Load("nosubject")
	if err == nil {
		t.Fatal("expected error for missing subject")
	}
	if !strings.Contains(err.Error(), "missing subject line") {
		t.Errorf("error = %v, want 'missing subject line'", err)
	}
}

func TestFileLoader_Load_SubjectWithSpaces(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "spaced.html",
		"<!-- Subject:   Order #123 — Shipped   -->\n<p>Shipped!</p>")

	loader := NewFileLoader(dir)
	subject, _, err := loader.Load("spaced")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if subject != "Order #123 — Shipped" {
		t.Errorf("subject = %q, want %q", subject, "Order #123 — Shipped")
	}
}

// --- LayoutRenderer tests ---

func TestLayoutRenderer_Wrap(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "_layout.html",
		"<html><body>{{.Body}}<footer>{{.StoreName}}</footer></body></html>")

	lr, err := NewLayoutRenderer(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	ed := mail.EmailData{StoreName: "TestShop"}
	result, err := lr.Wrap("<p>Content</p>", ed)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(result, "<p>Content</p>") {
		t.Error("wrapped output should contain the body")
	}
	if !strings.Contains(result, "TestShop") {
		t.Error("wrapped output should contain the store name")
	}
}

func TestLayoutRenderer_Wrap_NoLayout(t *testing.T) {
	dir := t.TempDir() // no _layout.html

	lr, err := NewLayoutRenderer(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	body := "<p>Unwrapped content</p>"
	result, err := lr.Wrap(body, mail.EmailData{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != body {
		t.Errorf("body = %q, want %q (unchanged)", result, body)
	}
}

// --- LoadDir tests ---

func TestLoadDir(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "order_confirmed.html",
		"<!-- Subject: Order {{.OrderID}} -->\n<p>Thanks!</p>")
	writeTemplate(t, dir, "password_reset.html",
		"<!-- Subject: Reset your password -->\n<p>Click here</p>")
	writeTemplate(t, dir, "_layout.html",
		"<html>{{.Body}}</html>") // should be skipped

	registry := mail.NewTemplates()
	loader := NewFileLoader(dir)

	names, err := LoadDir(registry, loader)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("names = %v, want 2", names)
	}

	// Verify both templates were registered
	msg, err := registry.Render("order_confirmed", "test@example.com", map[string]string{"OrderID": "ORD-1"})
	if err != nil {
		t.Fatalf("render order_confirmed: %v", err)
	}
	if msg.Subject != "Order ORD-1" {
		t.Errorf("subject = %q, want %q", msg.Subject, "Order ORD-1")
	}

	msg2, err := registry.Render("password_reset", "test@example.com", nil)
	if err != nil {
		t.Fatalf("render password_reset: %v", err)
	}
	if msg2.Subject != "Reset your password" {
		t.Errorf("subject = %q, want %q", msg2.Subject, "Reset your password")
	}
}

func TestLoadDir_SkipsNonHTML(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "readme.txt", "not a template")
	writeTemplate(t, dir, "order.html",
		"<!-- Subject: Order -->\n<p>Order</p>")

	registry := mail.NewTemplates()
	loader := NewFileLoader(dir)

	names, err := LoadDir(registry, loader)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(names) != 1 || names[0] != "order" {
		t.Fatalf("names = %v, want [order]", names)
	}

	// order should be registered, readme.txt ignored
	if _, err := registry.Render("order", "x@x.com", nil); err != nil {
		t.Errorf("order template should exist: %v", err)
	}
}

func TestLoadDir_ParseError(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "broken.html",
		"<!-- Subject: Broken -->\n<p>{{</p>")

	registry := mail.NewTemplates()
	loader := NewFileLoader(dir)
	_, err := LoadDir(registry, loader)
	if err == nil {
		t.Fatal("expected parse error")
	}
	if !strings.Contains(err.Error(), "parse template broken") {
		t.Fatalf("err = %v, want parse template broken", err)
	}
	if _, renderErr := registry.Render("broken", "x@x.com", nil); renderErr == nil {
		t.Fatal("broken template must not be registered")
	}
}

func TestLoadDir_ParseErrorLeavesPriorUnchanged(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "ok.html",
		"<!-- Subject: OK -->\n<p>ok-body</p>")
	writeTemplate(t, dir, "broken.html",
		"<!-- Subject: Broken -->\n<p>{{</p>")

	registry := mail.NewTemplates()
	registry.Register("ok", "builtin-ok", "<p>builtin</p>")
	loader := NewFileLoader(dir)
	_, err := LoadDir(registry, loader)
	if err == nil {
		t.Fatal("expected parse error")
	}
	msg, renderErr := registry.Render("ok", "x@x.com", nil)
	if renderErr != nil {
		t.Fatalf("ok render: %v", renderErr)
	}
	if msg.Subject != "builtin-ok" || msg.Body != "<p>builtin</p>" {
		t.Fatalf("ok must stay builtin after failed LoadDir, got subject=%q body=%q", msg.Subject, msg.Body)
	}
	if _, renderErr := registry.Render("broken", "x@x.com", nil); renderErr == nil {
		t.Fatal("broken must not be registered")
	}
}

// --- RenderEmail tests ---

func TestRenderEmail_WithLayout(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "_layout.html",
		"<html><body>{{.Body}}<footer>{{.StoreName}}</footer></body></html>")

	lr, err := NewLayoutRenderer(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	registry := mail.NewTemplates()
	registry.Register("test", "Test Subject", "<p>Hello {{.Data.Name}}</p>")

	data := mail.EmailData{
		StoreName: "MyStore",
		Data:      map[string]interface{}{"Name": "Alice"},
	}
	msg, err := RenderEmail(registry, lr, "test", "alice@example.com", data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msg.To != "alice@example.com" {
		t.Errorf("To = %q, want alice@example.com", msg.To)
	}
	if msg.Subject != "Test Subject" {
		t.Errorf("Subject = %q, want 'Test Subject'", msg.Subject)
	}
	if !strings.Contains(msg.Body, "Hello Alice") {
		t.Error("body should contain rendered template content")
	}
	if !strings.Contains(msg.Body, "MyStore") {
		t.Error("body should contain store name from layout")
	}
}

func TestRenderEmail_NilLayout(t *testing.T) {
	registry := mail.NewTemplates()
	registry.Register("plain", "Subject", "<p>body</p>")

	msg, err := RenderEmail(registry, nil, "plain", "x@x.com", mail.EmailData{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if msg.Body != "<p>body</p>" {
		t.Errorf("body = %q, want <p>body</p>", msg.Body)
	}
}

// --- Setup tests ---

func TestSetup(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "_layout.html", "<html>{{.Body}}</html>")

	loader, lr, absDir, err := Setup(dir)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if loader == nil {
		t.Error("loader should not be nil")
	}
	if lr == nil {
		t.Error("layout renderer should not be nil")
	}
	if absDir == "" {
		t.Error("absDir should not be empty")
	}
}

func TestSetup_MissingDir(t *testing.T) {
	_, _, _, err := Setup(filepath.Join(t.TempDir(), "does-not-exist"))
	if err == nil {
		t.Fatal("expected error for missing directory")
	}
}

func TestLoadDir_OverwritesPreviousRegistration(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "override_me.html",
		"<!-- Subject: File Subject -->\n<p>File Body</p>")

	registry := mail.NewTemplates()
	registry.Register("override_me", "Hardcoded Subject", "<p>Hardcoded Body</p>")

	loader := NewFileLoader(dir)
	if _, err := LoadDir(registry, loader); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	msg, err := registry.Render("override_me", "x@x.com", nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if msg.Subject != "File Subject" {
		t.Errorf("subject = %q, want %q (file should override hardcoded)", msg.Subject, "File Subject")
	}
	if msg.Body != "<p>File Body</p>" {
		t.Errorf("body = %q, want %q (file should override hardcoded)", msg.Body, "<p>File Body</p>")
	}
}

// --- helpers ---

func writeTemplate(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// PR-1962b: mail clients rarely show SVG, so an SVG logo gives way to the
// store name.
func TestLayoutRenderer_Wrap_SVGLogo(t *testing.T) {
	dir := t.TempDir()
	writeTemplate(t, dir, "_layout.html", "{{if .LogoURL}}<img src=\"{{.LogoURL}}\">{{else}}<strong>{{.StoreName}}</strong>{{end}}")
	lr, err := NewLayoutRenderer(dir)
	if err != nil {
		t.Fatal(err)
	}
	for logo, want := range map[string]string{
		"https://shop.example/media/uploads/a/logo.svg":        "<strong>Shop</strong>",
		"https://shop.example/media/uploads/a/LOGO.SVG?v=2":    "<strong>Shop</strong>",
		"https://shop.example/media/uploads/a/logo.svg#x":      "<strong>Shop</strong>",
		"https://shop.example/media/uploads/a/logo.png":        `<img src="https://shop.example/media/uploads/a/logo.png">`,
		"https://shop.example/media/uploads/a/logo.png?f=.svg": `<img src="https://shop.example/media/uploads/a/logo.png?f=.svg">`,
		"": "<strong>Shop</strong>",
	} {
		got, err := lr.Wrap("", mail.EmailData{StoreName: "Shop", LogoURL: logo})
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", logo, got, err, want)
		}
	}
}
