package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/admin"
	cartApp "github.com/akarso/shopanda/internal/application/cart"
	catalogApp "github.com/akarso/shopanda/internal/application/catalog"
	domainCfg "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/tax"
	"github.com/akarso/shopanda/internal/platform/apperror"
	appconfig "github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/httpx"
	"github.com/akarso/shopanda/internal/platform/plugin"
)

// SMTPTestConfig carries SMTP settings for a test email request.
type SMTPTestConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	From     string
}

// SMTPTestFunc sends a test email using the provided SMTP settings.
type SMTPTestFunc func(ctx context.Context, cfg SMTPTestConfig, to string) error

// ConfigAdminHandler serves grouped admin config endpoints.
type ConfigAdminHandler struct {
	repo          domainCfg.Repository
	cfg           *appconfig.Config
	testEmailFunc SMTPTestFunc
	auditor       *admin.Auditor
	pluginConfigs *plugin.ConfigRegistry
	afterSave     func(ctx context.Context, keys []string) error
}

const redactedSecretValue = "***"

const (
	configScopeGlobal       = "global"
	configScopeStore        = "store"
	configScopeTranslatable = "translatable"
)

var configGroupKeys = map[string][]string{
	"store": {
		"store.address",
		"store.logo",
	},
	"email": {
		"mail.smtp.host",
		"mail.smtp.port",
		"mail.smtp.user",
		"mail.smtp.password",
		"mail.smtp.from",
	},
	"media": {
		"media.storage",
		"media.local.base_path",
		"media.local.base_url",
		"media.s3.endpoint",
		"media.s3.bucket",
		"media.s3.region",
		"media.s3.base_url",
		"media.s3.public_acl",
	},
	"currency": {
		"default_currency",
	},
	"tax": {
		"tax.default_class",
		"tax.included",
		"tax.display_net_price",
		"tax.display_tax_amount",
		"tax.display_tax_rate",
	},
	"marketing": {
		"marketing.cart_recovery.enabled",
		"marketing.cart_recovery.delay_hours",
		catalogApp.ConfigKeySimilarProductsEnabled,
		catalogApp.ConfigKeyUpsellEnabled,
		catalogApp.ConfigKeyCrossSellEnabled,
	},
	// PR-2210: regional settings, each a shop value a store can override.
	"regional": {
		locale.ConfigKeyFormat,
		locale.ConfigKeyTimeZone,
		locale.ConfigKeyWeightUnit,
		locale.ConfigKeyFirstDayOfWeek,
	},
	"legal": {
		"legal.omnibus_enabled",
		"legal.weee_enabled",
		"legal.weee_producer_registration",
		"legal.epr_enabled",
		"legal.epr_scheme_registration_id",
		"legal.gpsr_enabled",
		"legal.gpsr_manufacturer_name",
		"legal.gpsr_manufacturer_contact",
		"legal.oss_enabled",
	},
}

var secretConfigKeys = map[string]struct{}{
	"mail.smtp.password": {},
}

var configKeyScopes = map[string]string{
	"store.address":                    configScopeStore,
	"store.logo":                       configScopeStore,
	"default_currency":                 configScopeStore,
	"tax.default_class":                configScopeStore,
	"tax.included":                     configScopeStore,
	"tax.display_net_price":            configScopeStore,
	"tax.display_tax_amount":           configScopeStore,
	"tax.display_tax_rate":             configScopeStore,
	"legal.omnibus_enabled":            configScopeStore,
	"legal.weee_enabled":               configScopeStore,
	"legal.weee_producer_registration": configScopeStore,
	"legal.epr_enabled":                configScopeStore,
	"legal.epr_scheme_registration_id": configScopeStore,
	"legal.gpsr_enabled":               configScopeStore,
	"legal.gpsr_manufacturer_name":     configScopeStore,
	"legal.gpsr_manufacturer_contact":  configScopeStore,
	"legal.oss_enabled":                configScopeStore,
	locale.ConfigKeyFormat:             configScopeStore,
	locale.ConfigKeyTimeZone:           configScopeStore,
	locale.ConfigKeyWeightUnit:         configScopeStore,
	locale.ConfigKeyFirstDayOfWeek:     configScopeStore,
}

