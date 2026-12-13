package admin

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/promotion"
)

// IsPromotionRuleTree reports whether stored rules use the rules tree
// (PR-1981): conditions rooted at a combine node, or an action apply_to.
func IsPromotionRuleTree(conditions, actions []byte) bool {
	return promotion.IsConditionTree(conditions) || promotion.HasActionFilter(actions)
}

// ValidatePromotionRuleTree checks rules-tree conditions and an action with
// an optional apply_to tree, and returns the compact JSON to store. The
// action itself must be a core action (checked like the guided form) or a
// plugin action type registered in reg.
func ValidatePromotionRuleTree(typ promotion.PromotionType, conditions, actions []byte, reg *promotion.EvaluatorRegistry) ([]byte, []byte, error) {
	if !promotion.IsConditionTree(conditions) {
		return nil, nil, fmt.Errorf(`conditions must be a rules tree ({"type":"combine",...}) when the action uses apply_to`)
	}
	if _, err := promotion.ParseConditions(conditions, reg); err != nil {
		return nil, nil, err
	}
	if _, err := promotion.ParseActionFilter(actions, reg); err != nil {
		return nil, nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(actions, &fields); err != nil || fields == nil {
		return nil, nil, fmt.Errorf("actions must be a JSON object")
	}
	applyTo := fields["apply_to"]
	delete(fields, "apply_to")
	action, err := json.Marshal(fields)
	if err != nil {
		return nil, nil, err
	}
	action, err = validateTreeAction(typ, action, reg)
	if err != nil {
		return nil, nil, err
	}
	if len(applyTo) > 0 && string(applyTo) != "null" {
		var out map[string]json.RawMessage
		if err := json.Unmarshal(action, &out); err != nil {
			return nil, nil, err
		}
		out["apply_to"] = applyTo
		if action, err = json.Marshal(out); err != nil {
			return nil, nil, err
		}
	}
	var condOut bytes.Buffer
	if err := json.Compact(&condOut, conditions); err != nil {
		return nil, nil, err
	}
	var actOut bytes.Buffer
	if err := json.Compact(&actOut, action); err != nil {
		return nil, nil, err
	}
	return condOut.Bytes(), actOut.Bytes(), nil
}

func validateTreeAction(typ promotion.PromotionType, action []byte, reg *promotion.EvaluatorRegistry) ([]byte, error) {
	ruleType, err := promotion.RuleTypeFromConfig(action)
	if err != nil {
		return nil, fmt.Errorf("actions: %w", err)
	}
	switch ruleType {
	case "percentage", "fixed", "tiered", "buy_x_get_y":
		form, err := decodePromotionAction(typ, action)
		if err != nil {
			return nil, err
		}
		return encodePromotionAction(typ, form)
	}
	if typ == promotion.TypeCatalog && reg.HasCatalogAction(ruleType) {
		return action, nil
	}
	if typ == promotion.TypeCart && reg.HasCartAction(ruleType) {
		return action, nil
	}
	return nil, fmt.Errorf("unknown action type: %q", ruleType)
}

// DecodePromotionActionSummary reads the core action fields for display.
// It ignores apply_to and fails for plugin action types.
func DecodePromotionActionSummary(typ promotion.PromotionType, actions []byte) (PromotionRuleForm, error) {
	return decodePromotionAction(typ, actions)
}
