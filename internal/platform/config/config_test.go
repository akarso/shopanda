package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/platform/jwt"
	"github.com/akarso/shopanda/internal/platform/jwt/jwttest"
)

// withTestBaseURL sets a valid PublicBaseURL via env so tests that don't
// exercise PublicBaseURL logic are not affected by wildcard-host rejection.
// It also sets a valid JWT secret and enables SHOPANDA_DEV_MODE so default
// sslmode=disable on localhost passes secure-by-default checks.
func withTestBaseURL(t *testing.T) {
	t.Helper()
	t.Setenv("SHOPANDA_SERVER_PUBLIC_BASE_URL", "http://test.localhost:8080")
	t.Setenv("SHOPANDA_AUTH_JWT_SECRET", jwttest.TestSecret)
	ensureTestDevMode(t)
}

func TestLoad_Defaults(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Server.Host != "0.0.0.0" {
		t.Errorf("Server.Host = %q, want %q", cfg.Server.Host, "0.0.0.0")
	}
	if cfg.Server.Port != 8080 {
		t.Errorf("Server.Port = %d, want %d", cfg.Server.Port, 8080)
	}
	if cfg.Database.Name != "shopanda" {
		t.Errorf("Database.Name = %q, want %q", cfg.Database.Name, "shopanda")
	}
	if cfg.Log.Level != "info" {
		t.Errorf("Log.Level = %q, want %q", cfg.Log.Level, "info")
	}
	if !cfg.RateLimit.Enabled {
		t.Error("RateLimit.Enabled = false, want true by default")
	}
	if cfg.RateLimit.Driver != "memory" {
		t.Errorf("RateLimit.Driver = %q, want memory by default", cfg.RateLimit.Driver)
	}
	if cfg.RateLimit.OnError != "open" {
		t.Errorf("RateLimit.OnError = %q, want open by default", cfg.RateLimit.OnError)
	}
	if cfg.RateLimit.Default.Rate != 10 || cfg.RateLimit.Default.Burst != 20 {
		t.Errorf("RateLimit.Default = {%v,%d}, want {10,20}", cfg.RateLimit.Default.Rate, cfg.RateLimit.Default.Burst)
	}
	if !cfg.Auth.Lockout.Enabled {
		t.Error("Auth.Lockout.Enabled = false, want true by default")
	}
	if cfg.Auth.Lockout.Store != "cache" {
		t.Errorf("Auth.Lockout.Store = %q, want cache", cfg.Auth.Lockout.Store)
	}
	if cfg.Auth.Lockout.MaxFailures != 10 {
		t.Errorf("Auth.Lockout.MaxFailures = %d, want 10", cfg.Auth.Lockout.MaxFailures)
	}
	if cfg.Auth.Lockout.Window != "15m" {
		t.Errorf("Auth.Lockout.Window = %q, want 15m", cfg.Auth.Lockout.Window)
	}
	if cfg.HTTP.MaxBodyBytes != DefaultHTTPMaxBodyBytes {
		t.Errorf("HTTP.MaxBodyBytes = %d, want %d", cfg.HTTP.MaxBodyBytes, DefaultHTTPMaxBodyBytes)
	}
	if cfg.HTTP.MediaMaxBodyBytes != DefaultHTTPMediaMaxBodyBytes {
		t.Errorf("HTTP.MediaMaxBodyBytes = %d, want %d", cfg.HTTP.MediaMaxBodyBytes, DefaultHTTPMediaMaxBodyBytes)
	}
	if cfg.StoreCredit.MaxIssueAmount != DefaultStoreCreditMaxIssueAmount {
		t.Errorf("StoreCredit.MaxIssueAmount = %d, want %d", cfg.StoreCredit.MaxIssueAmount, DefaultStoreCreditMaxIssueAmount)
	}
	if cfg.Cache.FullPage.Enabled {
		t.Error("Cache.FullPage.Enabled = true, want false by default")
	}
}

func TestHTTPConfig_MediaCapIndependentOfMaxBody(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
http:
  max_body_bytes: 52428800
  media_max_body_bytes: 10485760
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.HTTP.MaxBodyBytes != 52428800 {
		t.Errorf("MaxBodyBytes = %d, want 52428800", cfg.HTTP.MaxBodyBytes)
	}
	if cfg.HTTP.MediaMaxBodyBytes != 10485760 {
		t.Errorf("MediaMaxBodyBytes = %d, want 10485760 (must not be raised to match max_body)", cfg.HTTP.MediaMaxBodyBytes)
	}
}

