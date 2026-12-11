package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/infrastructure/localfs"
	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

type bindTestMedia struct{}

func (bindTestMedia) Name() string                 { return "bind-test" }
func (bindTestMedia) Save(string, io.Reader) error { return nil }
func (bindTestMedia) Delete(string) error          { return nil }
func (bindTestMedia) URL(string) string            { return "" }

var _ media.Storage = bindTestMedia{}

func TestResolveAndBindMediaStorage_UsesRegistered(t *testing.T) {
	app := &plugin.App{}
	registered := bindTestMedia{}
	app.RegisterMediaStorage(registered)
	got, err := resolveAndBindMediaStorage(app, &config.Config{
		Media: config.MediaConfig{Storage: "local"},
	})
	if err != nil {
		t.Fatalf("resolveAndBindMediaStorage: %v", err)
	}
	if got != registered {
		t.Fatal("must return plugin-registered storage")
	}
	bound, ok := app.BoundMediaStorage()
	if !ok || bound != registered {
		t.Fatalf("BoundMediaStorage = (%v, %v)", bound, ok)
	}
}

func TestCheckLocalMediaWritable_SkipsOtherDrivers(t *testing.T) {
	if err := checkLocalMediaWritable(bindTestMedia{}); err != nil {
		t.Fatalf("non-local storage: %v", err)
	}
}

func TestCheckLocalMediaWritable_ReadOnlyBaseStops(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	ro := t.TempDir()
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })
	base := filepath.Join(ro, "public", "media")
	st, err := localfs.NewWithSecret(base, "/media", []byte("unit-test-sign-secret-32-bytes!!"))
	if err != nil {
		t.Fatal(err)
	}
	err = checkLocalMediaWritable(st)
	if err == nil {
		t.Fatal("want startup error for read-only media directory")
	}
	if !strings.Contains(err.Error(), base) {
		t.Fatalf("error %q does not name %q", err, base)
	}
}
