package promotion

import (
	"context"
	"strings"
)

const coreRegistrant = "core"

var (
	numberOps  = []Operator{OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpBetween}
	idListOps  = []Operator{OpIn, OpNotIn}
	textOps    = []Operator{OpEq, OpNeq, OpContains, OpNotContains, OpIn, OpNotIn}
	attrOps    = []Operator{OpEq, OpNeq, OpContains, OpNotContains, OpIn, OpNotIn, OpGt, OpGte, OpLt, OpLte, OpBetween}
	dateOps    = []Operator{OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpBetween}
	timeOps    = []Operator{OpGte, OpLt, OpBetween}
	boolOps    = []Operator{OpEq}
	weekdayKey = [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
)

func lineValue(get func(*RuleLine) interface{}) ConditionEvaluator {
	return func(_ context.Context, in ConditionInput) (bool, error) {
		if in.Line == nil {
			return false, nil
		}
		return in.Compare(get(in.Line))
	}
}

func cartValue(get func(*RuleContext) interface{}) ConditionEvaluator {
	return func(_ context.Context, in ConditionInput) (bool, error) {
		return in.Compare(get(in.Cart))
	}
}

// builtinConditionTypes are the core condition types. Customer group is not
// here: groups live in the b2b plugin, which can register its own type.
func builtinConditionTypes() []ConditionType {
	return []ConditionType{
		{
			ID: "cart_subtotal", Label: "Cart subtotal", Scope: ScopeCart,
			Operand: OperandMoney, Operators: numberOps,
			Eval: func(_ context.Context, in ConditionInput) (bool, error) {
				if in.Cart.Subtotal.Currency() != in.Condition.Currency {
					// Amount in another currency: never matches.
					return false, nil
				}
				return in.Compare(in.Cart.Subtotal.Amount())
			},
		},
		{
			ID: "cart_quantity", Label: "Total quantity in cart", Scope: ScopeCart,
			Operand: OperandNumber, Operators: numberOps,
			Eval: cartValue(func(rc *RuleContext) interface{} { return rc.TotalQuantity() }),
		},
		{
			ID: "product_sku", Label: "Product SKU", Scope: ScopeLine,
			Operand: OperandText, Operators: textOps, NeedsCatalog: true,
			Eval: lineValue(func(l *RuleLine) interface{} { return l.SKU }),
		},
		{
			ID: "product", Label: "Product", Scope: ScopeLine,
			Operand: OperandProduct, Operators: idListOps, NeedsCatalog: true,
			Eval: lineValue(func(l *RuleLine) interface{} { return l.ProductID }),
		},
		{
			ID: "product_category", Label: "Product category (with subcategories)", Scope: ScopeLine,
			Operand: OperandCategory, Operators: idListOps, NeedsCatalog: true,
			Eval: lineValue(func(l *RuleLine) interface{} { return l.CategoryIDs }),
		},
		{
			ID: "product_attribute", Label: "Product attribute", Scope: ScopeLine,
			Operand: OperandText, Operators: attrOps, KeyLabel: "Attribute code", NeedsCatalog: true,
			Eval: func(_ context.Context, in ConditionInput) (bool, error) {
				if in.Line == nil {
					return false, nil
				}
				return in.Compare(in.Line.Attributes[in.Condition.Key])
			},
		},
		{
			ID: "line_quantity", Label: "Quantity of the line", Scope: ScopeLine,
			Operand: OperandNumber, Operators: numberOps,
			Eval: lineValue(func(l *RuleLine) interface{} { return l.Quantity }),
		},
		{
			ID: "customer_signed_in", Label: "Customer is signed in", Scope: ScopeCart,
			Operand: OperandBool, Operators: boolOps,
			Eval: cartValue(func(rc *RuleContext) interface{} { return rc.CustomerID != "" }),
		},
		{
			ID: "date", Label: "Date (store time zone)", Scope: ScopeCart,
			Operand: OperandDate, Operators: dateOps,
			Eval: cartValue(func(rc *RuleContext) interface{} { return rc.LocalNow().Format("2006-01-02") }),
		},
		{
			ID: "weekday", Label: "Day of the week (store time zone)", Scope: ScopeCart,
			Operand: OperandWeekday, Operators: idListOps,
			Eval: cartValue(func(rc *RuleContext) interface{} { return weekdayKey[rc.LocalNow().Weekday()] }),
		},
		{
			ID: "time_of_day", Label: "Time of day (store time zone)", Scope: ScopeCart,
			Operand: OperandTime, Operators: timeOps,
			Eval: cartValue(func(rc *RuleContext) interface{} { return rc.LocalNow().Format("15:04") }),
		},
		{
			ID: "store", Label: "Store", Scope: ScopeCart,
			Operand: OperandStore, Operators: idListOps,
			Eval: cartValue(func(rc *RuleContext) interface{} {
				var keys []string
				for _, k := range []string{rc.StoreID, rc.StoreCode} {
					if strings.TrimSpace(k) != "" {
						keys = append(keys, k)
					}
				}
				return keys
			}),
		},
		{
			ID: "currency", Label: "Cart currency", Scope: ScopeCart,
			Operand: OperandCurrency, Operators: idListOps,
			Eval: cartValue(func(rc *RuleContext) interface{} { return rc.Currency }),
		},
	}
}
