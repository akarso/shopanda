package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	httpshared "github.com/akarso/shopanda/internal/interfaces/http/shared"

	"github.com/akarso/shopanda/internal/application/admin"
	"github.com/akarso/shopanda/internal/domain/locale"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// PromotionAdminHandler serves promotion admin endpoints.
type PromotionAdminHandler struct {
	promotions promotion.PromotionRepository
	auditor    *admin.Auditor
	evaluators *promotion.EvaluatorRegistry
	regional   locale.ConfigGetter
	grid       promotion.GridReader
	batch      *admin.PromotionBatch
	now        func() time.Time
}

// NewPromotionAdminHandler creates a PromotionAdminHandler with a default auditor.
func NewPromotionAdminHandler(promotions promotion.PromotionRepository) *PromotionAdminHandler {
	return NewPromotionAdminHandlerWithAuditor(promotions, admin.NewAuditor(logger.New("info")))
}

// NewPromotionAdminHandlerWithAuditor creates a PromotionAdminHandler with a custom auditor.
func NewPromotionAdminHandlerWithAuditor(promotions promotion.PromotionRepository, auditor *admin.Auditor) *PromotionAdminHandler {
	if promotions == nil {
		panic("PromotionAdminHandler: promotions repository must not be nil")
	}
	if auditor == nil {
		panic("PromotionAdminHandler: auditor must not be nil")
	}
	return &PromotionAdminHandler{promotions: promotions, auditor: auditor, evaluators: promotion.NewEvaluatorRegistry(), now: time.Now}
}

// WithEvaluators sets the registry used to validate rules trees and list
// condition types; pass the one the pricing steps use so plugin types count.
func (h *PromotionAdminHandler) WithEvaluators(reg *promotion.EvaluatorRegistry) *PromotionAdminHandler {
	if reg == nil {
		panic("PromotionAdminHandler: evaluator registry must not be nil")
	}
	h.evaluators = reg
	return h
}

type promotionWriteRequest struct {
	Name             string                    `json:"name"`
	Type             string                    `json:"type"`
	Priority         *int                      `json:"priority"`
	Active           *bool                     `json:"active"`
	CouponBound      *bool                     `json:"coupon_bound"`
	StartAt          *string                   `json:"start_at"`
	EndAt            *string                   `json:"end_at"`
	ConditionType    string                    `json:"condition_type"`
	ConditionValue   int                       `json:"condition_value"`
	ActionType       string                    `json:"action_type"`
	ActionPercentage int                       `json:"action_percentage"`
	ActionAmount     int64                     `json:"action_amount"`
	ActionTiers      []admin.PromotionTierForm `json:"action_tiers"`
	ActionBuyQty     int                       `json:"action_buy_qty"`
	ActionGetQty     int                       `json:"action_get_qty"`
	Currency         string                    `json:"currency"`
	RulesMode        string                    `json:"rules_mode"`
	Conditions       json.RawMessage           `json:"conditions"`
	Actions          json.RawMessage           `json:"actions"`
}

type adminPromotionTierResponse struct {
	MinQty     int `json:"min_qty"`
	Percentage int `json:"percentage"`
}

type adminPromotionResponse struct {
	ID               string                       `json:"id"`
	Name             string                       `json:"name"`
	Type             string                       `json:"type"`
	Priority         int                          `json:"priority"`
	Active           bool                         `json:"active"`
	CouponBound      bool                         `json:"coupon_bound"`
	StartAt          string                       `json:"start_at,omitempty"`
	EndAt            string                       `json:"end_at,omitempty"`
	StartAtLocal     string                       `json:"start_at_local,omitempty"`
	EndAtLocal       string                       `json:"end_at_local,omitempty"`
	TimeZone         string                       `json:"time_zone"`
	ConditionType    string                       `json:"condition_type"`
	ConditionValue   int                          `json:"condition_value"`
	ActionType       string                       `json:"action_type"`
	ActionPercentage int                          `json:"action_percentage"`
	ActionAmount     int64                        `json:"action_amount"`
	ActionTiers      []adminPromotionTierResponse `json:"action_tiers,omitempty"`
	ActionBuyQty     int                          `json:"action_buy_qty,omitempty"`
	ActionGetQty     int                          `json:"action_get_qty,omitempty"`
	Currency         string                       `json:"currency,omitempty"`
	RulesFormat      string                       `json:"rules_format"`
	Conditions       json.RawMessage              `json:"conditions,omitempty"`
	Actions          json.RawMessage              `json:"actions,omitempty"`
	CreatedAt        string                       `json:"created_at"`
	UpdatedAt        string                       `json:"updated_at"`
}

