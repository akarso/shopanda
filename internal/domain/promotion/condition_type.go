package promotion

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
)

// Scope says what a condition type looks at.
type Scope string

const (
	// ScopeCart conditions look at the whole cart (subtotal, customer, date).
	ScopeCart Scope = "cart"
	// ScopeLine conditions look at one cart line (SKU, category, attribute).
	// Outside a "cart_lines" node or an action's apply_to filter, a line
	// condition is true when at least one line matches.
	ScopeLine Scope = "line"
)

// Operand is the kind of value a condition compares.
type Operand string

const (
	OperandNumber   Operand = "number"   // plain number (quantity)
	OperandMoney    Operand = "money"    // minor units + the leaf's currency
	OperandText     Operand = "text"     // text; ordering operators compare numbers
	OperandBool     Operand = "bool"     // true / false
	OperandDate     Operand = "date"     // YYYY-MM-DD in the store time zone
	OperandTime     Operand = "time"     // HH:MM in the store time zone
	OperandWeekday  Operand = "weekday"  // mon … sun
	OperandCategory Operand = "category" // category IDs
	OperandProduct  Operand = "product"  // product IDs
	OperandStore    Operand = "store"    // store codes or IDs
	OperandCurrency Operand = "currency" // ISO 4217 codes
)

// Operator compares the actual value with the condition value.
type Operator string

const (
	OpEq          Operator = "eq"
	OpNeq         Operator = "neq"
	OpGt          Operator = "gt"
	OpGte         Operator = "gte"
	OpLt          Operator = "lt"
	OpLte         Operator = "lte"
	OpBetween     Operator = "between"
	OpContains    Operator = "contains"
	OpNotContains Operator = "not_contains"
	OpIn          Operator = "in"
	OpNotIn       Operator = "not_in"
)

// OperatorLabels are the human labels for every operator, in display order.
var OperatorLabels = []struct {
	Op    Operator
	Label string
}{
	{OpEq, "is"},
	{OpNeq, "is not"},
	{OpGt, "greater than"},
	{OpGte, "at least"},
	{OpLt, "less than"},
	{OpLte, "at most"},
	{OpBetween, "between"},
	{OpContains, "contains"},
	{OpNotContains, "does not contain"},
	{OpIn, "is one of"},
	{OpNotIn, "is not one of"},
}

// operandOperators lists the operators each operand supports.
var operandOperators = map[Operand][]Operator{
	OperandNumber:   {OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpBetween},
	OperandMoney:    {OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpBetween},
	OperandText:     {OpEq, OpNeq, OpContains, OpNotContains, OpIn, OpNotIn, OpGt, OpGte, OpLt, OpLte, OpBetween},
	OperandBool:     {OpEq, OpNeq},
	OperandDate:     {OpEq, OpNeq, OpGt, OpGte, OpLt, OpLte, OpBetween},
	OperandTime:     {OpGt, OpGte, OpLt, OpLte, OpBetween},
	OperandWeekday:  {OpIn, OpNotIn},
	OperandCategory: {OpIn, OpNotIn},
	OperandProduct:  {OpIn, OpNotIn},
	OperandStore:    {OpIn, OpNotIn},
	OperandCurrency: {OpIn, OpNotIn},
}

// ConditionEvaluator decides one condition leaf. Most evaluators read one
// value and return in.Compare(value).
type ConditionEvaluator func(ctx context.Context, in ConditionInput) (bool, error)

// ConditionType describes a condition leaf a promotion rules tree can use.
type ConditionType struct {
	ID        string
	Label     string
	Scope     Scope
	Operand   Operand
	Operators []Operator
	// KeyLabel, when set, means the leaf needs a "key" (for example the
	// attribute code) and names it for the editor.
	KeyLabel string
	// NeedsCatalog loads product facts (SKU, product, categories,
	// attributes, name) for the cart lines before Eval runs.
	NeedsCatalog bool
	Eval         ConditionEvaluator
}

// Condition is one validated leaf of a rules tree.
type Condition struct {
	Type     string
	Operator Operator
	Key      string
	Currency string
	Value    json.RawMessage
	operand  Operand
	value    normalizedValue
}