// PR-1962c: the PDF limit, its env override, and the upload body cap.
func TestHTTPConfig_MediaPDFMaxBytes(t *testing.T) {
	withTestBaseURL(t)
	cfg, err := loadCfg(t, writeYAML(t, "http: {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.MediaPDFMaxBytes != 20<<20 || DefaultHTTPMediaPDFMaxBytes != 20<<20 {
		t.Fatalf("default = %d", cfg.HTTP.MediaPDFMaxBytes)
	}
	if got := cfg.HTTP.MediaUploadBodyBytes(); got != 20<<20+64<<10 {
		t.Fatalf("body cap = %d", got)
	}
	if got := Flatten(cfg)["http.media_pdf_max_bytes"]; got != "20971520" {
		t.Fatalf("flatten = %q", got)
	}
	cfg, err = loadCfg(t, writeYAML(t, "http:\n  media_max_body_bytes: 50000000\n  media_pdf_max_bytes: 3000000\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTP.MediaPDFMaxBytes != 3000000 || cfg.HTTP.MediaUploadBodyBytes() != 50000000+64<<10 {
		t.Fatalf("yaml = %d, cap %d", cfg.HTTP.MediaPDFMaxBytes, cfg.HTTP.MediaUploadBodyBytes())
	}
	t.Setenv("SHOPANDA_HTTP_MEDIA_PDF_MAX_BYTES", "1234")
	cfg, err = loadCfg(t, writeYAML(t, "http:\n  media_pdf_max_bytes: 3000000\n"))
	if err != nil || cfg.HTTP.MediaPDFMaxBytes != 1234 {
		t.Fatalf("env = %d %v", cfg.HTTP.MediaPDFMaxBytes, err)
	}
	t.Setenv("SHOPANDA_HTTP_MEDIA_PDF_MAX_BYTES", "-5")
	cfg, err = loadCfg(t, writeYAML(t, "http:\n  media_pdf_max_bytes: 0\n"))
	if err != nil || cfg.HTTP.MediaPDFMaxBytes != DefaultHTTPMediaPDFMaxBytes {
		t.Fatalf("bad env and zero fall back to the default: %d %v", cfg.HTTP.MediaPDFMaxBytes, err)
	}
}

func TestLoad_YAMLOverridesDefaults(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
server:
  port: 9090
log:
  level: debug
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Server.Port != 9090 {
		t.Errorf("Server.Port = %d, want %d", cfg.Server.Port, 9090)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want %q", cfg.Log.Level, "debug")
	}
	// Defaults preserved for fields not in YAML
	if cfg.Server.Host != "0.0.0.0" {
		t.Errorf("Server.Host = %q, want %q", cfg.Server.Host, "0.0.0.0")
	}
}

func TestLoad_CatalogVisibilityEnforce(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
catalog:
  visibility:
    enforce: true
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.Catalog.Visibility.Enforce {
		t.Fatal("Catalog.Visibility.Enforce = false, want true from YAML")
	}
	if got := Get("catalog.visibility.enforce"); got != "true" {
		t.Fatalf("Get(catalog.visibility.enforce) = %q, want true", got)
	}
}

func TestLoad_EnvOverridesYAML(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
server:
  port: 9090
database:
  host: yamlhost
`
	path := writeYAML(t, yaml)

	t.Setenv("SHOPANDA_SERVER_PORT", "7070")
	t.Setenv("SHOPANDA_DATABASE_HOST", "envhost")
	t.Setenv("SHOPANDA_DATABASE_SSLMODE", "require")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Server.Port != 7070 {
		t.Errorf("Server.Port = %d, want %d", cfg.Server.Port, 7070)
	}
	if cfg.Database.Host != "envhost" {
		t.Errorf("Database.Host = %q, want %q", cfg.Database.Host, "envhost")
	}
}

func TestGet_DotNotation(t *testing.T) {
	yaml := `
server:
  host: "127.0.0.1"
  port: 3000
log:
  level: warn
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	tests := []struct {
		key  string
		want string
	}{
		{"server.host", "127.0.0.1"},
		{"server.port", "3000"},
		{"log.level", "warn"},
		{"nonexistent", ""},
	}

	for _, tt := range tests {
		got := Get(tt.key)
		if got != tt.want {
			t.Errorf("Get(%q) = %q, want %q", tt.key, got, tt.want)
		}
	}
}

func TestGetOrDefault(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
server:
  port: 3000
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if v := GetOrDefault("server.port", "8080"); v != "3000" {
		t.Errorf("GetOrDefault existing = %q, want %q", v, "3000")
	}
	if v := GetOrDefault("missing.key", "fallback"); v != "fallback" {
		t.Errorf("GetOrDefault missing = %q, want %q", v, "fallback")
	}
}

func TestGetInt(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
server:
  port: 5000
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if v := GetInt("server.port"); v != 5000 {
		t.Errorf("GetInt = %d, want %d", v, 5000)
	}
	if v := GetInt("missing"); v != 0 {
		t.Errorf("GetInt missing = %d, want %d", v, 0)
	}
}

func TestDatabaseDSN(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
database:
  host: localhost
  port: 5432
  user: shopanda
  password: secret
  name: shopanda
  sslmode: disable
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "postgres://shopanda:secret@localhost:5432/shopanda?sslmode=disable"
	if got := cfg.Database.DSN(); got != want {
		t.Errorf("DSN() = %q, want %q", got, want)
	}
}

func TestDatabaseDSN_EscapesReservedCharacters(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
database:
  host: 127.0.0.1
  port: 5432
  user: shop:anda
  password: s%v2M+aa
  name: shopanda
  sslmode: disable
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "postgres://shop%3Aanda:s%25v2M+aa@127.0.0.1:5432/shopanda?sslmode=disable"
	if got := cfg.Database.DSN(); got != want {
		t.Errorf("DSN() = %q, want %q", got, want)
	}
}

func TestDatabaseDSN_IPv6Host(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
database:
  host: "::1"
  port: 5432
  user: shopanda
  password: secret
  name: shopanda
  sslmode: disable
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "postgres://shopanda:secret@[::1]:5432/shopanda?sslmode=disable"
	if got := cfg.Database.DSN(); got != want {
		t.Errorf("DSN() = %q, want %q", got, want)
	}
}

func TestDatabaseDSN_EnvOverride(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	t.Setenv("DATABASE_URL", "postgres://override:5433/other")

	got := DatabaseDSN(cfg)
	if got != "postgres://override:5433/other" {
		t.Errorf("DatabaseDSN() = %q, want env override", got)
	}
}

func TestDatabaseDSN_EnvOverride_RepairsInvalidUserinfo(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	t.Setenv("DATABASE_URL", "postgres://shopanda:s%v2M+aa@127.0.0.1:5432/shopanda?sslmode=disable")

	want := "postgres://shopanda:s%25v2M+aa@127.0.0.1:5432/shopanda?sslmode=disable"
	if got := DatabaseDSN(cfg); got != want {
		t.Errorf("DatabaseDSN() = %q, want %q", got, want)
	}
}

func TestDatabaseDSN_EnvOverride_RepairFailureFallsBackToRaw(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	t.Setenv("DATABASE_URL", "notaurl")

	want := "notaurl"
	if got := DatabaseDSN(cfg); got != want {
		t.Errorf("DatabaseDSN() = %q, want %q", got, want)
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	dir := t.TempDir()
	_, err := loadIsolated(t, filepath.Join(dir, "config.yaml"))
	if err == nil {
		t.Error("Load() expected error for missing file")
	}
}

func TestLoad_InvalidYAML(t *testing.T) {
	path := writeYAML(t, "{{invalid yaml")

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Error("Load() expected error for invalid YAML")
	}
}

func TestConfigString_RedactsPassword(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
database:
  password: supersecret
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	s := cfg.String()
	if strings.Contains(s, "supersecret") {
		t.Error("String() should not contain the actual password")
	}
	if !strings.Contains(s, "***") {
		t.Error("String() should contain redacted password marker")
	}
}

// writeYAML creates a temp config file and returns its path.
func writeYAML(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if content == "" {
		content = "# empty config — defaults apply\n"
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return path
}

// loadCfg is a test helper that calls Load and unwraps the Config from the result.
// It uses t.Chdir so the CWD .env fallback cannot pick up stray files.
func loadCfg(t *testing.T, path string) (*Config, error) {
	t.Helper()
	ensureTestJWTSecret(t)
	t.Chdir(filepath.Dir(path))
	res, err := Load(path)
	if err != nil {
		return nil, err
	}
	return res.Config, nil
}

// loadIsolated calls Load in an isolated CWD so the .env fallback cannot
// reach the developer's checkout. Use this instead of bare Load(path) calls.
func loadIsolated(t *testing.T, path string) (*LoadResult, error) {
	t.Helper()
	ensureTestJWTSecret(t)
	t.Chdir(filepath.Dir(path))
	return Load(path)
}

func ensureTestJWTSecret(t *testing.T) {
	t.Helper()
	// Always override — a weak leftover env must not break unrelated Load tests.
	t.Setenv("SHOPANDA_AUTH_JWT_SECRET", jwttest.TestSecret)
	ensureTestLocalSignSecret(t)
	ensureTestDevMode(t)
}

// ensureTestLocalSignSecret satisfies the media.local.sign_secret gate when
// tests clear SHOPANDA_DEV_MODE to assert other secure-default failures.
// Does not override an explicitly set value (including empty) so sign_secret
// gate tests can clear or shorten the secret themselves.
func ensureTestLocalSignSecret(t *testing.T) {
	t.Helper()
	if _, set := os.LookupEnv("SHOPANDA_MEDIA_LOCAL_SIGN_SECRET"); set {
		return
	}
	t.Setenv("SHOPANDA_MEDIA_LOCAL_SIGN_SECRET", "unit-test-media-local-sign-secret-32b")
}

func ensureTestDevMode(t *testing.T) {
	t.Helper()
	// Allow default sslmode=disable on localhost unless the test already set DEV_MODE.
	if _, set := os.LookupEnv("SHOPANDA_DEV_MODE"); !set {
		t.Setenv("SHOPANDA_DEV_MODE", "true")
	}
}

func TestWebhooksConfig_SecretFromYAML(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
webhooks:
  secrets:
    stripe: "whsec_abc123"
    paypal: "pp_secret_xyz"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := cfg.Webhooks.Secret("stripe"); got != "whsec_abc123" {
		t.Errorf("Secret(stripe) = %q, want %q", got, "whsec_abc123")
	}
	if got := cfg.Webhooks.Secret("paypal"); got != "pp_secret_xyz" {
		t.Errorf("Secret(paypal) = %q, want %q", got, "pp_secret_xyz")
	}
	if got := cfg.Webhooks.Secret("unknown"); got != "" {
		t.Errorf("Secret(unknown) = %q, want empty", got)
	}
}

func TestWebhooksConfig_SecretFromEnv(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_WEBHOOKS_SECRET_STRIPE", "env_stripe_secret")
	t.Setenv("SHOPANDA_WEBHOOKS_SECRET_MANUAL", "env_manual_secret")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := cfg.Webhooks.Secret("stripe"); got != "env_stripe_secret" {
		t.Errorf("Secret(stripe) = %q, want %q", got, "env_stripe_secret")
	}
	if got := cfg.Webhooks.Secret("manual"); got != "env_manual_secret" {
		t.Errorf("Secret(manual) = %q, want %q", got, "env_manual_secret")
	}
}

func TestWebhooksConfig_EnvOverridesYAML(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
webhooks:
  secrets:
    stripe: "yaml_secret"
`
	path := writeYAML(t, yaml)

	t.Setenv("SHOPANDA_WEBHOOKS_SECRET_STRIPE", "env_override")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := cfg.Webhooks.Secret("stripe"); got != "env_override" {
		t.Errorf("Secret(stripe) = %q, want %q", got, "env_override")
	}
}

func TestWebhooksConfig_FlattenIncludesSecrets(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
webhooks:
  secrets:
    stripe: "whsec_flat"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	// Redacted, like every other secret-bearing field in flatten() —
	// cfg.Webhooks.Secret("stripe") (see TestWebhooksConfig_SecretFromYAML)
	// is the accessor that returns the raw value for webhook signing; this
	// dot-notation path must never expose it.
	if got := Get("webhooks.secrets.stripe"); got != "***" {
		t.Errorf("Get(webhooks.secrets.stripe) = %q, want redacted %q", got, "***")
	}
}

// PR-1924: webhooks.allow_unsigned_manual defaults to false; YAML, env and
// flatten all carry it.
func TestWebhooksConfig_AllowUnsignedManual(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")
	res, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if res.Config.Webhooks.AllowUnsignedManual {
		t.Fatal("AllowUnsignedManual default = true, want false")
	}
	if got := Get("webhooks.allow_unsigned_manual"); got != "false" {
		t.Errorf("Get(webhooks.allow_unsigned_manual) = %q, want false", got)
	}

	path = writeYAML(t, "webhooks:\n  allow_unsigned_manual: true\n")
	res, err = loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() yaml: %v", err)
	}
	if !res.Config.Webhooks.AllowUnsignedManual || Get("webhooks.allow_unsigned_manual") != "true" {
		t.Fatalf("yaml true: field=%v flat=%q", res.Config.Webhooks.AllowUnsignedManual, Get("webhooks.allow_unsigned_manual"))
	}

	t.Setenv("SHOPANDA_WEBHOOKS_ALLOW_UNSIGNED_MANUAL", "false")
	res, err = loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() env: %v", err)
	}
	if res.Config.Webhooks.AllowUnsignedManual {
		t.Fatal("env false over yaml true: want false")
	}
}

func TestLoad_CacheDriverDefault(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Cache.Driver != "postgres" {
		t.Errorf("Cache.Driver = %q, want %q", cfg.Cache.Driver, "postgres")
	}
	if cfg.Cache.FullPage.Enabled {
		t.Error("Cache.FullPage.Enabled = true, want false by default")
	}
}

func TestLoad_CacheDriverEnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_CACHE_DRIVER", "redis")
	t.Setenv("SHOPANDA_CACHE_REDIS_KEY_PREFIX", "shopanda")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Cache.Driver != "redis" {
		t.Errorf("Cache.Driver = %q, want %q", cfg.Cache.Driver, "redis")
	}
	if cfg.Cache.Redis.KeyPrefix != "shopanda" {
		t.Errorf("Cache.Redis.KeyPrefix = %q, want shopanda", cfg.Cache.Redis.KeyPrefix)
	}

	if v := Get("cache.driver"); v != "redis" {
		t.Errorf("Get(\"cache.driver\") = %q, want %q", v, "redis")
	}
	if v := Get("cache.redis.key_prefix"); v != "shopanda" {
		t.Errorf("Get(\"cache.redis.key_prefix\") = %q, want shopanda", v)
	}
}

func TestLoad_QueueDriverDefault(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Queue.Driver != "postgres" {
		t.Errorf("Queue.Driver = %q, want postgres", cfg.Queue.Driver)
	}
}

func TestLoad_QueueDriverEnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_QUEUE_DRIVER", "rabbitmq")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Queue.Driver != "rabbitmq" {
		t.Errorf("Queue.Driver = %q, want rabbitmq", cfg.Queue.Driver)
	}
}

func TestLoad_InvalidQueueDriver(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
queue:
  driver: invalid
`)

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for invalid queue.driver")
	}
	if !strings.Contains(err.Error(), "queue.driver") {
		t.Errorf("error = %q, want mention of queue.driver", err)
	}
}

func TestLoad_InvalidCacheDriver(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  driver: memcached
`)

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for invalid cache.driver")
	}
	if !strings.Contains(err.Error(), "cache.driver") {
		t.Errorf("error = %q, want mention of cache.driver", err)
	}
}

func TestLoad_InvalidMediaStorage(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
media:
  storage: gcs
`)

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for invalid media.storage")
	}
	if !strings.Contains(err.Error(), "media.storage") {
		t.Errorf("error = %q, want mention of media.storage", err)
	}
}