func (h *PromotionAdminHandler) audit(r *http.Request, action admin.AuditAction, resourceID string, details map[string]interface{}, err error) {
	merged := mergeAuditDetails(details, fullAdminScopeDetailsFromRequest(r))
	result := "success"
	errMsg := ""
	if err != nil {
		result = "error"
		errMsg = err.Error()
	}
	h.auditor.LogAction(r.Context(), admin.AuditEntry{
		AdminID:      adminIDFromRequest(r),
		Action:       action,
		ResourceType: "promotion",
		ResourceID:   resourceID,
		Details:      merged,
		Result:       result,
		Error:        errMsg,
	})
}

func formatOptionalTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// promotionLocalLayout is the admin form's datetime-local value.
const promotionLocalLayout = "2006-01-02T15:04"

// formatLocalTime is t in the shop time zone for the admin form (PR-2212).
func formatLocalTime(t *time.Time, loc *time.Location) string {
	if t == nil {
		return ""
	}
	return t.In(loc).Format(promotionLocalLayout)
}

// parseOptionalTime reads a start or end: RFC 3339 with an offset (kept as
// that instant), or a local "2026-07-01T00:00[:00]" in the shop time zone
// (PR-2212). Stored in UTC.
func parseOptionalTime(raw *string, loc *time.Location) (*time.Time, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		parsed, err = time.ParseInLocation(promotionLocalLayout, trimmed, loc)
	}
	if err != nil {
		parsed, err = time.ParseInLocation(promotionLocalLayout+":05", trimmed, loc)
	}
	if err != nil {
		return nil, apperror.Validation("invalid datetime format; use 2026-07-01T00:00 (shop time zone) or RFC3339")
	}
	utc := parsed.UTC()
	return &utc, nil
}

// WithRegionalConfig enters and shows start/end in the shop time zone
// (PR-2212). Promotions are shared, so not a store's. Without it, UTC.
func (h *PromotionAdminHandler) WithRegionalConfig(cfg locale.ConfigGetter) *PromotionAdminHandler {
	h.regional = cfg
	return h
}

// timeZone is the shop time zone of start/end for one request.
func (h *PromotionAdminHandler) timeZone(r *http.Request) (*time.Location, error) {
	if h.regional == nil {
		return time.UTC, nil
	}
	return locale.ResolveTimeZone(r.Context(), h.regional, "")
}

