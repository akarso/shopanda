package admin

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// PromotionTierForm is one quantity breakpoint for tiered catalog discounts.
type PromotionTierForm struct {
	MinQty     int `json:"min_qty"`
	Percentage int `json:"percentage"`
}

// PromotionRuleForm is the admin-facing representation of promotion conditions/actions.
type PromotionRuleForm struct {
	ConditionType    string // always, min_quantity, min_cart_total
	ConditionValue   int
	ActionType       string // percentage, fixed, tiered, buy_x_get_y
	ActionPercentage int
	ActionAmount     int64 // minor currency units
	ActionTiers      []PromotionTierForm
	ActionBuyQty     int
	ActionGetQty     int
	// Currency of ActionAmount (fixed) and ConditionValue (min_cart_total).
	// Required when either is used; ignored otherwise. Empty on rules saved
	// before PR-1914 (those amounts never apply in pricing).
	Currency string
}

// EncodePromotionRules maps admin form fields to JSON stored on promotion.Promotion.
func EncodePromotionRules(typ promotion.PromotionType, form PromotionRuleForm) (conditions, actions []byte, err error) {
	form.Currency = strings.ToUpper(strings.TrimSpace(form.Currency))
	conditions, err = encodePromotionCondition(typ, form)
	if err != nil {
		return nil, nil, err
	}
	actions, err = encodePromotionAction(typ, form)
	if err != nil {
		return nil, nil, err
	}
	return conditions, actions, nil
}

// DecodePromotionRules maps stored JSON back to admin form fields.
func DecodePromotionRules(typ promotion.PromotionType, conditions, actions []byte) (PromotionRuleForm, error) {
	form, err := decodePromotionCondition(typ, conditions)
	if err != nil {
		return PromotionRuleForm{}, err
	}
	actionForm, err := decodePromotionAction(typ, actions)
	if err != nil {
		return PromotionRuleForm{}, err
	}
	form.ActionType = actionForm.ActionType
	form.ActionPercentage = actionForm.ActionPercentage
	form.ActionAmount = actionForm.ActionAmount
	form.ActionTiers = actionForm.ActionTiers
	form.ActionBuyQty = actionForm.ActionBuyQty
	form.ActionGetQty = actionForm.ActionGetQty
	if form.Currency != "" && actionForm.Currency != "" && form.Currency != actionForm.Currency {
		return PromotionRuleForm{}, fmt.Errorf("condition currency %q and action currency %q must match", form.Currency, actionForm.Currency)
	}
	if form.Currency == "" {
		form.Currency = actionForm.Currency
	}
	return form, nil
}

// requireCurrency validates the currency an amount is expressed in.
func requireCurrency(what, currency string) error {
	if currency == "" {
		return fmt.Errorf("%s requires a currency", what)
	}
	if !shared.IsValidCurrency(currency) {
		return fmt.Errorf("%s currency must be a 3-letter ISO 4217 code, got %q", what, currency)
	}
	return nil
}

type conditionPayload struct {
	Type     string `json:"type"`
	Value    int    `json:"value,omitempty"`
	Currency string `json:"currency,omitempty"`
}

func encodePromotionCondition(typ promotion.PromotionType, form PromotionRuleForm) ([]byte, error) {
	condType := form.ConditionType
	if condType == "" {
		condType = "always"
	}
	switch condType {
	case "always":
		return json.Marshal(conditionPayload{Type: "always"})
	case "min_quantity":
		if typ != promotion.TypeCatalog {
			return nil, fmt.Errorf("min_quantity condition applies only to catalog promotions")
		}
		if form.ConditionValue <= 0 {
			return nil, fmt.Errorf("min_quantity value must be positive")
		}
		return json.Marshal(conditionPayload{Type: "min_quantity", Value: form.ConditionValue})
	case "min_cart_total":
		if typ != promotion.TypeCart {
			return nil, fmt.Errorf("min_cart_total condition applies only to cart promotions")
		}
		if form.ConditionValue <= 0 {
			return nil, fmt.Errorf("min_cart_total value must be positive")
		}
		if err := requireCurrency("min_cart_total", form.Currency); err != nil {
			return nil, err
		}
		return json.Marshal(conditionPayload{Type: "min_cart_total", Value: form.ConditionValue, Currency: form.Currency})
	default:
		return nil, fmt.Errorf("unknown condition type: %q", condType)
	}
}

func decodePromotionCondition(typ promotion.PromotionType, data []byte) (PromotionRuleForm, error) {
	if len(data) == 0 || string(data) == "null" || string(data) == "[]" {
		return PromotionRuleForm{ConditionType: "always"}, nil
	}
	var cfg conditionPayload
	if err := json.Unmarshal(data, &cfg); err != nil {
		return PromotionRuleForm{}, fmt.Errorf("decode conditions: %w", err)
	}
	switch cfg.Type {
	case "", "always":
		return PromotionRuleForm{ConditionType: "always"}, nil
	case "min_quantity":
		if typ != promotion.TypeCatalog {
			return PromotionRuleForm{}, fmt.Errorf("min_quantity condition is invalid for type %q", typ)
		}
		if cfg.Value <= 0 {
			return PromotionRuleForm{}, fmt.Errorf("min_quantity value must be positive")
		}
		return PromotionRuleForm{ConditionType: "min_quantity", ConditionValue: cfg.Value}, nil
	case "min_cart_total":
		if typ != promotion.TypeCart {
			return PromotionRuleForm{}, fmt.Errorf("min_cart_total condition is invalid for type %q", typ)
		}
		if cfg.Value <= 0 {
			return PromotionRuleForm{}, fmt.Errorf("min_cart_total value must be positive")
		}
		return PromotionRuleForm{ConditionType: "min_cart_total", ConditionValue: cfg.Value, Currency: strings.ToUpper(strings.TrimSpace(cfg.Currency))}, nil
	default:
		return PromotionRuleForm{}, fmt.Errorf("unsupported condition type: %q", cfg.Type)
	}
}