func TestConfigString_ContainsQueueDriver(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	s := cfg.String()
	if !strings.Contains(s, "queue.driver=postgres") {
		t.Errorf("String() = %q, should contain queue.driver=postgres", s)
	}
}

func TestConfigString_ContainsCacheDriver(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	s := cfg.String()
	if !strings.Contains(s, "cache.driver=postgres") {
		t.Errorf("String() = %q, should contain cache.driver=postgres", s)
	}
}

func TestLoad_PluginsExampleDisabledByDefault(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Plugins.Example.Enabled {
		t.Fatal("Plugins.Example.Enabled = true, want false by default")
	}
	if cfg.Plugins.GraphQL.Enabled {
		t.Fatal("Plugins.GraphQL.Enabled = true, want false by default")
	}
	if cfg.Plugins.Example.FeeMinorUnits != 0 {
		t.Fatalf("Plugins.Example.FeeMinorUnits = %d, want 0 by default", cfg.Plugins.Example.FeeMinorUnits)
	}
}

func TestLoad_PublicBaseURL_RejectsWildcardHost(t *testing.T) {
	path := writeYAML(t, "")

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for wildcard bind host without public_base_url")
	}
	if !strings.Contains(err.Error(), "wildcard bind address") {
		t.Errorf("error = %q, want mention of wildcard bind address", err)
	}
	if !strings.Contains(err.Error(), "SHOPANDA_SERVER_PUBLIC_BASE_URL") {
		t.Errorf("error = %q, want the env var to set", err)
	}
}

func TestLoad_PublicBaseURL_FallsBackFromNonWildcardHost(t *testing.T) {
	yaml := `
server:
  host: "127.0.0.1"
  port: 3000
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "http://127.0.0.1:3000"
	if cfg.Server.PublicBaseURL != want {
		t.Errorf("PublicBaseURL = %q, want %q", cfg.Server.PublicBaseURL, want)
	}
}

func TestLoad_PublicBaseURL_DefaultsSchemeToHTTPS(t *testing.T) {
	yaml := `
server:
  public_base_url: "shop.example.com"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "https://shop.example.com"
	if cfg.Server.PublicBaseURL != want {
		t.Errorf("PublicBaseURL = %q, want %q", cfg.Server.PublicBaseURL, want)
	}
}

func TestLoad_PublicBaseURL_StripsTrailingSlash(t *testing.T) {
	yaml := `
server:
  public_base_url: "https://shop.example.com/"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "https://shop.example.com"
	if cfg.Server.PublicBaseURL != want {
		t.Errorf("PublicBaseURL = %q, want %q", cfg.Server.PublicBaseURL, want)
	}
}

func TestLoad_PublicBaseURL_PreservesExplicitScheme(t *testing.T) {
	yaml := `
server:
  public_base_url: "http://localhost:3000"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "http://localhost:3000"
	if cfg.Server.PublicBaseURL != want {
		t.Errorf("PublicBaseURL = %q, want %q", cfg.Server.PublicBaseURL, want)
	}
}

func TestLoad_PublicBaseURL_EnvOverride(t *testing.T) {
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_SERVER_PUBLIC_BASE_URL", "shop.example.com/")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "https://shop.example.com"
	if cfg.Server.PublicBaseURL != want {
		t.Errorf("PublicBaseURL = %q, want %q", cfg.Server.PublicBaseURL, want)
	}
}

func TestLoad_PublicBaseURL_FlattenedKey(t *testing.T) {
	yaml := `
server:
  public_base_url: "https://shop.example.com"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if v := Get("server.public_base_url"); v != "https://shop.example.com" {
		t.Errorf("Get(server.public_base_url) = %q, want %q", v, "https://shop.example.com")
	}
}

func TestLoad_PublicBaseURL_RejectsUnsupportedScheme(t *testing.T) {
	yaml := `
server:
  public_base_url: "ftp://shop.example.com"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for unsupported scheme")
	}
	if !strings.Contains(err.Error(), "unsupported scheme") {
		t.Errorf("error = %q, want mention of unsupported scheme", err)
	}
}

func TestLoad_PublicBaseURL_RejectsQuery(t *testing.T) {
	yaml := `
server:
  public_base_url: "https://shop.example.com?foo=bar"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for query in URL")
	}
	if !strings.Contains(err.Error(), "query or fragment") {
		t.Errorf("error = %q, want mention of query or fragment", err)
	}
}

func TestLoad_PublicBaseURL_RejectsFragment(t *testing.T) {
	yaml := `
server:
  public_base_url: "https://shop.example.com#section"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err == nil {
		t.Fatal("Load() expected error for fragment in URL")
	}
	if !strings.Contains(err.Error(), "query or fragment") {
		t.Errorf("error = %q, want mention of query or fragment", err)
	}
}