func (h *PromotionAdminHandler) toResponse(p *promotion.Promotion, loc *time.Location) (adminPromotionResponse, error) {
	format := "legacy"
	var rules admin.PromotionRuleForm
	if admin.IsPromotionRuleTree(p.Conditions, p.Actions) {
		// Rules tree (PR-1981): no guided condition; the action fields are
		// filled for the list summary when the action is a core one.
		format = "tree"
		rules, _ = admin.DecodePromotionActionSummary(p.Type, p.Actions)
	} else {
		var err error
		rules, err = admin.DecodePromotionRules(p.Type, p.Conditions, p.Actions)
		if err != nil {
			return adminPromotionResponse{}, apperror.Validation(err.Error())
		}
	}
	return adminPromotionResponse{
		ID:               p.ID,
		Name:             p.Name,
		Type:             string(p.Type),
		Priority:         p.Priority,
		Active:           p.Active,
		CouponBound:      p.CouponBound,
		StartAt:          formatOptionalTime(p.StartAt),
		EndAt:            formatOptionalTime(p.EndAt),
		StartAtLocal:     formatLocalTime(p.StartAt, loc),
		EndAtLocal:       formatLocalTime(p.EndAt, loc),
		TimeZone:         loc.String(),
		ConditionType:    rules.ConditionType,
		ConditionValue:   rules.ConditionValue,
		ActionType:       rules.ActionType,
		ActionPercentage: rules.ActionPercentage,
		ActionAmount:     rules.ActionAmount,
		ActionTiers:      toAdminPromotionTierResponses(rules.ActionTiers),
		ActionBuyQty:     rules.ActionBuyQty,
		ActionGetQty:     rules.ActionGetQty,
		Currency:         rules.Currency,
		RulesFormat:      format,
		Conditions:       cloneRawJSON(p.Conditions),
		Actions:          cloneRawJSON(p.Actions),
		CreatedAt:        p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:        p.UpdatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func toAdminPromotionTierResponses(tiers []admin.PromotionTierForm) []adminPromotionTierResponse {
	if len(tiers) == 0 {
		return nil
	}
	out := make([]adminPromotionTierResponse, len(tiers))
	for i, tier := range tiers {
		out[i] = adminPromotionTierResponse{
			MinQty:     tier.MinQty,
			Percentage: tier.Percentage,
		}
	}
	return out
}

func cloneRawJSON(data []byte) json.RawMessage {
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	out := make(json.RawMessage, len(data))
	copy(out, data)
	return out
}

func applyAdvancedRules(p *promotion.Promotion, req promotionWriteRequest, reg *promotion.EvaluatorRegistry) error {
	if len(req.Conditions) == 0 || len(req.Actions) == 0 {
		return apperror.Validation("advanced rules require conditions and actions JSON")
	}
	if !json.Valid(req.Conditions) || !json.Valid(req.Actions) {
		return apperror.Validation("conditions and actions must be valid JSON")
	}
	if admin.IsPromotionRuleTree(req.Conditions, req.Actions) {
		conditions, actions, err := admin.ValidatePromotionRuleTree(p.Type, req.Conditions, req.Actions, reg)
		if err != nil {
			return apperror.Validation(err.Error())
		}
		p.Conditions = conditions
		p.Actions = actions
		p.UpdatedAt = time.Now().UTC()
		return nil
	}
	rules, err := admin.DecodePromotionRules(p.Type, req.Conditions, req.Actions)
	if err != nil {
		return apperror.Validation(err.Error())
	}
	conditions, actions, err := admin.EncodePromotionRules(p.Type, rules)
	if err != nil {
		return apperror.Validation(err.Error())
	}
	p.Conditions = conditions
	p.Actions = actions
	p.UpdatedAt = time.Now().UTC()
	return nil
}

func applyGuidedRules(p *promotion.Promotion, req promotionWriteRequest, mergeRules bool) error {
	if mergeRules && req.ConditionType == "" && req.ActionType == "" {
		p.UpdatedAt = time.Now().UTC()
		return nil
	}

	rules := admin.PromotionRuleForm{
		ConditionType:    req.ConditionType,
		ConditionValue:   req.ConditionValue,
		ActionType:       req.ActionType,
		ActionPercentage: req.ActionPercentage,
		ActionAmount:     req.ActionAmount,
		ActionTiers:      append([]admin.PromotionTierForm(nil), req.ActionTiers...),
		ActionBuyQty:     req.ActionBuyQty,
		ActionGetQty:     req.ActionGetQty,
		Currency:         req.Currency,
	}
	if mergeRules && admin.IsPromotionRuleTree(p.Conditions, p.Actions) && (req.ConditionType == "" || req.ActionType == "") {
		return apperror.Validation("this promotion uses a rules tree: send both condition_type and action_type to replace it, or use rules_mode advanced")
	}
	if mergeRules {
		existing, err := admin.DecodePromotionRules(p.Type, p.Conditions, p.Actions)
		if err != nil {
			return apperror.Validation(err.Error())
		}
		if strings.TrimSpace(req.Currency) == "" {
			rules.Currency = existing.Currency
		}
		if req.ConditionType == "" {
			rules.ConditionType = existing.ConditionType
			rules.ConditionValue = existing.ConditionValue
		}
		if req.ActionType == "" {
			rules.ActionType = existing.ActionType
			rules.ActionPercentage = existing.ActionPercentage
			rules.ActionAmount = existing.ActionAmount
			rules.ActionTiers = existing.ActionTiers
			rules.ActionBuyQty = existing.ActionBuyQty
			rules.ActionGetQty = existing.ActionGetQty
		}
	}
	conditions, actions, err := admin.EncodePromotionRules(p.Type, rules)
	if err != nil {
		return apperror.Validation(err.Error())
	}
	p.Conditions = conditions
	p.Actions = actions
	p.UpdatedAt = time.Now().UTC()
	return nil
}

func (h *PromotionAdminHandler) applyWriteRequest(p *promotion.Promotion, req promotionWriteRequest, mergeRules bool, loc *time.Location) error {
	if req.Name != "" {
		name := strings.TrimSpace(req.Name)
		if name == "" {
			return apperror.Validation("promotion name must not be empty")
		}
		p.Name = name
	}
	if req.Type != "" {
		typ := promotion.PromotionType(strings.TrimSpace(req.Type))
		if !typ.IsValid() {
			return apperror.Validation("promotion type must be catalog or cart")
		}
		p.Type = typ
	}
	if req.Priority != nil {
		p.Priority = *req.Priority
	}
	if req.Active != nil {
		p.Active = *req.Active
	}
	if req.CouponBound != nil {
		p.CouponBound = *req.CouponBound
	}
	if req.StartAt != nil {
		startAt, err := parseOptionalTime(req.StartAt, loc)
		if err != nil {
			return err
		}
		p.StartAt = startAt
	}
	if req.EndAt != nil {
		endAt, err := parseOptionalTime(req.EndAt, loc)
		if err != nil {
			return err
		}
		p.EndAt = endAt
	}
	if p.StartAt != nil && p.EndAt != nil && p.StartAt.After(*p.EndAt) {
		return apperror.Validation("start_at must be before end_at")
	}

	if strings.EqualFold(strings.TrimSpace(req.RulesMode), "advanced") {
		return applyAdvancedRules(p, req, h.evaluators)
	}

	return applyGuidedRules(p, req, mergeRules)
}

type adminConditionTypeResponse struct {
	ID           string   `json:"id"`
	Label        string   `json:"label"`
	Scope        string   `json:"scope"`
	Operand      string   `json:"operand"`
	Operators    []string `json:"operators"`
	KeyLabel     string   `json:"key_label,omitempty"`
	NeedsCatalog bool     `json:"needs_catalog"`
}

type adminOperatorResponse struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// RuleTypes handles GET /api/v1/admin/promotions/rule-types: the condition
// types (core and plugin) and operators a rules tree can use (PR-1981).
func (h *PromotionAdminHandler) RuleTypes() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defs := h.evaluators.ConditionTypes()
		types := make([]adminConditionTypeResponse, 0, len(defs))
		for _, def := range defs {
			ops := make([]string, len(def.Operators))
			for i, op := range def.Operators {
				ops[i] = string(op)
			}
			types = append(types, adminConditionTypeResponse{
				ID:           def.ID,
				Label:        def.Label,
				Scope:        string(def.Scope),
				Operand:      string(def.Operand),
				Operators:    ops,
				KeyLabel:     def.KeyLabel,
				NeedsCatalog: def.NeedsCatalog,
			})
		}
		operators := make([]adminOperatorResponse, 0, len(promotion.OperatorLabels))
		for _, o := range promotion.OperatorLabels {
			operators = append(operators, adminOperatorResponse{ID: string(o.Op), Label: o.Label})
		}
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"condition_types": types,
			"operators":       operators,
			"max_depth":       promotion.MaxRuleDepth,
			"max_nodes":       promotion.MaxRuleNodes,
		})
	}
}

