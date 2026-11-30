package admin_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	themeapp "github.com/akarso/shopanda/internal/application/theme"
	domconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/legal"
	domtheme "github.com/akarso/shopanda/internal/domain/theme"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/logger"
)

type themesMemConfig map[string]interface{}

func (m themesMemConfig) Get(_ context.Context, key string) (interface{}, error) {
	v, ok := m[key]
	if !ok {
		return nil, nil
	}
	return v, nil
}
func (m themesMemConfig) Set(_ context.Context, key string, value interface{}) error {
	m[key] = value
	return nil
}
func (m themesMemConfig) SetMany(_ context.Context, entries map[string]interface{}) error {
	for k, v := range entries {
		m[k] = v
	}
	return nil
}
func (m themesMemConfig) Delete(_ context.Context, key string) error {
	delete(m, key)
	return nil
}
func (m themesMemConfig) All(context.Context) ([]domconfig.Entry, error) { return nil, nil }

func writeLoadableThemesTree(t *testing.T) (root, fallback string) {
	t.Helper()
	root = t.TempDir()
	for _, name := range []string{"default", "child"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "name: " + name + "\n"
		if name == "child" {
			body += "parent: ../default\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "templates", "home.html"), []byte(`{{ define "content" }}x{{ end }}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, filepath.Join(root, "default")
}

func withThemesStoreScope(req *http.Request, storeID string) *http.Request {
	ctx := (&adminapp.AdminContext{StoreID: storeID}).WithContext(req.Context())
	return req.WithContext(ctx)
}

func TestThemesAdminHandler_ListAndActivate(t *testing.T) {
	t.Parallel()
	root, fallback := writeLoadableThemesTree(t)
	cfg := themesMemConfig{}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: fallback,
		Config:    cfg,
		ProbeLoad: func(path string) error {
			_, err := themeapp.Load(path)
			return err
		},
	}
	h := admin.NewThemesAdminHandlerWithAuditor(cat, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))
	var reloaded []string
	h.OnActivated = func(storeID, path, code string) error {
		reloaded = append(reloaded, storeID+"|"+path+"|"+code)
		return nil
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/themes", nil)
	req = withThemesStoreScope(req, "store-1")
	rr := httptest.NewRecorder()
	h.List()(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rr.Code, rr.Body.String())
	}
	var listEnvelope struct {
		Data struct {
			Themes []struct {
				Code string `json:"code"`
			} `json:"themes"`
			Active struct {
				Code    string `json:"code"`
				Path    string `json:"path"`
				Warning string `json:"warning"`
			} `json:"active"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &listEnvelope); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, th := range listEnvelope.Data.Themes {
		if th.Code == "default" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected default in %+v", listEnvelope.Data.Themes)
	}
	if listEnvelope.Data.Active.Path != "" {
		t.Fatalf("path must be omitted from JSON, got %q", listEnvelope.Data.Active.Path)
	}
	if listEnvelope.Data.Active.Code != "default" {
		t.Fatalf("active code=%q", listEnvelope.Data.Active.Code)
	}

	body, _ := json.Marshal(map[string]string{"code": "child"})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/themes/active", bytes.NewReader(body))
	req = withThemesStoreScope(req, "store-1")
	rr = httptest.NewRecorder()
	h.Activate()(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("activate status=%d body=%s", rr.Code, rr.Body.String())
	}
	wantPath := filepath.Join(root, "child")
	key := legal.ScopedConfigKey("store-1", domtheme.ActiveThemeConfigKey)
	if cfg[key] != "child" {
		t.Fatalf("config=%v", cfg[key])
	}
	if len(reloaded) != 1 || reloaded[0] != "store-1|"+wantPath+"|child" {
		t.Fatalf("reloaded=%v", reloaded)
	}

	body, _ = json.Marshal(map[string]string{"code": "nope"})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/themes/active", bytes.NewReader(body))
	req = withThemesStoreScope(req, "store-1")
	rr = httptest.NewRecorder()
	h.Activate()(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown code status=%d body=%s", rr.Code, rr.Body.String())
	}
}

func TestThemesAdminHandler_Activate_UnloadableDoesNotPersist(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	broken := filepath.Join(root, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "theme.yaml"), []byte("name: broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeLoadableThemesTreeInto(t, root) // adds default+child

	cfg := themesMemConfig{}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: filepath.Join(root, "default"),
		Config:    cfg,
		ProbeLoad: func(path string) error {
			_, err := themeapp.Load(path)
			return err
		},
	}
	h := admin.NewThemesAdminHandlerWithAuditor(cat, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))
	called := false
	h.OnActivated = func(string, string, string) error {
		called = true
		return nil
	}

	body, _ := json.Marshal(map[string]string{"code": "broken"})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/themes/active", bytes.NewReader(body))
	req = withThemesStoreScope(req, "store-1")
	rr := httptest.NewRecorder()
	h.Activate()(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	key := legal.ScopedConfigKey("store-1", domtheme.ActiveThemeConfigKey)
	if _, ok := cfg[key]; ok {
		t.Fatal("config must not be set")
	}
	if called {
		t.Fatal("OnActivated must not run")
	}
}

func TestThemesAdminHandler_OnActivatedReceivesStoreID(t *testing.T) {
	t.Parallel()
	root, fallback := writeLoadableThemesTree(t)
	cfg := themesMemConfig{}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: fallback,
		Config:    cfg,
		ProbeLoad: func(path string) error {
			_, err := themeapp.Load(path)
			return err
		},
	}
	h := admin.NewThemesAdminHandlerWithAuditor(cat, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))
	var gotStore, gotCode string
	h.OnActivated = func(storeID, _, code string) error {
		gotStore = storeID
		gotCode = code
		return nil
	}
	body, _ := json.Marshal(map[string]string{"code": "default"})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/themes/active", bytes.NewReader(body))
	req = withThemesStoreScope(req, "other-store")
	rr := httptest.NewRecorder()
	h.Activate()(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if gotStore != "other-store" {
		t.Fatalf("storeID=%q", gotStore)
	}
	if gotCode != "default" {
		t.Fatalf("code=%q", gotCode)
	}
}

func TestThemesAdminHandler_OnActivatedFailureRestoresConfig(t *testing.T) {
	t.Parallel()
	root, fallback := writeLoadableThemesTree(t)
	cfg := themesMemConfig{}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: fallback,
		Config:    cfg,
		ProbeLoad: func(path string) error {
			_, err := themeapp.Load(path)
			return err
		},
	}
	h := admin.NewThemesAdminHandlerWithAuditor(cat, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))
	h.OnActivated = func(string, string, string) error {
		return fmt.Errorf("reload boom")
	}

	body, _ := json.Marshal(map[string]string{"code": "default"})
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/themes/active", bytes.NewReader(body))
	req = withThemesStoreScope(req, "store-1")
	rr := httptest.NewRecorder()
	h.Activate()(rr, req)
	if rr.Code == http.StatusOK {
		t.Fatal("expected error status")
	}
	key := legal.ScopedConfigKey("store-1", domtheme.ActiveThemeConfigKey)
	if _, ok := cfg[key]; ok {
		t.Fatalf("config must be restored to empty, got %v", cfg[key])
	}

	// Prior value restored
	cfg[key] = "child"
	body, _ = json.Marshal(map[string]string{"code": "default"})
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/themes/active", bytes.NewReader(body))
	req = withThemesStoreScope(req, "store-1")
	rr = httptest.NewRecorder()
	h.Activate()(rr, req)
	if cfg[key] != "child" {
		t.Fatalf("previous code not restored: %v", cfg[key])
	}
}

func TestThemesAdminHandler_Screenshot(t *testing.T) {
	t.Parallel()
	root, fallback := writeLoadableThemesTree(t)
	pngPath := filepath.Join(root, "default", "screenshot.png")
	// minimal PNG header bytes are enough for ServeFile
	if err := os.WriteFile(pngPath, []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	}, 0o644); err != nil {
		t.Fatal(err)
	}
	cat := &themeapp.Catalog{
		ThemesDir: root,
		ThemePath: fallback,
		Config:    themesMemConfig{},
	}
	h := admin.NewThemesAdminHandlerWithAuditor(cat, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/themes/default/screenshot", nil)
	req.SetPathValue("code", "default")
	rr := httptest.NewRecorder()
	h.Screenshot()(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "image/png") {
		t.Fatalf("Content-Type=%q", ct)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/themes/child/screenshot", nil)
	req.SetPathValue("code", "child")
	rr = httptest.NewRecorder()
	h.Screenshot()(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("missing screenshot status=%d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/themes/../etc/screenshot", nil)
	req.SetPathValue("code", "../etc")
	rr = httptest.NewRecorder()
	h.Screenshot()(rr, req)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unsafe code status=%d", rr.Code)
	}

	// Symlink directory under themes_dir must not be served via screenshot GET
	// (Scan skips it; handler must also refuse).
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "screenshot.png"), []byte{0x89, 0x50}, 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Skip("symlink not supported")
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/themes/linked/screenshot", nil)
	req.SetPathValue("code", "linked")
	rr = httptest.NewRecorder()
	h.Screenshot()(rr, req)
	if rr.Code == http.StatusOK {
		t.Fatal("symlink theme dir must not serve screenshot")
	}
}

func writeLoadableThemesTreeInto(t *testing.T, root string) {
	t.Helper()
	for _, name := range []string{"default", "child"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(dir, "templates"), 0o755); err != nil {
			t.Fatal(err)
		}
		body := "name: " + name + "\n"
		if name == "child" {
			body += "parent: ../default\n"
		}
		if err := os.WriteFile(filepath.Join(dir, "theme.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "templates", "home.html"), []byte(`{{ define "content" }}x{{ end }}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