// NewConfigAdminHandler creates a ConfigAdminHandler.
func NewConfigAdminHandler(repo domainCfg.Repository, cfg *appconfig.Config, testEmailFunc SMTPTestFunc, auditor *admin.Auditor, pluginConfigs *plugin.ConfigRegistry) *ConfigAdminHandler {
	if repo == nil {
		panic("http: config repository must not be nil")
	}
	if cfg == nil {
		panic("http: config config must not be nil")
	}
	if testEmailFunc == nil {
		panic("http: config test email function must not be nil")
	}
	if auditor == nil {
		panic("http: config auditor must not be nil")
	}
	return &ConfigAdminHandler{repo: repo, cfg: cfg, testEmailFunc: testEmailFunc, auditor: auditor, pluginConfigs: pluginConfigs}
}

type updateConfigRequest struct {
	Entries map[string]interface{} `json:"entries"`
}

type testEmailRequest struct {
	To       string  `json:"to"`
	Host     string  `json:"host"`
	Port     *int    `json:"port"`
	User     *string `json:"user"`
	Password *string `json:"password"`
	From     string  `json:"from"`
}

// Get handles GET /api/v1/admin/config.
func (h *ConfigAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		group := strings.TrimSpace(r.URL.Query().Get("group"))
		keys, err := keysForGroup(group, h.pluginConfigs)
		if err != nil {
			h.auditConfigError(r, admin.AuditSettingsRead, "config_group", "", map[string]interface{}{"group": group}, err)
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		storeID := ResolveStoreScopeID(r)

		values := h.defaultEntries(keys)
		for _, key := range keys {
			value, err := h.resolveScopedValue(r.Context(), key, storeID)
			if err != nil {
				h.auditConfigError(r, admin.AuditSettingsRead, "config_group", "", map[string]interface{}{"group": group, "key": key}, err)
				httpshared.JSONError(w, err)
				return
			}
			if value != nil {
				values[key] = value
			}
		}
		h.auditConfigSuccess(r, admin.AuditSettingsRead, "config_group", "", map[string]interface{}{"group": group, "keys_count": len(keys)})

		payload := map[string]interface{}{
			"group":        group,
			"entries":      h.redactEntries(values),
			"scope":        scopePayloadFromRequest(r),
			"field_scopes": fieldScopesForKeys(keys),
		}
		if group == "plugins" && h.pluginConfigs != nil {
			payload["field_defs"] = h.pluginConfigs.Definitions()
		}
		httpshared.JSON(w, http.StatusOK, payload)
	}
}

// Update handles PUT /api/v1/admin/config.
func (h *ConfigAdminHandler) Update() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req updateConfigRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			// Emit audit for invalid request body
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{
				"outcome": "failure",
				"reason":  "invalid request body",
			}, nil)
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		if len(req.Entries) == 0 {
			// Emit audit for missing entries
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{
				"outcome": "failure",
				"reason":  "entries are required",
			}, nil)
			httpshared.JSONError(w, apperror.Validation("entries are required"))
			return
		}

		entries, err := h.normalizeUpdateEntries(r.Context(), req.Entries)
		if err != nil {
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{"entries_count": len(req.Entries)}, err)
			httpshared.JSONError(w, err)
			return
		}
		pluginSnapshot := h.snapshotPluginRuntimeConfig(entries)
		if err := h.applyPluginRuntimeConfig(entries); err != nil {
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{"entries_count": len(entries)}, err)
			httpshared.JSONError(w, apperror.Validation(err.Error()))
			return
		}
		storeID := ResolveStoreScopeID(r)
		if v, ok := entries[locale.ConfigKeyTimeZone]; ok && v == "" && storeID == "" {
			// Only a store may clear it (to use the shop value); a blank shop
			// value would bring back the Phase 21 promotion key.
			err := apperror.Validation(locale.ConfigKeyTimeZone + " must be a time zone name such as " + locale.DefaultTimeZone)
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{"entries_count": len(entries)}, err)
			httpshared.JSONError(w, err)
			return
		}
		persisted := make(map[string]interface{}, len(entries))
		for key, value := range entries {
			targetKey := key
			if scopeForConfigKey(key) == configScopeStore && storeID != "" {
				targetKey = scopedConfigKey(storeID, key)
			}
			persisted[targetKey] = value
		}

		if err := h.repo.SetMany(r.Context(), persisted); err != nil {
			h.restorePluginRuntimeConfig(pluginSnapshot)
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{"entries_count": len(entries), "store_id": storeID}, err)
			httpshared.JSONError(w, err)
			return
		}
		if err := h.runAfterSave(r.Context(), entries); err != nil {
			h.auditConfigError(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{"entries_count": len(entries), "store_id": storeID}, err)
			httpshared.JSONError(w, err)
			return
		}
		h.auditConfigSuccess(r, admin.AuditSettingsChange, "config_group", "", map[string]interface{}{"entries_count": len(entries), "store_id": storeID})

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"entries": h.redactEntries(req.Entries),
			"scope":   scopePayloadFromRequest(r),
		})
	}
}