func TestLoad_PublicBaseURL_PreservesPath(t *testing.T) {
	yaml := `
server:
  public_base_url: "https://example.com/shop/"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	want := "https://example.com/shop"
	if cfg.Server.PublicBaseURL != want {
		t.Errorf("PublicBaseURL = %q, want %q", cfg.Server.PublicBaseURL, want)
	}
}

func TestRateLimitConfig_FromYAML(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
cache:
  redis:
    url: redis://127.0.0.1:6379
    key_prefix: shopanda
rate_limit:
  enabled: true
  driver: redis
  on_error: closed
  default:
    rate: 50
    burst: 100
  per_route:
    - path_prefix: "/api/v1/auth/login"
      rate: 5
      burst: 10
      on_error: closed
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !cfg.RateLimit.Enabled {
		t.Error("RateLimit.Enabled = false, want true")
	}
	if cfg.RateLimit.Driver != "redis" {
		t.Errorf("Driver = %q, want redis", cfg.RateLimit.Driver)
	}
	if cfg.RateLimit.OnError != "closed" {
		t.Errorf("OnError = %q, want closed", cfg.RateLimit.OnError)
	}
	if cfg.RateLimit.Default.Rate != 50 {
		t.Errorf("Default.Rate = %v, want 50", cfg.RateLimit.Default.Rate)
	}
	if cfg.RateLimit.Default.Burst != 100 {
		t.Errorf("Default.Burst = %d, want 100", cfg.RateLimit.Default.Burst)
	}
	if len(cfg.RateLimit.PerRoute) != 1 {
		t.Fatalf("PerRoute len = %d, want 1", len(cfg.RateLimit.PerRoute))
	}
	pr := cfg.RateLimit.PerRoute[0]
	if pr.PathPrefix != "/api/v1/auth/login" {
		t.Errorf("PerRoute[0].PathPrefix = %q, want %q", pr.PathPrefix, "/api/v1/auth/login")
	}
	if pr.Rate != 5 {
		t.Errorf("PerRoute[0].Rate = %v, want 5", pr.Rate)
	}
	if pr.Burst != 10 {
		t.Errorf("PerRoute[0].Burst = %d, want 10", pr.Burst)
	}
}

func TestRateLimitConfig_EnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_RATE_LIMIT_ENABLED", "true")
	t.Setenv("SHOPANDA_RATE_LIMIT_DRIVER", "redis")
	t.Setenv("SHOPANDA_RATE_LIMIT_ON_ERROR", "closed")
	t.Setenv("SHOPANDA_CACHE_REDIS_URL", "redis://127.0.0.1:6379")
	t.Setenv("SHOPANDA_CACHE_REDIS_KEY_PREFIX", "shopanda")
	t.Setenv("SHOPANDA_RATE_LIMIT_DEFAULT_RATE", "25")
	t.Setenv("SHOPANDA_RATE_LIMIT_DEFAULT_BURST", "50")
	t.Setenv("SHOPANDA_RATE_LIMIT_REDIS_KEY_PREFIX", "limiter")
	t.Setenv("SHOPANDA_RATE_LIMIT_REDIS_POOL_SIZE", "32")
	t.Setenv("SHOPANDA_RATE_LIMIT_REDIS_URL", "redis://limiter:6379")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !cfg.RateLimit.Enabled {
		t.Error("RateLimit.Enabled = false, want true from env")
	}
	if cfg.RateLimit.Driver != "redis" {
		t.Errorf("Driver = %q, want redis from env", cfg.RateLimit.Driver)
	}
	if cfg.RateLimit.OnError != "closed" {
		t.Errorf("OnError = %q, want closed from env", cfg.RateLimit.OnError)
	}
	if cfg.RateLimit.Default.Rate != 25 {
		t.Errorf("Default.Rate = %v, want 25 from env", cfg.RateLimit.Default.Rate)
	}
	if cfg.RateLimit.Default.Burst != 50 {
		t.Errorf("Default.Burst = %d, want 50 from env", cfg.RateLimit.Default.Burst)
	}
	if cfg.RateLimit.Redis.KeyPrefix != "limiter" {
		t.Errorf("Redis.KeyPrefix = %q, want limiter from env", cfg.RateLimit.Redis.KeyPrefix)
	}
	if cfg.RateLimit.Redis.PoolSize != 32 {
		t.Errorf("Redis.PoolSize = %d, want 32 from env", cfg.RateLimit.Redis.PoolSize)
	}
	if cfg.RateLimit.Redis.URL != "redis://limiter:6379" {
		t.Errorf("Redis.URL = %q, want redis://limiter:6379 from env", cfg.RateLimit.Redis.URL)
	}
}

func TestRateLimitConfig_FlattenEntries(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
rate_limit:
  enabled: true
  default:
    rate: 10
    burst: 20
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := Get("rate_limit.enabled"); got != "true" {
		t.Errorf("Get(rate_limit.enabled) = %q, want %q", got, "true")
	}
	if got := Get("rate_limit.driver"); got != "memory" {
		t.Errorf("Get(rate_limit.driver) = %q, want %q", got, "memory")
	}
	if got := Get("rate_limit.on_error"); got != "open" {
		t.Errorf("Get(rate_limit.on_error) = %q, want %q", got, "open")
	}
	if got := Get("rate_limit.default.rate"); got != "10" {
		t.Errorf("Get(rate_limit.default.rate) = %q, want %q", got, "10")
	}
	if got := Get("rate_limit.default.burst"); got != "20" {
		t.Errorf("Get(rate_limit.default.burst) = %q, want %q", got, "20")
	}
	if got := Get("rate_limit.redis.key_prefix"); got != "" {
		t.Errorf("Get(rate_limit.redis.key_prefix) = %q, want empty", got)
	}
	if got := Get("rate_limit.redis.url"); got != "" {
		t.Errorf("Get(rate_limit.redis.url) = %q, want empty", got)
	}
	if got := Get("rate_limit.redis.pool_size"); got != "0" {
		t.Errorf("Get(rate_limit.redis.pool_size) = %q, want 0", got)
	}
}

func TestRateLimitConfig_EnvOverlay_IgnoresNonPositive(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
rate_limit:
  enabled: true
  default:
    rate: 50
    burst: 100
`
	path := writeYAML(t, yaml)

	// Non-positive values should be ignored.
	t.Setenv("SHOPANDA_RATE_LIMIT_DEFAULT_RATE", "0")
	t.Setenv("SHOPANDA_RATE_LIMIT_DEFAULT_BURST", "-5")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.RateLimit.Default.Rate != 50 {
		t.Errorf("Default.Rate = %v, want 50 (non-positive env should be ignored)", cfg.RateLimit.Default.Rate)
	}
	if cfg.RateLimit.Default.Burst != 100 {
		t.Errorf("Default.Burst = %d, want 100 (non-positive env should be ignored)", cfg.RateLimit.Default.Burst)
	}
}

func TestRateLimitConfig_DisabledRedisSkipsURLCheck(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
rate_limit:
  enabled: false
  driver: redis
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("disabled redis driver should not require a URL: %v", err)
	}
	if cfg.RateLimit.Driver != "redis" {
		t.Errorf("Driver = %q, want redis", cfg.RateLimit.Driver)
	}
}

func TestRateLimitConfig_BothRedisRequireCachePrefix(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  driver: redis
  redis:
    url: redis://127.0.0.1:6379
rate_limit:
  driver: redis
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("expected error when cache.driver=redis with empty cache prefix")
	}
	if !strings.Contains(err.Error(), "key_prefix") {
		t.Errorf("error = %q, want key_prefix", err)
	}
}

func TestCacheConfig_RedisRequiresKeyPrefix(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  driver: redis
  redis:
    url: redis://127.0.0.1:6379
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("expected error when cache.driver=redis with empty key_prefix")
	}
	if !strings.Contains(err.Error(), "key_prefix") {
		t.Errorf("error = %q, want key_prefix", err)
	}
}

func TestCacheConfig_RedisAcceptsNonEmptyKeyPrefix(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  driver: redis
  redis:
    url: redis://127.0.0.1:6379
    key_prefix: shopanda
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Cache.Redis.KeyPrefix != "shopanda" {
		t.Fatalf("KeyPrefix = %q, want shopanda", cfg.Cache.Redis.KeyPrefix)
	}
}

func TestRateLimitConfig_NegativePoolSize(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  redis:
    url: redis://127.0.0.1:6379
rate_limit:
  driver: redis
  redis:
    pool_size: -1
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("expected error for negative pool_size")
	}
	if !strings.Contains(err.Error(), "pool_size") {
		t.Errorf("error = %q, want pool_size", err)
	}
}

func TestRateLimitConfig_RedisAllowsEmptyCachePrefix(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  redis:
    url: redis://127.0.0.1:6379
rate_limit:
  driver: redis
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("empty cache prefix should be allowed: %v", err)
	}
	if got := cfg.RateLimit.RedisKeyPrefix(cfg.Cache.Redis.KeyPrefix); got != "shopanda" {
		t.Fatalf("RedisKeyPrefix = %q, want shopanda", got)
	}
}

func TestRateLimitConfig_RedisKeyPrefixOwnSetting(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  redis:
    url: redis://127.0.0.1:6379
    key_prefix: cachekeys
rate_limit:
  driver: redis
  redis:
    key_prefix: limiter
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RateLimit.Redis.KeyPrefix != "limiter" {
		t.Fatalf("Redis.KeyPrefix = %q, want limiter", cfg.RateLimit.Redis.KeyPrefix)
	}
	if got := cfg.RateLimit.RedisKeyPrefix(cfg.Cache.Redis.KeyPrefix); got != "limiter" {
		t.Fatalf("RedisKeyPrefix = %q, want limiter", got)
	}
}

func TestRateLimitConfig_RedisAllowsRateAboveBurst(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  redis:
    url: redis://127.0.0.1:6379
    key_prefix: shopanda
rate_limit:
  driver: redis
  default:
    rate: 100
    burst: 20
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RateLimit.Default.Rate != 100 || cfg.RateLimit.Default.Burst != 20 {
		t.Fatalf("default = %+v, want rate 100 burst 20", cfg.RateLimit.Default)
	}
}