// List handles GET /api/v1/admin/promotions.
func (h *PromotionAdminHandler) List() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		loc, err := h.timeZone(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		offset, limit, err := httpshared.ParseAdminPagination(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		if h.grid != nil {
			h.listGrid(w, r, loc, offset, limit)
			return
		}

		promotions, err := h.promotions.List(r.Context(), offset, limit)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}

		result := make([]adminPromotionResponse, 0, len(promotions))
		for i := range promotions {
			resp, err := h.toResponse(&promotions[i], loc)
			if err != nil {
				httpshared.JSONError(w, err)
				return
			}
			result = append(result, resp)
		}

		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"promotions": result,
		})
	}
}

// Get handles GET /api/v1/admin/promotions/{id}.
func (h *PromotionAdminHandler) Get() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		loc, err := h.timeZone(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		promotionID := r.PathValue("id")
		if promotionID == "" {
			verr := apperror.Validation("promotion id is required")
			h.audit(r, admin.AuditPromotionRead, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		p, err := h.promotions.FindByID(r.Context(), promotionID)
		if err != nil {
			h.audit(r, admin.AuditPromotionRead, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if p == nil {
			nf := apperror.NotFound("promotion not found")
			h.audit(r, admin.AuditPromotionRead, promotionID, nil, nf)
			httpshared.JSONError(w, nf)
			return
		}

		resp, err := h.toResponse(p, loc)
		if err != nil {
			h.audit(r, admin.AuditPromotionRead, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		h.audit(r, admin.AuditPromotionRead, promotionID, map[string]interface{}{"name": p.Name}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"promotion": resp,
		})
	}
}

// Create handles POST /api/v1/admin/promotions.
func (h *PromotionAdminHandler) Create() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		loc, err := h.timeZone(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		var req promotionWriteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			h.audit(r, admin.AuditPromotionCreate, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		typ := promotion.PromotionType(strings.TrimSpace(req.Type))
		if !typ.IsValid() {
			verr := apperror.Validation("promotion type must be catalog or cart")
			h.audit(r, admin.AuditPromotionCreate, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		p, err := promotion.NewPromotion(id.New(), strings.TrimSpace(req.Name), typ)
		if err != nil {
			verr := apperror.Validation(err.Error())
			h.audit(r, admin.AuditPromotionCreate, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}
		if req.Priority != nil {
			p.Priority = *req.Priority
		}
		if req.Active != nil {
			p.Active = *req.Active
		}
		if req.CouponBound != nil {
			p.CouponBound = *req.CouponBound
		}

		if err := h.applyWriteRequest(&p, req, false, loc); err != nil {
			h.audit(r, admin.AuditPromotionCreate, "", nil, err)
			httpshared.JSONError(w, err)
			return
		}

		if err := h.promotions.Save(r.Context(), &p); err != nil {
			h.audit(r, admin.AuditPromotionCreate, p.ID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		resp, err := h.toResponse(&p, loc)
		if err != nil {
			h.audit(r, admin.AuditPromotionCreate, p.ID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		h.audit(r, admin.AuditPromotionCreate, p.ID, map[string]interface{}{"name": p.Name, "type": p.Type}, nil)
		httpshared.JSON(w, http.StatusCreated, map[string]interface{}{
			"promotion": resp,
		})
	}
}

// Update handles PUT /api/v1/admin/promotions/{id}.
func (h *PromotionAdminHandler) Update() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		loc, err := h.timeZone(r)
		if err != nil {
			httpshared.JSONError(w, err)
			return
		}
		promotionID := r.PathValue("id")
		if promotionID == "" {
			verr := apperror.Validation("promotion id is required")
			h.audit(r, admin.AuditPromotionUpdate, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		var req promotionWriteRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			verr := apperror.Validation("invalid request body")
			h.audit(r, admin.AuditPromotionUpdate, promotionID, nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		p, err := h.promotions.FindByID(r.Context(), promotionID)
		if err != nil {
			h.audit(r, admin.AuditPromotionUpdate, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if p == nil {
			nf := apperror.NotFound("promotion not found")
			h.audit(r, admin.AuditPromotionUpdate, promotionID, nil, nf)
			httpshared.JSONError(w, nf)
			return
		}

		if err := h.applyWriteRequest(p, req, true, loc); err != nil {
			h.audit(r, admin.AuditPromotionUpdate, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		if err := h.promotions.Save(r.Context(), p); err != nil {
			h.audit(r, admin.AuditPromotionUpdate, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		resp, err := h.toResponse(p, loc)
		if err != nil {
			h.audit(r, admin.AuditPromotionUpdate, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		h.audit(r, admin.AuditPromotionUpdate, promotionID, map[string]interface{}{"name": p.Name}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"promotion": resp,
		})
	}
}

// Delete handles DELETE /api/v1/admin/promotions/{id}.
func (h *PromotionAdminHandler) Delete() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		promotionID := r.PathValue("id")
		if promotionID == "" {
			verr := apperror.Validation("promotion id is required")
			h.audit(r, admin.AuditPromotionDelete, "", nil, verr)
			httpshared.JSONError(w, verr)
			return
		}

		p, err := h.promotions.FindByID(r.Context(), promotionID)
		if err != nil {
			h.audit(r, admin.AuditPromotionDelete, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}
		if p == nil {
			nf := apperror.NotFound("promotion not found")
			h.audit(r, admin.AuditPromotionDelete, promotionID, nil, nf)
			httpshared.JSONError(w, nf)
			return
		}

		if err := h.promotions.Delete(r.Context(), promotionID); err != nil {
			h.audit(r, admin.AuditPromotionDelete, promotionID, nil, err)
			httpshared.JSONError(w, err)
			return
		}

		h.audit(r, admin.AuditPromotionDelete, promotionID, map[string]interface{}{"name": p.Name}, nil)
		httpshared.JSON(w, http.StatusOK, map[string]interface{}{
			"deleted": true,
		})
	}
}