func (h *ConfigAdminHandler) auditConfigSuccess(r *http.Request, action admin.AuditAction, resourceType, resourceID string, details map[string]interface{}) {
	adminID := adminIDFromRequest(r)
	scopeDetails := fullAdminScopeDetailsFromRequest(r)
	merged := mergeAuditDetails(details, scopeDetails)
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Details:      merged,
		Result:       "success",
	})
}

func (h *ConfigAdminHandler) auditConfigError(r *http.Request, action admin.AuditAction, resourceType, resourceID string, details map[string]interface{}, err error) {
	adminID := adminIDFromRequest(r)
	scopeDetails := fullAdminScopeDetailsFromRequest(r)
	merged := mergeAuditDetails(details, scopeDetails)
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Details:      merged,
		Result:       "error",
		Error:        errMsg,
	})
}

func (h *ConfigAdminHandler) resolveScopedValue(ctx context.Context, key, storeID string) (interface{}, error) {
	if scopeForConfigKey(key) == configScopeStore && storeID != "" {
		overrideValue, err := h.repo.Get(ctx, scopedConfigKey(storeID, key))
		if err != nil {
			return nil, err
		}
		if overrideValue != nil {
			return overrideValue, nil
		}
	}
	return h.repo.Get(ctx, key)
}

// ResolveStoreScopeID returns the active admin store scope from context or query.
func ResolveStoreScopeID(r *http.Request) string {
	return httpx.ResolveStoreScopeID(r)
}

func scopePayloadFromRequest(r *http.Request) map[string]interface{} {
	payload := map[string]interface{}{
		"store_id": strings.TrimSpace(r.URL.Query().Get("store_id")),
		"language": "",
		"currency": "",
	}
	ac, err := admin.FromContext(r.Context())
	if err != nil || ac == nil {
		return payload
	}
	if s := strings.TrimSpace(ac.StoreID); s != "" {
		payload["store_id"] = s
	}
	if l := strings.TrimSpace(ac.Language); l != "" {
		payload["language"] = l
	}
	if c := strings.TrimSpace(ac.Currency); c != "" {
		payload["currency"] = c
	}
	return payload
}

func mergeAuditDetails(a, b map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func scopedConfigKey(storeID, key string) string {
	return "store::" + storeID + "::" + key
}

func fieldScopesForKeys(keys []string) map[string]string {
	out := make(map[string]string, len(keys))
	for _, key := range keys {
		out[key] = scopeForConfigKey(key)
	}
	return out
}

func scopeForConfigKey(key string) string {
	if scope, ok := configKeyScopes[key]; ok {
		return scope
	}
	return configScopeGlobal
}

// TestEmail handles POST /api/v1/admin/config/test-email.
func (h *ConfigAdminHandler) TestEmail() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req testEmailRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpshared.JSONError(w, apperror.Validation("invalid request body"))
			return
		}
		if strings.TrimSpace(req.To) == "" {
			httpshared.JSONError(w, apperror.Validation("to is required"))
			return
		}

		settings, err := h.resolveSMTPSettings(r.Context(), req)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		if err := h.testEmailFunc(r.Context(), settings, strings.TrimSpace(req.To)); err != nil {
			httpshared.JSONError(w, apperror.Internal("failed to send test email: "+err.Error()))
			return
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"sent": true,
			"to":   strings.TrimSpace(req.To),
		})
	}
}

func (h *ConfigAdminHandler) defaultEntries(keys []string) map[string]interface{} {
	values := make(map[string]interface{}, len(keys))
	for _, key := range keys {
		values[key] = h.defaultValue(key)
	}
	return values
}

func (h *ConfigAdminHandler) applyPluginRuntimeConfig(entries map[string]interface{}) error {
	if h.pluginConfigs == nil || len(entries) == 0 {
		return nil
	}
	// Core keys are not plugin fields; only plugin keys change runtime config.
	pluginEntries := make(map[string]interface{}, len(entries))
	for key, value := range entries {
		if h.pluginConfigs.HasKey(key) {
			pluginEntries[key] = value
		}
	}
	return h.pluginConfigs.ApplyToConfig(h.cfg, pluginEntries)
}