func TestRateLimitConfig_RedisRequiresURLWhenCacheNotRedis(t *testing.T) {
	withTestBaseURL(t)
	t.Setenv("REDIS_URL", "")
	t.Setenv("SHOPANDA_CACHE_REDIS_URL", "")
	t.Setenv("SHOPANDA_RATE_LIMIT_REDIS_URL", "")
	path := writeYAML(t, `
cache:
  redis:
    key_prefix: shopanda
rate_limit:
  driver: redis
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("Load() expected error for redis driver without a Redis URL")
	}
	if !strings.Contains(err.Error(), "rate_limit.redis.url") {
		t.Errorf("error = %q, want mention of rate_limit.redis.url", err)
	}
}

func TestRateLimitConfig_RedisAcceptsDedicatedURLWithoutCacheURL(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
rate_limit:
  driver: redis
  redis:
    url: redis://127.0.0.1:6379
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.RateLimit.RedisURL(cfg.Cache.Redis.URL); got != "redis://127.0.0.1:6379" {
		t.Fatalf("RedisURL = %q, want dedicated url", got)
	}
}

func TestRateLimitConfig_DedicatedURLBeatsCacheURL(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
cache:
  redis:
    url: redis://cache:6379
rate_limit:
  driver: redis
  redis:
    url: redis://limiter:6379
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := cfg.RateLimit.RedisURL(cfg.Cache.Redis.URL); got != "redis://limiter:6379" {
		t.Fatalf("RedisURL = %q, want dedicated limiter url", got)
	}
}

func TestRateLimitConfig_REDIS_URLDoesNotOverrideCacheURL(t *testing.T) {
	withTestBaseURL(t)
	t.Setenv("SHOPANDA_RATE_LIMIT_REDIS_URL", "")
	t.Setenv("SHOPANDA_CACHE_REDIS_URL", "redis://cache:6379")
	t.Setenv("REDIS_URL", "redis://generic:6379")
	path := writeYAML(t, `
rate_limit:
  driver: redis
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.RateLimit.Redis.URL != "" {
		t.Fatalf("RateLimit.Redis.URL = %q, want empty (REDIS_URL must not look like a dedicated limiter URL)", cfg.RateLimit.Redis.URL)
	}
	if got := cfg.RateLimit.RedisURL(cfg.Cache.Redis.URL); got != "redis://cache:6379" {
		t.Fatalf("RedisURL = %q, want cache URL", got)
	}
}

func TestRateLimitConfig_REDIS_URLFillsLimiterViaCacheWhenCacheURLEmpty(t *testing.T) {
	withTestBaseURL(t)
	t.Setenv("SHOPANDA_RATE_LIMIT_REDIS_URL", "")
	t.Setenv("SHOPANDA_CACHE_REDIS_URL", "")
	t.Setenv("REDIS_URL", "redis://generic:6379")
	path := writeYAML(t, `
rate_limit:
  driver: redis
`)
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Cache.Redis.URL != "redis://generic:6379" {
		t.Fatalf("Cache.Redis.URL = %q, want REDIS_URL", cfg.Cache.Redis.URL)
	}
	if cfg.RateLimit.Redis.URL != "" {
		t.Fatalf("RateLimit.Redis.URL = %q, want empty", cfg.RateLimit.Redis.URL)
	}
	if got := cfg.RateLimit.RedisURL(cfg.Cache.Redis.URL); got != "redis://generic:6379" {
		t.Fatalf("RedisURL = %q, want REDIS_URL via cache fallback", got)
	}
}

func TestRateLimitConfig_UnsupportedOnError(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
rate_limit:
  on_error: panic
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("Load() expected error for unsupported rate_limit.on_error")
	}
	if !strings.Contains(err.Error(), "on_error") {
		t.Errorf("error = %q, want mention of on_error", err)
	}
}

func TestRateLimitConfig_UnsupportedDriver(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
rate_limit:
  driver: memcached
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("Load() expected error for unsupported rate_limit.driver")
	}
	if !strings.Contains(err.Error(), "rate_limit.driver") {
		t.Errorf("error = %q, want mention of rate_limit.driver", err)
	}
}

func TestAuthLockoutConfig_EnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_AUTH_LOCKOUT_ENABLED", "false")
	t.Setenv("SHOPANDA_AUTH_LOCKOUT_STORE", "memory")
	t.Setenv("SHOPANDA_AUTH_LOCKOUT_MAX_FAILURES", "7")
	t.Setenv("SHOPANDA_AUTH_LOCKOUT_WINDOW", "30m")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Auth.Lockout.Enabled {
		t.Error("Lockout.Enabled = true, want false from env")
	}
	if cfg.Auth.Lockout.Store != "memory" {
		t.Errorf("Lockout.Store = %q, want memory", cfg.Auth.Lockout.Store)
	}
	if cfg.Auth.Lockout.MaxFailures != 7 {
		t.Errorf("Lockout.MaxFailures = %d, want 7", cfg.Auth.Lockout.MaxFailures)
	}
	if cfg.Auth.Lockout.Window != "30m" {
		t.Errorf("Lockout.Window = %q, want 30m", cfg.Auth.Lockout.Window)
	}
}

func TestAuthJWTSecret_RejectsEmptyAndShort(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")
	t.Chdir(filepath.Dir(path))

	for _, secret := range []string{"", "short", "0123456789abcdef"} {
		t.Setenv("SHOPANDA_AUTH_JWT_SECRET", secret)
		_, err := Load(path)
		if err == nil || !strings.Contains(err.Error(), jwt.EnvJWTSecret) {
			t.Fatalf("secret=%q: err=%v, want %s", secret, err, jwt.EnvJWTSecret)
		}
	}
}

func TestAuthJWTSecret_AcceptsInstallerHex(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")
	t.Chdir(filepath.Dir(path))
	// Load directly — loadCfg/ensureTestJWTSecret would overwrite the newline secret.
	t.Setenv("SHOPANDA_AUTH_JWT_SECRET", jwttest.TestSecret+"\n")

	res, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if res.Config.Auth.JWTSecret != jwttest.TestSecret {
		t.Fatalf("JWTSecret = %q, want trimmed installer hex", res.Config.Auth.JWTSecret)
	}
}

func TestAuthLockoutConfig_InvalidStore(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
auth:
  lockout:
    store: redis
`)
	_, err := loadCfg(t, path)
	if err == nil {
		t.Fatal("expected error for unsupported lockout store")
	}
}

func TestAuthLockoutConfig_InvalidWindow(t *testing.T) {
	withTestBaseURL(t)
	for _, window := range []string{"15x", "0s"} {
		path := writeYAML(t, fmt.Sprintf(`
auth:
  lockout:
    window: %q
`, window))
		_, err := loadCfg(t, path)
		if err == nil {
			t.Fatalf("window %q: expected error", window)
		}
	}
}

// --- dotenv tests ---

func TestLoadDotEnv_SetsUnsetVars(t *testing.T) {
	dir := t.TempDir()
	dotenv := filepath.Join(dir, ".env")
	if err := os.WriteFile(dotenv, []byte("SHOPANDA_TEST_DOTENV_A=hello\nSHOPANDA_TEST_DOTENV_B=world\n"), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// Register for cleanup via t.Setenv, then unset so loadDotEnv can populate.
	t.Setenv("SHOPANDA_TEST_DOTENV_A", "")
	os.Unsetenv("SHOPANDA_TEST_DOTENV_A")
	t.Setenv("SHOPANDA_TEST_DOTENV_B", "")
	os.Unsetenv("SHOPANDA_TEST_DOTENV_B")

	loaded, err := loadDotEnv(dotenv)
	if err != nil {
		t.Fatalf("loadDotEnv error: %v", err)
	}
	if !loaded {
		t.Fatal("loadDotEnv returned false, want true")
	}
	if got := os.Getenv("SHOPANDA_TEST_DOTENV_A"); got != "hello" {
		t.Errorf("SHOPANDA_TEST_DOTENV_A = %q, want %q", got, "hello")
	}
	if got := os.Getenv("SHOPANDA_TEST_DOTENV_B"); got != "world" {
		t.Errorf("SHOPANDA_TEST_DOTENV_B = %q, want %q", got, "world")
	}
}

func TestLoadDotEnv_OSEnvTakesPrecedence(t *testing.T) {
	dir := t.TempDir()
	dotenv := filepath.Join(dir, ".env")
	if err := os.WriteFile(dotenv, []byte("SHOPANDA_TEST_DOTENV_PRIO=from_file\n"), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	t.Setenv("SHOPANDA_TEST_DOTENV_PRIO", "from_os")

	if _, err := loadDotEnv(dotenv); err != nil {
		t.Fatalf("loadDotEnv error: %v", err)
	}

	if got := os.Getenv("SHOPANDA_TEST_DOTENV_PRIO"); got != "from_os" {
		t.Errorf("got %q, want %q — OS env should win over .env file", got, "from_os")
	}
}

func TestLoadDotEnv_MissingFileReturnsFalse(t *testing.T) {
	loaded, err := loadDotEnv(filepath.Join(t.TempDir(), ".env"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if loaded {
		t.Error("loadDotEnv should return false for missing file")
	}
}

func TestLoadDotEnv_SkipsCommentsAndBlanks(t *testing.T) {
	dir := t.TempDir()
	dotenv := filepath.Join(dir, ".env")
	content := "# comment\n\n  \nSHOPANDA_TEST_DOTENV_C=value\n# another comment\n"
	if err := os.WriteFile(dotenv, []byte(content), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	t.Setenv("SHOPANDA_TEST_DOTENV_C", "")
	os.Unsetenv("SHOPANDA_TEST_DOTENV_C")

	if _, err := loadDotEnv(dotenv); err != nil {
		t.Fatalf("loadDotEnv error: %v", err)
	}
	if got := os.Getenv("SHOPANDA_TEST_DOTENV_C"); got != "value" {
		t.Errorf("got %q, want %q", got, "value")
	}
}

func TestParseDotEnvLine(t *testing.T) {
	tests := []struct {
		line    string
		wantKey string
		wantVal string
		wantOK  bool
	}{
		{`KEY=value`, "KEY", "value", true},
		{`KEY="quoted value"`, "KEY", "quoted value", true},
		{`KEY='single quoted'`, "KEY", "single quoted", true},
		{`export KEY=exported`, "KEY", "exported", true},
		{`KEY=`, "KEY", "", true},
		{`KEY=val=ue`, "KEY", "val=ue", true},
		{`# comment`, "", "", false},
		{`no_equals`, "", "", false},
		{`=no_key`, "", "", false},
	}

	for _, tt := range tests {
		key, val, ok := parseDotEnvLine(tt.line)
		if ok != tt.wantOK {
			t.Errorf("parseDotEnvLine(%q) ok = %v, want %v", tt.line, ok, tt.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if key != tt.wantKey {
			t.Errorf("parseDotEnvLine(%q) key = %q, want %q", tt.line, key, tt.wantKey)
		}
		if val != tt.wantVal {
			t.Errorf("parseDotEnvLine(%q) val = %q, want %q", tt.line, val, tt.wantVal)
		}
	}
}

func TestFrontendConfig_StorefrontHTML(t *testing.T) {
	cases := []struct {
		enabled bool
		mode    string
		want    bool
	}{
		{false, "ssr", false},
		{true, "ssr", true},
		{true, "", true},
		{true, "headless", false},
		{true, "HEADLESS", false},
		{false, "headless", false},
	}
	for _, tc := range cases {
		got := FrontendConfig{Enabled: tc.enabled, Mode: tc.mode}.StorefrontHTML()
		if got != tc.want {
			t.Fatalf("enabled=%v mode=%q StorefrontHTML()=%v, want %v", tc.enabled, tc.mode, got, tc.want)
		}
	}
}

func TestLoad_FrontendStrictSlotMarkers_EnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Run("true", func(t *testing.T) {
		t.Setenv("SHOPANDA_FRONTEND_STRICT_SLOT_MARKERS", "true")
		cfg, err := loadCfg(t, path)
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if !cfg.Frontend.StrictSlotMarkers {
			t.Fatal("StrictSlotMarkers = false, want true from env")
		}
	})

	t.Run("one", func(t *testing.T) {
		t.Setenv("SHOPANDA_FRONTEND_STRICT_SLOT_MARKERS", "1")
		cfg, err := loadCfg(t, path)
		if err != nil {
			t.Fatalf("Load() error: %v", err)
		}
		if !cfg.Frontend.StrictSlotMarkers {
			t.Fatal("StrictSlotMarkers = false, want true from env")
		}
	})

	t.Run("other values unchanged", func(t *testing.T) {
		for _, v := range []string{"false", "0", "banana"} {
			t.Setenv("SHOPANDA_FRONTEND_STRICT_SLOT_MARKERS", v)
			cfg, err := loadCfg(t, path)
			if err != nil {
				t.Fatalf("Load() env=%q error: %v", v, err)
			}
			if cfg.Frontend.StrictSlotMarkers {
				t.Fatalf("StrictSlotMarkers = true for env %q, want false", v)
			}
		}
	})
}

