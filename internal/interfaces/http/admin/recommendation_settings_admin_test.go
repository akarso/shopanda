package admin_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	appconfig "github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

func TestConfigAdmin_SimilarProductsSwitch(t *testing.T) {
	repo := newMockConfigRepo()
	var savedKeys []string
	h := testConfigAdminHandler(repo, func(context.Context, admin.SMTPTestConfig, string) error { return nil }).
		WithAfterSave(func(_ context.Context, keys []string) error {
			savedKeys = append(savedKeys, keys...)
			return nil
		})

	// Unset reads as on.
	rec := httptest.NewRecorder()
	h.Get().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/config?group=marketing", nil))
	var envelope struct {
		Data struct {
			Entries map[string]interface{} `json:"entries"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Entries["marketing.similar_products.enabled"] != true {
		t.Fatalf("default = %v, want true; body %s", envelope.Data.Entries["marketing.similar_products.enabled"], rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/config", strings.NewReader(`{"entries":{"marketing.similar_products.enabled":false}}`))
	h.Update().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", rec.Code, rec.Body.String())
	}
	if repo.entries["marketing.similar_products.enabled"] != false {
		t.Fatalf("stored = %v, want false", repo.entries["marketing.similar_products.enabled"])
	}
	if len(savedKeys) != 1 || savedKeys[0] != "marketing.similar_products.enabled" {
		t.Fatalf("after-save keys = %v", savedKeys)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/config", strings.NewReader(`{"entries":{"marketing.similar_products.enabled":"no"}}`))
	h.Update().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-boolean: status = %d, want 422", rec.Code)
	}
}

func TestAdminHandler_RecommendationSettingsPage(t *testing.T) {
	h := newAdminHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin", nil))
	if !strings.Contains(rec.Body.String(), `href="/admin/marketing/recommendations"`) {
		t.Fatal("sidebar must link Marketing → Recommendations")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/admin.js", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`"/admin/marketing/recommendations": { title: "Recommendations", render: renderRecommendationSettingsPage`,
		"function renderRecommendationSettingsForm",
		"marketing.similar_products.enabled",
		"similar_products_enabled",
		"Show similar products on the product page",
		"Failed to load recommendation settings.",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("admin.js missing %q", want)
		}
	}
}

// A plugin settings registry must not make core keys unsavable: before the
// fix every core key failed with "plugin: unknown config key".
func TestConfigAdmin_CoreKeySavesWithPluginRegistry(t *testing.T) {
	repo := newMockConfigRepo()
	cfg := &appconfig.Config{}
	pluginReg := plugin.NewConfigRegistry()
	if err := pluginReg.Register(plugin.ConfigDefinition{
		Plugin: "example/demo",
		Fields: []plugin.ConfigField{{
			Key: "plugins.example.fee_minor_units", Label: "Fee", Type: plugin.ConfigFieldInt,
			Get: func(c *appconfig.Config) interface{} { return c.Plugins.Example.FeeMinorUnits },
			Apply: func(c *appconfig.Config, value interface{}) error {
				return applyTestPluginFeeMinorUnits(c, value, false)
			},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	h := admin.NewConfigAdminHandler(repo, cfg, func(context.Context, admin.SMTPTestConfig, string) error { return nil }, adminapp.NewAuditor(logger.NewWithWriter(io.Discard, "error")), pluginReg)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/config", strings.NewReader(`{"entries":{"marketing.similar_products.enabled":false,"plugins.example.fee_minor_units":300}}`))
	h.Update().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body %s", rec.Code, rec.Body.String())
	}
	if repo.entries["marketing.similar_products.enabled"] != false || cfg.Plugins.Example.FeeMinorUnits != 300 {
		t.Fatalf("stored %v, runtime fee %d", repo.entries["marketing.similar_products.enabled"], cfg.Plugins.Example.FeeMinorUnits)
	}
}