func (h *ConfigAdminHandler) snapshotPluginRuntimeConfig(entries map[string]interface{}) map[string]interface{} {
	if h.pluginConfigs == nil || len(entries) == 0 {
		return nil
	}
	return h.pluginConfigs.SnapshotValues(h.cfg, entries)
}

func (h *ConfigAdminHandler) restorePluginRuntimeConfig(snapshot map[string]interface{}) {
	if h.pluginConfigs == nil || len(snapshot) == 0 {
		return
	}
	_ = h.pluginConfigs.ApplyToConfig(h.cfg, snapshot)
}

func (h *ConfigAdminHandler) defaultValue(key string) interface{} {
	if h.pluginConfigs != nil && h.pluginConfigs.HasKey(key) {
		return h.pluginConfigs.ValueFromConfig(h.cfg, key)
	}
	switch key {
	case "store.address", "store.logo", "tax.default_class":
		return ""
	case tax.PricesIncludeTaxConfigKey, tax.DisplayTaxRateConfigKey:
		// Unset means on: prices include tax and the rate shows (PR-1913g/d).
		return true
	case tax.DisplayNetPriceConfigKey, tax.DisplayTaxAmountConfigKey:
		return false
	case "legal.omnibus_enabled":
		return true
	case "legal.weee_enabled":
		return false
	case "legal.weee_producer_registration":
		return ""
	case "legal.epr_enabled":
		return false
	case "legal.epr_scheme_registration_id":
		return ""
	case "legal.gpsr_enabled":
		return false
	case "legal.gpsr_manufacturer_name", "legal.gpsr_manufacturer_contact":
		return ""
	case "legal.oss_enabled":
		return false
	case "marketing.cart_recovery.enabled":
		return true
	case catalogApp.ConfigKeySimilarProductsEnabled, catalogApp.ConfigKeyUpsellEnabled, catalogApp.ConfigKeyCrossSellEnabled:
		return true
	case "marketing.cart_recovery.delay_hours":
		return 24
	case locale.ConfigKeyTimeZone:
		return locale.DefaultTimeZone
	case "mail.smtp.host":
		return h.cfg.Mail.SMTP.Host
	case "mail.smtp.port":
		return h.cfg.Mail.SMTP.Port
	case "mail.smtp.user":
		return h.cfg.Mail.SMTP.User
	case "mail.smtp.password":
		return h.cfg.Mail.SMTP.Password
	case "mail.smtp.from":
		return h.cfg.Mail.SMTP.From
	case "media.storage":
		return h.cfg.Media.Storage
	case "media.local.base_path":
		return h.cfg.Media.Local.BasePath
	case "media.local.base_url":
		return h.cfg.Media.Local.BaseURL
	case "media.s3.endpoint":
		return h.cfg.Media.S3.Endpoint
	case "media.s3.bucket":
		return h.cfg.Media.S3.Bucket
	case "media.s3.region":
		return h.cfg.Media.S3.Region
	case "media.s3.base_url":
		return h.cfg.Media.S3.BaseURL
	case "media.s3.public_acl":
		return h.cfg.Media.S3.PublicACL
	case "default_currency":
		return "EUR"
	default:
		return ""
	}
}

func (h *ConfigAdminHandler) resolveSMTPSettings(ctx context.Context, req testEmailRequest) (SMTPTestConfig, error) {
	storedHost, err := h.lookupConfigString(ctx, "mail.smtp.host")
	if err != nil {
		return SMTPTestConfig{}, err
	}
	storedUser, err := h.lookupConfigString(ctx, "mail.smtp.user")
	if err != nil {
		return SMTPTestConfig{}, err
	}
	storedPassword, err := h.lookupConfigString(ctx, "mail.smtp.password")
	if err != nil {
		return SMTPTestConfig{}, err
	}
	storedFrom, err := h.lookupConfigString(ctx, "mail.smtp.from")
	if err != nil {
		return SMTPTestConfig{}, err
	}
	host := firstNonEmpty(req.Host, storedHost, h.cfg.Mail.SMTP.Host)
	from := firstNonEmpty(req.From, storedFrom, h.cfg.Mail.SMTP.From)
	user := firstNonEmpty(storedUser, h.cfg.Mail.SMTP.User)
	if req.User != nil {
		user = strings.TrimSpace(*req.User)
	}
	password := firstNonEmpty(storedPassword, h.cfg.Mail.SMTP.Password)
	if req.Password != nil {
		password = *req.Password
	}
	port := h.cfg.Mail.SMTP.Port
	if storedPort, ok, err := h.lookupConfigInt(ctx, "mail.smtp.port"); err != nil {
		return SMTPTestConfig{}, err
	} else if ok {
		port = storedPort
	}
	if req.Port != nil {
		port = *req.Port
	}

	if strings.TrimSpace(host) == "" {
		return SMTPTestConfig{}, apperror.Validation("mail.smtp.host is required")
	}
	if port <= 0 {
		return SMTPTestConfig{}, apperror.Validation("mail.smtp.port must be positive")
	}
	if strings.TrimSpace(from) == "" {
		return SMTPTestConfig{}, apperror.Validation("mail.smtp.from is required")
	}

	return SMTPTestConfig{
		Host:     strings.TrimSpace(host),
		Port:     port,
		User:     strings.TrimSpace(user),
		Password: password,
		From:     strings.TrimSpace(from),
	}, nil
}