func TestFrontendStrictSlotMarkers_FlattenEntries(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
frontend:
  strict_slot_markers: true
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := Get("frontend.strict_slot_markers"); got != "true" {
		t.Errorf("Get(frontend.strict_slot_markers) = %q, want %q", got, "true")
	}
}

func TestFrontendThemesDir_FlattenAndEnv(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
frontend:
  themes_dir: "custom-themes"
`
	path := writeYAML(t, yaml)
	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := Get("frontend.themes_dir"); got != "custom-themes" {
		t.Errorf("Get(frontend.themes_dir) = %q, want custom-themes", got)
	}

	t.Setenv("SHOPANDA_FRONTEND_THEMES_DIR", "env-themes")
	_, err = loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() with env: %v", err)
	}
	if got := Get("frontend.themes_dir"); got != "env-themes" {
		t.Errorf("Get(frontend.themes_dir) after env = %q, want env-themes", got)
	}
}

func TestLoad_DotEnvUsedTrue(t *testing.T) {
	withTestBaseURL(t)
	dir := t.TempDir()

	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("# empty\n"), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	dotenv := filepath.Join(dir, ".env")
	if err := os.WriteFile(dotenv, []byte("SHOPANDA_LOG_LEVEL=debug\n"), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	// Scope the side-effect: loadDotEnv os.Setenv's SHOPANDA_LOG_LEVEL.
	t.Setenv("SHOPANDA_LOG_LEVEL", "")
	os.Unsetenv("SHOPANDA_LOG_LEVEL")

	// Isolate CWD so the fallback doesn't pick up stray .env files.
	t.Chdir(dir)

	result, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !result.DotEnvUsed {
		t.Error("DotEnvUsed = false, want true when .env exists")
	}
	if result.Config.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want %q from .env", result.Config.Log.Level, "debug")
	}
}

func TestLoad_DotEnvUsedFalse(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	// Isolate CWD so the fallback doesn't find a stray .env.
	t.Chdir(filepath.Dir(path))

	result, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if result.DotEnvUsed {
		t.Error("DotEnvUsed = true, want false when no .env exists")
	}
}

func TestLoad_EnvFileReplacesDotEnv(t *testing.T) {
	withTestBaseURL(t)
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("# empty\n"), 0644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	// A dev .env beside the config must not be read when an env file is named.
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SHOPANDA_LOG_LEVEL=warn\n"), 0644); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	envFile := filepath.Join(t.TempDir(), "shopanda.env")
	if err := os.WriteFile(envFile, []byte("SHOPANDA_LOG_LEVEL=debug\n"), 0640); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	t.Setenv("SHOPANDA_LOG_LEVEL", "")
	os.Unsetenv("SHOPANDA_LOG_LEVEL")
	t.Setenv(EnvFileVar, envFile)
	t.Chdir(dir)

	result, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if result.EnvFilePath != envFile {
		t.Errorf("EnvFilePath = %q, want %q", result.EnvFilePath, envFile)
	}
	if result.DotEnvUsed {
		t.Error("DotEnvUsed = true, want false when SHOPANDA_ENV_FILE is set")
	}
	if result.Config.Log.Level != "debug" {
		t.Errorf("Log.Level = %q, want debug from the env file", result.Config.Log.Level)
	}
}

func TestLoad_EnvFileMissingIsError(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")
	t.Chdir(filepath.Dir(path))
	missing := filepath.Join(t.TempDir(), "nope.env")
	t.Setenv(EnvFileVar, missing)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() expected error for a missing SHOPANDA_ENV_FILE")
	}
	if !strings.Contains(err.Error(), EnvFileVar+"="+missing) {
		t.Errorf("error = %q, want the variable and path", err)
	}
}

func TestMetricsConfig_DefaultsDisabled(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Metrics.Enabled {
		t.Error("Metrics.Enabled = true, want false by default")
	}
	if cfg.Metrics.Listen != DefaultMetricsListen {
		t.Errorf("Metrics.Listen = %q, want %q", cfg.Metrics.Listen, DefaultMetricsListen)
	}
}

func TestMetricsConfig_FromYAML(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
metrics:
  enabled: true
  listen: "0.0.0.0:9999"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !cfg.Metrics.Enabled {
		t.Error("Metrics.Enabled = false, want true")
	}
	if cfg.Metrics.Listen != "0.0.0.0:9999" {
		t.Errorf("Metrics.Listen = %q, want %q", cfg.Metrics.Listen, "0.0.0.0:9999")
	}
}

func TestMetricsConfig_EnabledWithoutListen_DefaultsToLoopback(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
metrics:
  enabled: true
  listen: ""
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Metrics.Listen != DefaultMetricsListen {
		t.Errorf("Metrics.Listen = %q, want %q (defensive default when enabled with a blank listen)", cfg.Metrics.Listen, DefaultMetricsListen)
	}
}

func TestMetricsConfig_EnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_METRICS_ENABLED", "true")
	t.Setenv("SHOPANDA_METRICS_LISTEN", "127.0.0.1:9091")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !cfg.Metrics.Enabled {
		t.Error("Metrics.Enabled = false, want true from env")
	}
	if cfg.Metrics.Listen != "127.0.0.1:9091" {
		t.Errorf("Metrics.Listen = %q, want %q from env", cfg.Metrics.Listen, "127.0.0.1:9091")
	}
}

func TestMetricsConfig_FlattenEntries(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
metrics:
  enabled: true
  listen: "127.0.0.1:9090"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := Get("metrics.enabled"); got != "true" {
		t.Errorf("Get(metrics.enabled) = %q, want %q", got, "true")
	}
	if got := Get("metrics.listen"); got != "127.0.0.1:9090" {
		t.Errorf("Get(metrics.listen) = %q, want %q", got, "127.0.0.1:9090")
	}
}

func TestTracingConfig_DefaultsDisabled(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if cfg.Tracing.Enabled {
		t.Error("Tracing.Enabled = true, want false by default")
	}
}

func TestTracingConfig_FromYAML(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  insecure: false
  sample_ratio: 0.25
  headers:
    x-api-key: "secret"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if !cfg.Tracing.Enabled {
		t.Error("Tracing.Enabled = false, want true")
	}
	if cfg.Tracing.Endpoint != "collector.example.com:4318" {
		t.Errorf("Tracing.Endpoint = %q, want %q", cfg.Tracing.Endpoint, "collector.example.com:4318")
	}
	if cfg.Tracing.SampleRatio != 0.25 {
		t.Errorf("Tracing.SampleRatio = %v, want 0.25", cfg.Tracing.SampleRatio)
	}
	if cfg.Tracing.Headers["x-api-key"] != "secret" {
		t.Errorf("Tracing.Headers[x-api-key] = %q, want %q", cfg.Tracing.Headers["x-api-key"], "secret")
	}
}

func TestTracingConfig_EnabledWithoutEndpoint_Rejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "tracing.endpoint") {
		t.Fatalf("err = %v, want a tracing.endpoint validation error", err)
	}
}

func TestTracingConfig_SampleRatioDefaultsTo1WhenEnabled(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Tracing.SampleRatio != 1.0 {
		t.Errorf("Tracing.SampleRatio = %v, want 1.0 default", cfg.Tracing.SampleRatio)
	}
}

func TestTracingConfig_SampleRatioClampedAboveOne(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  sample_ratio: 150
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Tracing.SampleRatio != 1.0 {
		t.Errorf("Tracing.SampleRatio = %v, want clamped to 1.0", cfg.Tracing.SampleRatio)
	}
}

func TestTracingConfig_DisabledSkipsEndpointValidation(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "") // tracing.enabled defaults false, no endpoint set

	if _, err := loadCfg(t, path); err != nil {
		t.Fatalf("Load() error: %v, want disabled tracing to skip endpoint validation", err)
	}
}

func TestTracingConfig_EnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_TRACING_ENABLED", "true")
	t.Setenv("SHOPANDA_TRACING_ENDPOINT", "otel.example.com:4318")
	t.Setenv("SHOPANDA_TRACING_INSECURE", "true")
	t.Setenv("SHOPANDA_TRACING_SAMPLE_RATIO", "0.5")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.Tracing.Enabled {
		t.Error("Tracing.Enabled = false, want true from env")
	}
	if cfg.Tracing.Endpoint != "otel.example.com:4318" {
		t.Errorf("Tracing.Endpoint = %q, want env value", cfg.Tracing.Endpoint)
	}
	if !cfg.Tracing.Insecure {
		t.Error("Tracing.Insecure = false, want true from env")
	}
	if cfg.Tracing.SampleRatio != 0.5 {
		t.Errorf("Tracing.SampleRatio = %v, want 0.5 from env", cfg.Tracing.SampleRatio)
	}
}

// TestTracingConfig_ExplicitZeroSampleRatioIsPreserved pins the fix
// distinguishing "operator never mentioned sample_ratio" (defaults to 1.0,
// see TestTracingConfig_SampleRatioDefaultsTo1WhenEnabled) from "operator
// wrote sample_ratio: 0" (a deliberate sample-nothing signal). Before the
// fix, both cases were indistinguishable float64 zero values and the
// normalizer forced either one up to 1.0 — silently sampling everything
// for an operator who explicitly asked for the opposite.
func TestTracingConfig_ExplicitZeroSampleRatioIsPreserved(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  sample_ratio: 0
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Tracing.SampleRatio != 0 {
		t.Errorf("Tracing.SampleRatio = %v, want 0 preserved, not forced to 1.0", cfg.Tracing.SampleRatio)
	}
}

func TestTracingConfig_NegativeSampleRatioRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  sample_ratio: -0.5
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "sample_ratio") {
		t.Fatalf("err = %v, want a sample_ratio validation error", err)
	}
}

func TestTracingConfig_EndpointWithSchemeRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "https://collector.example.com:4318"
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "tracing.endpoint") {
		t.Fatalf("err = %v, want a tracing.endpoint scheme-rejection error", err)
	}
}

func TestTracingConfig_InsecureAgainstRemoteHostRejectedWithoutDevMode(t *testing.T) {
	withTestBaseURL(t)
	t.Setenv("SHOPANDA_DEV_MODE", "false")
	t.Setenv("SHOPANDA_DATABASE_PASSWORD", "strong-enough-secret")
	yaml := `
database:
  host: localhost
  sslmode: require
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  insecure: true
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "insecure") {
		t.Fatalf("err = %v, want an insecure-export validation error", err)
	}
}

