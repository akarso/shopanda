package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	adminapp "github.com/akarso/shopanda/internal/application/admin"
	methodapp "github.com/akarso/shopanda/internal/application/checkoutmethod"
	method "github.com/akarso/shopanda/internal/domain/checkoutmethod"
	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
)

// CheckoutMethodAdminHandler serves admin settings for shipping and payment methods.
type CheckoutMethodAdminHandler struct {
	svc     *methodapp.Admin
	auditor *adminapp.Auditor
}

func NewCheckoutMethodAdminHandler(svc *methodapp.Admin, auditor *adminapp.Auditor) *CheckoutMethodAdminHandler {
	if svc == nil || auditor == nil {
		panic("CheckoutMethodAdminHandler: service and auditor must not be nil")
	}
	return &CheckoutMethodAdminHandler{svc: svc, auditor: auditor}
}

type checkoutMethodLayerJSON struct {
	Enabled          *bool          `json:"enabled"`
	Title            *string        `json:"title"`
	SortOrder        *int           `json:"sort_order"`
	AllowedCountries *[]string      `json:"allowed_countries"`
	MinOrderTotal    *int64         `json:"min_order_total"`
	MaxOrderTotal    *int64         `json:"max_order_total"`
	Fields           map[string]any `json:"fields"`
	Revision         int64          `json:"revision"`
	UpdatedAt        string         `json:"updated_at"`
}

type checkoutMethodEffectiveJSON struct {
	Enabled          bool           `json:"enabled"`
	Title            string         `json:"title"`
	SortOrder        int            `json:"sort_order"`
	AllowedCountries []string       `json:"allowed_countries"`
	MinOrderTotal    *int64         `json:"min_order_total"`
	MaxOrderTotal    *int64         `json:"max_order_total"`
	Fields           map[string]any `json:"fields"`
}

type checkoutMethodFieldJSON struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Description string   `json:"description,omitempty"`
	Type        string   `json:"type"`
	Options     []string `json:"options,omitempty"`
	Scope       string   `json:"scope"`
	Default     any      `json:"default"`
	Secret      bool     `json:"secret"`
}

type checkoutMethodSecretJSON struct {
	EnvVar string `json:"env_var"`
	Set    bool   `json:"set"`
}

type checkoutMethodJSON struct {
	Code         string                               `json:"code"`
	Kind         string                               `json:"kind"`
	Registered   bool                                 `json:"registered"`
	TitleDefault string                               `json:"title_default"`
	Schema       map[string][]checkoutMethodFieldJSON `json:"schema"`
	Global       *checkoutMethodLayerJSON             `json:"global"`
	Store        *checkoutMethodLayerJSON             `json:"store"`
	Effective    checkoutMethodEffectiveJSON          `json:"effective"`
	Secrets      map[string]checkoutMethodSecretJSON  `json:"secrets"`
}