func (h *ConfigAdminHandler) normalizeUpdateEntries(ctx context.Context, entries map[string]interface{}) (map[string]interface{}, error) {
	normalized := make(map[string]interface{}, len(entries))
	for key, value := range entries {
		if !isAllowedConfigKey(key, h.pluginConfigs) {
			return nil, apperror.Validation("invalid config key: " + key)
		}
		if value == nil {
			return nil, apperror.Validation("config value must not be null: " + key)
		}
		if h.pluginConfigs != nil && h.pluginConfigs.HasKey(key) {
			field, _ := h.pluginConfigs.Field(key)
			if field.Secret {
				secretValue, ok := value.(string)
				if !ok {
					return nil, apperror.Validation("config value must be string: " + key)
				}
				if secretValue == redactedSecretValue || strings.TrimSpace(secretValue) == "" {
					continue
				}
			}
			coerced, err := h.pluginConfigs.CoerceValue(key, value)
			if err != nil {
				return nil, apperror.Validation(err.Error())
			}
			normalized[key] = coerced
			continue
		}
		if isSecretConfigKey(key) {
			secretValue, ok := value.(string)
			if !ok {
				return nil, apperror.Validation("config value must be string: " + key)
			}
			if secretValue == redactedSecretValue || strings.TrimSpace(secretValue) == "" {
				continue
			}
		}
		if key == "marketing.cart_recovery.delay_hours" {
			coerced, err := coerceMarketingDelayHours(value)
			if err != nil {
				return nil, apperror.Validation(err.Error())
			}
			normalized[key] = coerced
			continue
		}
		if isTaxSwitchKey(key) {
			on, ok := value.(bool)
			if !ok {
				return nil, apperror.Validation(key + " must be a boolean")
			}
			normalized[key] = on
			continue
		}
		if key == tax.DefaultClassConfigKey {
			class, err := parseTaxDefaultClass(value)
			if err != nil {
				return nil, apperror.Validation(err.Error())
			}
			normalized[key] = class
			continue
		}
		if parse, ok := regionalParsers[key]; ok {
			v, err := parse(value)
			if err != nil {
				return nil, apperror.Validation(err.Error())
			}
			normalized[key] = v
			continue
		}
		if catalogApp.IsRecommendationSwitchKey(key) {
			on, ok := value.(bool)
			if !ok {
				return nil, apperror.Validation(key + " must be a boolean")
			}
			normalized[key] = on
			continue
		}
		if key == "marketing.cart_recovery.enabled" {
			coerced, err := coerceMarketingEnabled(value)
			if err != nil {
				return nil, apperror.Validation(err.Error())
			}
			normalized[key] = coerced
			continue
		}
		normalized[key] = value
	}
	return normalized, nil
}

// isTaxSwitchKey reports the on/off tax settings: prices include tax and
// the product page VAT note switches (PR-1913d).
func isTaxSwitchKey(key string) bool {
	switch key {
	case tax.PricesIncludeTaxConfigKey, tax.DisplayNetPriceConfigKey, tax.DisplayTaxAmountConfigKey, tax.DisplayTaxRateConfigKey:
		return true
	}
	return false
}

// parseTaxDefaultClass accepts a known tax class (any case) or "" (a store
// then uses the shop value; the shop then uses standard). PR-1913c.
func parseTaxDefaultClass(value interface{}) (string, error) {
	s, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s must be a string", tax.DefaultClassConfigKey)
	}
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || tax.IsKnownClass(s) {
		return s, nil
	}
	return "", fmt.Errorf("%s must be one of %s", tax.DefaultClassConfigKey, strings.Join(tax.KnownClasses(), ", "))
}