// ConditionInput is what a ConditionEvaluator receives. Line is nil for a
// cart-scope type.
type ConditionInput struct {
	Condition Condition
	Cart      *RuleContext
	Line      *RuleLine
}

// Compare applies the leaf's operator to actual (string, number, bool,
// []string or []interface{}). For a list, a positive operator is true when
// any element matches; neq, not_contains and not_in are the negation.
func (in ConditionInput) Compare(actual interface{}) (bool, error) {
	return compareValue(in.Condition.operand, in.Condition.Operator, actual, in.Condition.value)
}

var conditionTypeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_.:-]{0,63}$`)

type registeredConditionType struct {
	registrant string
	def        ConditionType
}

// RegisterConditionType adds a rules-tree condition type. IDs are unique;
// "combine" and "cart_lines" are reserved for the tree's own nodes.
func (r *EvaluatorRegistry) RegisterConditionType(def ConditionType, registrant string) error {
	if r == nil {
		return fmt.Errorf("promotion: registry must not be nil")
	}
	registrant = normalizeRegistrant(registrant)
	if registrant == "" {
		return fmt.Errorf("promotion: registrant must not be empty")
	}
	if err := validateConditionType(def); err != nil {
		return err
	}
	def.Operators = append([]Operator(nil), def.Operators...)
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.conditionTypes[def.ID]; exists {
		return fmt.Errorf("promotion: condition type %q already registered", def.ID)
	}
	r.conditionTypes[def.ID] = registeredConditionType{registrant: registrant, def: def}
	r.conditionOrder = append(r.conditionOrder, def.ID)
	return nil
}

func validateConditionType(def ConditionType) error {
	if !conditionTypeIDPattern.MatchString(def.ID) {
		return fmt.Errorf("promotion: condition type id %q must match %s", def.ID, conditionTypeIDPattern)
	}
	if def.ID == nodeCombine || def.ID == nodeCartLines {
		return fmt.Errorf("promotion: condition type id %q is reserved", def.ID)
	}
	if def.Label == "" {
		return fmt.Errorf("promotion: condition type %q needs a label", def.ID)
	}
	if def.Scope != ScopeCart && def.Scope != ScopeLine {
		return fmt.Errorf("promotion: condition type %q: scope must be cart or line", def.ID)
	}
	supported, ok := operandOperators[def.Operand]
	if !ok {
		return fmt.Errorf("promotion: condition type %q: unknown operand %q", def.ID, def.Operand)
	}
	if len(def.Operators) == 0 {
		return fmt.Errorf("promotion: condition type %q needs at least one operator", def.ID)
	}
	for _, op := range def.Operators {
		if !containsOperator(supported, op) {
			return fmt.Errorf("promotion: condition type %q: operator %q is not valid for operand %q", def.ID, op, def.Operand)
		}
	}
	if def.Eval == nil {
		return fmt.Errorf("promotion: condition type %q needs an evaluator", def.ID)
	}
	return nil
}

func containsOperator(ops []Operator, op Operator) bool {
	for _, o := range ops {
		if o == op {
			return true
		}
	}
	return false
}

// ConditionType returns the registered condition type id.
func (r *EvaluatorRegistry) ConditionType(id string) (ConditionType, bool) {
	if r == nil {
		return ConditionType{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	reg, ok := r.conditionTypes[id]
	if !ok {
		return ConditionType{}, false
	}
	def := reg.def
	def.Operators = append([]Operator(nil), def.Operators...)
	return def, true
}

// ConditionTypes returns every registered condition type: core types in
// registration order, then plugin types sorted by id.
func (r *EvaluatorRegistry) ConditionTypes() []ConditionType {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	core := make([]ConditionType, 0, len(r.conditionOrder))
	plugins := make([]ConditionType, 0)
	for _, id := range r.conditionOrder {
		reg := r.conditionTypes[id]
		def := reg.def
		def.Operators = append([]Operator(nil), def.Operators...)
		if reg.registrant == coreRegistrant {
			core = append(core, def)
		} else {
			plugins = append(plugins, def)
		}
	}
	sort.Slice(plugins, func(i, j int) bool { return plugins[i].ID < plugins[j].ID })
	return append(core, plugins...)
}