type actionPayload struct {
	Type       string              `json:"type"`
	Percentage int                 `json:"percentage,omitempty"`
	Amount     int64               `json:"amount,omitempty"`
	Currency   string              `json:"currency,omitempty"`
	Tiers      []PromotionTierForm `json:"tiers,omitempty"`
	BuyQty     int                 `json:"buy_qty,omitempty"`
	GetQty     int                 `json:"get_qty,omitempty"`
}

func encodePromotionAction(typ promotion.PromotionType, form PromotionRuleForm) ([]byte, error) {
	switch form.ActionType {
	case "percentage":
		if form.ActionPercentage <= 0 || form.ActionPercentage > 100 {
			return nil, fmt.Errorf("percentage must be between 1 and 100")
		}
		return json.Marshal(actionPayload{Type: "percentage", Percentage: form.ActionPercentage})
	case "fixed":
		if form.ActionAmount <= 0 {
			return nil, fmt.Errorf("fixed amount must be positive")
		}
		if err := requireCurrency("fixed amount", form.Currency); err != nil {
			return nil, err
		}
		return json.Marshal(actionPayload{Type: "fixed", Amount: form.ActionAmount, Currency: form.Currency})
	case "tiered":
		if typ != promotion.TypeCatalog {
			return nil, fmt.Errorf("tiered action applies only to catalog promotions")
		}
		if len(form.ActionTiers) == 0 {
			return nil, fmt.Errorf("tiered action requires at least one tier")
		}
		tiers := append([]PromotionTierForm(nil), form.ActionTiers...)
		if err := validatePromotionTiers(tiers); err != nil {
			return nil, err
		}
		return json.Marshal(actionPayload{Type: "tiered", Tiers: tiers})
	case "buy_x_get_y":
		if typ != promotion.TypeCatalog {
			return nil, fmt.Errorf("buy_x_get_y action applies only to catalog promotions")
		}
		if form.ActionBuyQty <= 0 {
			return nil, fmt.Errorf("buy_qty must be positive")
		}
		if form.ActionGetQty <= 0 {
			return nil, fmt.Errorf("get_qty must be positive")
		}
		return json.Marshal(actionPayload{Type: "buy_x_get_y", BuyQty: form.ActionBuyQty, GetQty: form.ActionGetQty})
	default:
		return nil, fmt.Errorf("unknown action type: %q", form.ActionType)
	}
}

func validatePromotionTiers(tiers []PromotionTierForm) error {
	prev := 0
	for i, tier := range tiers {
		if tier.MinQty <= 0 {
			return fmt.Errorf("tier %d min_qty must be positive", i)
		}
		if tier.MinQty <= prev {
			return fmt.Errorf("tier min_qty values must be strictly increasing")
		}
		if tier.Percentage <= 0 || tier.Percentage > 100 {
			return fmt.Errorf("tier %d percentage must be between 1 and 100", i)
		}
		prev = tier.MinQty
	}
	return nil
}

func decodePromotionAction(typ promotion.PromotionType, data []byte) (PromotionRuleForm, error) {
	if len(data) == 0 || string(data) == "null" || string(data) == "[]" {
		return PromotionRuleForm{}, fmt.Errorf("action config is required")
	}
	var cfg actionPayload
	if err := json.Unmarshal(data, &cfg); err != nil {
		return PromotionRuleForm{}, fmt.Errorf("decode actions: %w", err)
	}
	switch cfg.Type {
	case "percentage":
		if cfg.Percentage <= 0 || cfg.Percentage > 100 {
			return PromotionRuleForm{}, fmt.Errorf("percentage must be between 1 and 100")
		}
		return PromotionRuleForm{
			ActionType:       "percentage",
			ActionPercentage: cfg.Percentage,
		}, nil
	case "fixed":
		if cfg.Amount <= 0 {
			return PromotionRuleForm{}, fmt.Errorf("fixed amount must be positive")
		}
		return PromotionRuleForm{
			ActionType:   "fixed",
			ActionAmount: cfg.Amount,
			Currency:     strings.ToUpper(strings.TrimSpace(cfg.Currency)),
		}, nil
	case "tiered":
		if typ != promotion.TypeCatalog {
			return PromotionRuleForm{}, fmt.Errorf("tiered action is invalid for type %q", typ)
		}
		if len(cfg.Tiers) == 0 {
			return PromotionRuleForm{}, fmt.Errorf("tiered action requires at least one tier")
		}
		tiers := append([]PromotionTierForm(nil), cfg.Tiers...)
		if err := validatePromotionTiers(tiers); err != nil {
			return PromotionRuleForm{}, err
		}
		return PromotionRuleForm{
			ActionType:  "tiered",
			ActionTiers: tiers,
		}, nil
	case "buy_x_get_y":
		if typ != promotion.TypeCatalog {
			return PromotionRuleForm{}, fmt.Errorf("buy_x_get_y action is invalid for type %q", typ)
		}
		if cfg.BuyQty <= 0 {
			return PromotionRuleForm{}, fmt.Errorf("buy_qty must be positive")
		}
		if cfg.GetQty <= 0 {
			return PromotionRuleForm{}, fmt.Errorf("get_qty must be positive")
		}
		return PromotionRuleForm{
			ActionType:   "buy_x_get_y",
			ActionBuyQty: cfg.BuyQty,
			ActionGetQty: cfg.GetQty,
		}, nil
	default:
		return PromotionRuleForm{}, fmt.Errorf("unsupported action type: %q", cfg.Type)
	}
}