// regionalParsers validate and normalize the regional settings. "" is
// allowed: for a store it means "use the shop value", for the shop "the
// default" (time zone Europe/Warsaw, the rest from the store country).
var regionalParsers = map[string]func(interface{}) (string, error){
	locale.ConfigKeyFormat:         locale.ParseFormat,
	locale.ConfigKeyWeightUnit:     locale.ParseWeightUnit,
	locale.ConfigKeyFirstDayOfWeek: locale.ParseFirstDayOfWeek,
	locale.ConfigKeyTimeZone: func(value interface{}) (string, error) {
		if s, ok := value.(string); ok && strings.TrimSpace(s) == "" {
			return "", nil
		}
		loc, err := locale.ParseTimeZone(value)
		if err != nil {
			return "", err
		}
		return loc.String(), nil
	},
}

func (h *ConfigAdminHandler) redactEntries(entries map[string]interface{}) map[string]interface{} {
	redacted := make(map[string]interface{}, len(entries))
	for key, value := range entries {
		if isSecretConfigKey(key) || h.isPluginSecretKey(key) {
			redacted[key] = redactSecretValue(value)
			continue
		}
		redacted[key] = value
	}
	return redacted
}

func (h *ConfigAdminHandler) isPluginSecretKey(key string) bool {
	if h.pluginConfigs == nil {
		return false
	}
	field, ok := h.pluginConfigs.Field(key)
	return ok && field.Secret
}

func (h *ConfigAdminHandler) lookupConfigString(ctx context.Context, key string) (string, error) {
	val, err := h.repo.Get(ctx, key)
	if err != nil {
		return "", err
	}
	if val == nil {
		return "", nil
	}
	switch typed := val.(type) {
	case string:
		return typed, nil
	case fmt.Stringer:
		return typed.String(), nil
	default:
		return fmt.Sprintf("%v", typed), nil
	}
}

func (h *ConfigAdminHandler) lookupConfigInt(ctx context.Context, key string) (int, bool, error) {
	val, err := h.repo.Get(ctx, key)
	if err != nil {
		return 0, false, err
	}
	if val == nil {
		return 0, false, nil
	}
	switch typed := val.(type) {
	case float64:
		return int(typed), true, nil
	case int:
		return typed, true, nil
	default:
		return 0, false, nil
	}
}

func isSecretConfigKey(key string) bool {
	_, ok := secretConfigKeys[key]
	return ok
}

func redactSecretValue(value interface{}) interface{} {
	if value == nil {
		return ""
	}
	if str, ok := value.(string); ok && strings.TrimSpace(str) == "" {
		return ""
	}
	return redactedSecretValue
}

func keysForGroup(group string, pluginConfigs *plugin.ConfigRegistry) ([]string, error) {
	if group == "plugins" {
		if pluginConfigs == nil {
			return []string{}, nil
		}
		return pluginConfigs.Keys(), nil
	}
	if group == "" {
		keys := make([]string, 0)
		for _, groupKeys := range configGroupKeys {
			keys = append(keys, groupKeys...)
		}
		if pluginConfigs != nil {
			keys = append(keys, pluginConfigs.Keys()...)
		}
		sort.Strings(keys)
		return keys, nil
	}
	keys, ok := configGroupKeys[group]
	if !ok {
		return nil, fmt.Errorf("unknown config group")
	}
	copyKeys := make([]string, len(keys))
	copy(copyKeys, keys)
	return copyKeys, nil
}

func isAllowedConfigKey(key string, pluginConfigs *plugin.ConfigRegistry) bool {
	if pluginConfigs != nil && pluginConfigs.HasKey(key) {
		return true
	}
	for _, keys := range configGroupKeys {
		if containsKey(keys, key) {
			return true
		}
	}
	return false
}

func containsKey(keys []string, key string) bool {
	for _, item := range keys {
		if item == key {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func coerceMarketingEnabled(value interface{}) (bool, error) {
	switch v := value.(type) {
	case bool:
		return v, nil
	default:
		return false, fmt.Errorf("marketing.cart_recovery.enabled must be a boolean")
	}
}

func coerceMarketingDelayHours(value interface{}) (int, error) {
	hours, err := cartApp.ParseRecoveryDelayHours(value)
	if err != nil {
		return 0, fmt.Errorf("marketing.cart_recovery.delay_hours %w", err)
	}
	return hours, nil
}