func checkoutMethodLayer(s *method.Settings) *checkoutMethodLayerJSON {
	if s == nil {
		return nil
	}
	fields := s.Fields
	if fields == nil {
		fields = map[string]any{}
	}
	return &checkoutMethodLayerJSON{
		Enabled: s.Enabled, Title: s.Title, SortOrder: s.SortOrder, AllowedCountries: s.AllowedCountries,
		MinOrderTotal: s.MinOrderTotal, MaxOrderTotal: s.MaxOrderTotal, Fields: fields,
		Revision: s.Revision, UpdatedAt: s.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func checkoutMethodView(v methodapp.MethodView) checkoutMethodJSON {
	fields := make([]checkoutMethodFieldJSON, 0, len(v.Schema.Fields))
	for _, f := range v.Schema.Fields {
		fields = append(fields, checkoutMethodFieldJSON{
			Key: f.Key, Label: f.Label, Description: f.Description, Type: string(f.Type),
			Options: f.Options, Scope: string(f.Scope), Default: f.Default, Secret: f.Secret,
		})
	}
	secrets := make(map[string]checkoutMethodSecretJSON, len(v.Secrets))
	for key, s := range v.Secrets {
		secrets[key] = checkoutMethodSecretJSON{EnvVar: s.EnvVar, Set: s.Set}
	}
	eff := v.Effective
	if eff.Fields == nil {
		eff.Fields = map[string]any{}
	}
	countries := eff.AllowedCountries
	if countries == nil {
		countries = []string{}
	}
	return checkoutMethodJSON{
		Code: v.Code, Kind: string(v.Kind), Registered: v.Registered, TitleDefault: v.Schema.DefaultTitle,
		Schema: map[string][]checkoutMethodFieldJSON{"fields": fields},
		Global: checkoutMethodLayer(v.Global), Store: checkoutMethodLayer(v.Store),
		Effective: checkoutMethodEffectiveJSON{
			Enabled: eff.Enabled, Title: eff.Title, SortOrder: eff.SortOrder, AllowedCountries: countries,
			MinOrderTotal: eff.MinOrderTotal, MaxOrderTotal: eff.MaxOrderTotal, Fields: eff.Fields,
		},
		Secrets: secrets,
	}
}

// List handles GET /api/v1/admin/checkout-methods?kind=&store_id=.
func (h *CheckoutMethodAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := method.Kind(r.URL.Query().Get("kind"))
		views, err := h.svc.List(r.Context(), kind, r.URL.Query().Get("store_id"))
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		out := make([]checkoutMethodJSON, 0, len(views))
		for _, v := range views {
			out = append(out, checkoutMethodView(v))
		}
		httpshared.JSON(w, http.StatusOK, map[string]any{"methods": out})
	}
}

type updateCheckoutMethodRequest struct {
	Values   map[string]any `json:"values"`
	Inherit  []string       `json:"inherit"`
	Revision *int64         `json:"revision"`
}

// Update handles PUT /api/v1/admin/checkout-methods/{kind}/{code}?store_id=.
// The body revision is the row revision the client read, or 0 to create.
func (h *CheckoutMethodAdminHandler) Update() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := method.Kind(r.PathValue("kind"))
		code := r.PathValue("code")
		storeID := r.URL.Query().Get("store_id")

		var req updateCheckoutMethodRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil || dec.Decode(&struct{}{}) != io.EOF {
			err = apperror.Validation("invalid request body")
			h.audit(r, kind, code, storeID, methodapp.UpdateResult{}, err)
			httpshared.JSONError(w, err)
			return
		}
		if req.Revision == nil {
			err := apperror.Validation("revision is required (0 when no row exists yet)")
			h.audit(r, kind, code, storeID, methodapp.UpdateResult{}, err)
			httpshared.JSONError(w, err)
			return
		}
		res, err := h.svc.Update(r.Context(), methodapp.UpdateInput{
			Kind: kind, Code: code, StoreID: storeID, Values: req.Values, Inherit: req.Inherit, ExpectedRevision: *req.Revision,
		})
		if err != nil || !res.NoOp {
			h.audit(r, kind, code, storeID, res, err)
		}
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if res.NoOp {
			httpshared.JSON(w, http.StatusOK, map[string]any{"unchanged": true})
			return
		}
		if res.Deleted {
			httpshared.JSON(w, http.StatusOK, map[string]any{"deleted": true})
			return
		}
		httpshared.JSON(w, http.StatusOK, map[string]any{"revision": res.Revision})
	}
}

func (h *CheckoutMethodAdminHandler) audit(r *http.Request, kind method.Kind, code, storeID string, res methodapp.UpdateResult, err error) {
	// code and store_id come from the URL unchecked; bound them before they reach the log.
	storeID = sanitizeAdminScopeValue(storeID)
	if !kind.IsValid() {
		kind = "invalid"
	}
	if !method.ValidCode(code) {
		code = "invalid"
	}
	details := map[string]interface{}{"store_id": storeID, "changed_keys": slices.Clone(res.Changed)}
	if res.Deleted {
		// A removed row can hide values the schema no longer shows, so changed_keys
		// may be empty; record the deletion itself.
		details["row_deleted"] = true
	}
	scope := fullAdminScopeDetailsFromRequest(r)
	delete(scope, "store_id")
	if ac, err := adminapp.FromContext(r.Context()); err == nil && ac != nil {
		// The header store is the store the UI browses, whether or not the full
		// scope is set; the edited scope is store_id.
		if ui := sanitizeAdminScopeValue(ac.StoreID); ui != "" {
			scope["ui_store_id"] = ui
		}
	}
	result, errMsg := "success", ""
	if err != nil {
		result, errMsg = "error", "internal error"
		var appErr *apperror.Error
		if errors.As(err, &appErr) && appErr.Code != apperror.CodeInternal {
			errMsg = appErr.Message
		}
	}
	h.auditor.LogAction(r.Context(), adminapp.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       adminapp.AuditSettingsChange,
		ResourceType: "checkout_method",
		ResourceID:   string(kind) + ":" + code,
		// The edited scope (query) wins over the admin header scope, which only says
		// which store the admin UI is browsing.
		Details: mergeAuditDetails(scope, details),
		Result:  result,
		Error:   errMsg,
	})
}