func TestTracingConfig_InsecureAgainstRemoteHostAllowedWithDevMode(t *testing.T) {
	withTestBaseURL(t)
	t.Setenv("SHOPANDA_DEV_MODE", "true")
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  insecure: true
`
	path := writeYAML(t, yaml)

	if _, err := loadCfg(t, path); err != nil {
		t.Fatalf("Load() error: %v, want SHOPANDA_DEV_MODE to permit insecure export against a remote host", err)
	}
}

func TestTracingConfig_InsecureAgainstLocalhostAllowedWithoutDevMode(t *testing.T) {
	withTestBaseURL(t)
	t.Setenv("SHOPANDA_DEV_MODE", "false")
	t.Setenv("SHOPANDA_DATABASE_PASSWORD", "strong-enough-secret")
	yaml := `
database:
  host: localhost
  sslmode: require
tracing:
  enabled: true
  endpoint: "localhost:4318"
  insecure: true
`
	path := writeYAML(t, yaml)

	if _, err := loadCfg(t, path); err != nil {
		t.Fatalf("Load() error: %v, want a local collector endpoint to permit insecure export without dev mode", err)
	}
}

func TestTracingConfig_FlattenEntries(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
tracing:
  enabled: true
  endpoint: "collector.example.com:4318"
  sample_ratio: 0.5
  headers:
    x-api-key: "top-secret"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := Get("tracing.enabled"); got != "true" {
		t.Errorf("Get(tracing.enabled) = %q, want %q", got, "true")
	}
	if got := Get("tracing.endpoint"); got != "collector.example.com:4318" {
		t.Errorf("Get(tracing.endpoint) = %q, want %q", got, "collector.example.com:4318")
	}
	if got := Get("tracing.sample_ratio"); got != "0.5" {
		t.Errorf("Get(tracing.sample_ratio) = %q, want %q", got, "0.5")
	}
	// Must never surface the raw header value through Get()/GetOrDefault()
	// — it commonly carries a collector API key.
	if got := Get("tracing.headers.x-api-key"); got != "***" {
		t.Errorf("Get(tracing.headers.x-api-key) = %q, want redacted %q", got, "***")
	}
}

// TestFlatten_RedactsAllKnownSecrets pins database.password and the
// integrationdemo plugin secrets going through redactSecret() in
// flatten(), same as every other secret-bearing field there
// (webhooks.secrets.*, plugins.warehousedemo.warehouse_api_key,
// plugins.pimdemo.pim_api_key, tracing.headers.*) — these two were
// previously exposed raw through Get()/GetOrDefault().
func TestFlatten_RedactsAllKnownSecrets(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
database:
  host: localhost
  password: "super-secret-db-password"
  sslmode: disable
plugins:
  integrationdemo:
    enabled: true
    integration_api_key: "demo-api-key"
    integration_hmac_secret: "demo-hmac-secret"
`
	path := writeYAML(t, yaml)

	_, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}

	if got := Get("database.password"); got != "***" {
		t.Errorf("Get(database.password) = %q, want redacted %q", got, "***")
	}
	if got := Get("plugins.integrationdemo.integration_api_key"); got != "***" {
		t.Errorf("Get(plugins.integrationdemo.integration_api_key) = %q, want redacted %q", got, "***")
	}
	if got := Get("plugins.integrationdemo.integration_hmac_secret"); got != "***" {
		t.Errorf("Get(plugins.integrationdemo.integration_hmac_secret) = %q, want redacted %q", got, "***")
	}
}

// TestApplyEnv_CaseVariantBooleansEnableSecurityFlags pins a fix for
// applyEnv's boolean env vars: each used to have its own inline
// v == "true" || v == "1" (or, for two of these four, a
// strings.EqualFold(v, "true") || v == "1") comparison, so "True" or
// "TRUE" silently failed to enable the flag for some of them depending on
// which copy-pasted variant a given flag happened to get, with no error or
// log — every flag now goes through the single parseEnvBool helper
// (mirroring EnvTruthy's 1/true/yes, case-insensitive convention).
func TestApplyEnv_CaseVariantBooleansEnableSecurityFlags(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_AUTH_MFA_ENABLED", "True")
	t.Setenv("SHOPANDA_AUTH_LOCKOUT_ENABLED", "TRUE")
	t.Setenv("SHOPANDA_FRONTEND_CSP_ENABLED", "True")
	t.Setenv("SHOPANDA_RATE_LIMIT_ENABLED", "yes")
	t.Setenv("SHOPANDA_CATALOG_VISIBILITY_ENFORCE", "YES")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !cfg.Auth.MFAEnabled {
		t.Error(`Auth.MFAEnabled = false, want true from "True"`)
	}
	if !cfg.Auth.Lockout.Enabled {
		t.Error(`Auth.Lockout.Enabled = false, want true from "TRUE"`)
	}
	if !cfg.Frontend.CSPEnabled {
		t.Error(`Frontend.CSPEnabled = false, want true from "True"`)
	}
	if !cfg.RateLimit.Enabled {
		t.Error(`RateLimit.Enabled = false, want true from "yes"`)
	}
	if !cfg.Catalog.Visibility.Enforce {
		t.Error(`Catalog.Visibility.Enforce = false, want true from "YES"`)
	}
}

// TestAuthConfig_InvalidJWTTTLRejectedAtLoad pins auth.jwt_ttl validation
// moving into config.Load() (normalizeAuthJWT) instead of surfacing only
// later, from cmd/api's own duration parse at wiring time — an
// inconsistent error surface compared to every other config mistake,
// which fails at Load() with a "config: ..." error.
func TestAuthConfig_InvalidJWTTTLRejectedAtLoad(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
auth:
  jwt_ttl: "24hh"
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "jwt_ttl") {
		t.Fatalf("err = %v, want an auth.jwt_ttl validation error", err)
	}
}

func TestAuthConfig_ZeroJWTTTLRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
auth:
  jwt_ttl: "0s"
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "jwt_ttl") {
		t.Fatalf("err = %v, want an auth.jwt_ttl validation error for a non-positive duration", err)
	}
}

func TestStoreCreditConfig_NegativeMaxIssueAmountRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
store_credit:
  max_issue_amount: -100
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "max_issue_amount") {
		t.Fatalf("err = %v, want a store_credit.max_issue_amount validation error", err)
	}
}

func TestStoreCreditConfig_ZeroMaxIssueAmountAllowed(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
store_credit:
  max_issue_amount: 0
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v, want 0 to be a valid explicit cap-disable", err)
	}
	if cfg.StoreCredit.MaxIssueAmount != 0 {
		t.Errorf("StoreCredit.MaxIssueAmount = %d, want 0 preserved", cfg.StoreCredit.MaxIssueAmount)
	}
}

func TestStoreCreditConfig_EnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_STORE_CREDIT_MAX_ISSUE_AMOUNT", "50000")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.StoreCredit.MaxIssueAmount != 50000 {
		t.Errorf("StoreCredit.MaxIssueAmount = %d, want 50000 from env", cfg.StoreCredit.MaxIssueAmount)
	}
}

// TestStoreCreditConfig_NegativeEnvOverlayRejected pins the fix for the
// env path silently dropping a negative override (n >= 0 guard) instead
// of surfacing the same validateStoreCredit error the YAML path already
// gets — a negative value from either source has no sensible
// interpretation and should fail loudly, not fall back to whatever was
// already configured.
func TestStoreCreditConfig_NegativeEnvOverlayRejected(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_STORE_CREDIT_MAX_ISSUE_AMOUNT", "-100")

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "max_issue_amount") {
		t.Fatalf("err = %v, want a store_credit.max_issue_amount validation error from the env override", err)
	}
}

// TestSearchConfig_ReindexFullScanThresholdDefaultsTo0_2 pins
// DefaultSearchReindexFullScanThreshold (PR-1034) as the value an operator
// gets absent any explicit override, mirroring
// TestTracingConfig_SampleRatioDefaultsTo1WhenEnabled's convention.
func TestSearchConfig_ReindexFullScanThresholdDefaultsTo0_2(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Search.ReindexFullScanThreshold != 0.2 {
		t.Errorf("Search.ReindexFullScanThreshold = %v, want 0.2 default", cfg.Search.ReindexFullScanThreshold)
	}
}

// TestSearchConfig_ReindexFullScanThresholdExplicitZeroIsPreserved mirrors
// TestTracingConfig_ExplicitZeroSampleRatioIsPreserved: an operator who
// writes reindex_full_scan_threshold: 0 deliberately wants every partial
// scope substituted with a full scan (see validateSearch), which must not
// be confused with "operator never mentioned the field" (defaults to 0.2).
func TestSearchConfig_ReindexFullScanThresholdExplicitZeroIsPreserved(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
search:
  reindex_full_scan_threshold: 0
`
	path := writeYAML(t, yaml)

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Search.ReindexFullScanThreshold != 0 {
		t.Errorf("Search.ReindexFullScanThreshold = %v, want 0 preserved, not forced to the 0.2 default", cfg.Search.ReindexFullScanThreshold)
	}
}

func TestSearchConfig_ReindexFullScanThresholdNegativeRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
search:
  reindex_full_scan_threshold: -0.1
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "reindex_full_scan_threshold") {
		t.Fatalf("err = %v, want a search.reindex_full_scan_threshold validation error", err)
	}
}

func TestSearchConfig_ReindexFullScanThresholdAboveOneRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
search:
  reindex_full_scan_threshold: 1.5
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "reindex_full_scan_threshold") {
		t.Fatalf("err = %v, want a search.reindex_full_scan_threshold validation error", err)
	}
}

func TestSearchConfig_ReindexFullScanThresholdEnvOverlay(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_SEARCH_REINDEX_FULL_SCAN_THRESHOLD", "0.35")

	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Search.ReindexFullScanThreshold != 0.35 {
		t.Errorf("Search.ReindexFullScanThreshold = %v, want 0.35 from env", cfg.Search.ReindexFullScanThreshold)
	}
}

// TestSearchConfig_ReindexFullScanThresholdNegativeEnvOverlayRejected
// mirrors TestStoreCreditConfig_NegativeEnvOverlayRejected: a negative
// override from the environment must hit the same validateSearch error a
// negative YAML value gets, not be silently dropped in favor of whatever
// was already configured — every successfully parsed env value is
// assigned, and validateSearch (run after applyEnv) is what actually
// enforces the [0, 1] range, identically regardless of source.
func TestSearchConfig_ReindexFullScanThresholdNegativeEnvOverlayRejected(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "")

	t.Setenv("SHOPANDA_SEARCH_REINDEX_FULL_SCAN_THRESHOLD", "-0.5")

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "reindex_full_scan_threshold") {
		t.Fatalf("err = %v, want a search.reindex_full_scan_threshold validation error from the env override", err)
	}
}

// TestSearchConfig_ReindexFullScanThresholdNaNRejected pins the fix for a
// gap every comparison-based range check has: NaN < 0 and NaN > 1 are
// both false (IEEE 754), so a plain range check alone would silently let
// a NaN threshold through — which would then make applyThreshold's own
// "ratio > threshold" comparison always false too, disabling the
// threshold heuristic entirely with no error anywhere. YAML's `.nan`
// literal is a real way to reach this from configuration, not just a
// theoretical value.
func TestSearchConfig_ReindexFullScanThresholdNaNRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
search:
  reindex_full_scan_threshold: .nan
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "reindex_full_scan_threshold") {
		t.Fatalf("err = %v, want a search.reindex_full_scan_threshold validation error for a NaN value", err)
	}
}

func TestStripeConfig_EnabledWithoutSecretKeyRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
payment:
  stripe:
    enabled: true
    webhook_secret: "whsec_x"
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "secret_key") {
		t.Fatalf("err = %v, want a payment.stripe.secret_key validation error", err)
	}
}

func TestStripeConfig_EnabledWithoutWebhookSecretRejected(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
payment:
  stripe:
    enabled: true
    secret_key: "sk_test_x"
`
	path := writeYAML(t, yaml)

	_, err := loadCfg(t, path)
	if err == nil || !strings.Contains(err.Error(), "webhook_secret") {
		t.Fatalf("err = %v, want a payment.stripe.webhook_secret validation error", err)
	}
}

func TestStripeConfig_EnabledWithBothSecretsAllowed(t *testing.T) {
	withTestBaseURL(t)
	yaml := `
payment:
  stripe:
    enabled: true
    secret_key: "sk_test_x"
    webhook_secret: "whsec_x"
`
	path := writeYAML(t, yaml)

	if _, err := loadCfg(t, path); err != nil {
		t.Fatalf("Load() error: %v", err)
	}
}

func TestStripeConfig_PublishableKeyFromEnv(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, `
payment:
  stripe:
    enabled: true
    secret_key: "sk_test_x"
    webhook_secret: "whsec_x"
`)
	t.Setenv("SHOPANDA_PAYMENT_STRIPE_PUBLISHABLE_KEY", "pk_test_from_env")
	cfg, err := loadCfg(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := cfg.Payment.Stripe.PublishableKey; got != "pk_test_from_env" {
		t.Fatalf("PublishableKey = %q", got)
	}
}

func TestStripeConfig_DisabledSkipsSecretValidation(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "") // payment.stripe.enabled defaults false

	if _, err := loadCfg(t, path); err != nil {
		t.Fatalf("Load() error: %v, want disabled Stripe to skip secret validation", err)
	}
}

// PR-2231: i18n.packs_dir is the installed language pack directory; empty
// (default) means none.
func TestI18nPacksDir_FlattenAndEnv(t *testing.T) {
	withTestBaseURL(t)
	path := writeYAML(t, "i18n:\n  packs_dir: \"lang-packs\"\n")
	cfg, err := loadIsolated(t, path)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if cfg.Config.I18n.PacksDir != "lang-packs" || Get("i18n.packs_dir") != "lang-packs" {
		t.Errorf("packs_dir = %q / %q, want lang-packs", cfg.Config.I18n.PacksDir, Get("i18n.packs_dir"))
	}
	t.Setenv("SHOPANDA_I18N_PACKS_DIR", "env-packs")
	if cfg, err = loadIsolated(t, path); err != nil || cfg.Config.I18n.PacksDir != "env-packs" || Get("i18n.packs_dir") != "env-packs" {
		t.Errorf("after env: %q %v", Get("i18n.packs_dir"), err)
	}
	t.Setenv("SHOPANDA_I18N_PACKS_DIR", "")
	if cfg, err = loadIsolated(t, writeYAML(t, "server:\n  port: 8080\n")); err != nil || cfg.Config.I18n.PacksDir != "" {
		t.Errorf("default = %q, %v; want empty", cfg.Config.I18n.PacksDir, err)
	}
}
