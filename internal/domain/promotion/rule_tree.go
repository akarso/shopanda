package promotion

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	domainpricing "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
)

const (
	nodeCombine   = "combine"
	nodeCartLines = "cart_lines"

	// MaxRuleDepth and MaxRuleNodes bound a rules tree so a stored rule
	// cannot make pricing slow.
	MaxRuleDepth = 20
	MaxRuleNodes = 500
)

// RuleLine is one cart line as seen by condition evaluators. Product facts
// (ProductID, SKU, ProductName, CategoryIDs, Attributes) are filled by the
// RuleContext's LoadCatalog only when a condition needs them.
type RuleLine struct {
	Item        *domainpricing.PricingItem
	VariantID   string
	Quantity    int
	ProductID   string
	SKU         string
	ProductName string
	// CategoryIDs holds the product's categories and all their parents.
	CategoryIDs []string
	// Attributes holds product attributes overlaid by variant attributes.
	Attributes map[string]interface{}
}

// CatalogLoader fills product facts on lines in place.
type CatalogLoader func(ctx context.Context, lines []RuleLine) error

// RuleContext is the cart a rules tree is evaluated against.
type RuleContext struct {
	Currency string
	// Subtotal is the cart value the subtotal condition compares: after
	// line discounts in a cart promotion, before catalog promotions in a
	// catalog promotion.
	Subtotal   shared.Money
	Lines      []RuleLine
	CustomerID string
	StoreID    string
	StoreCode  string
	Now        time.Time
	// Location is the time zone of the cart's store (locale.time_zone,
	// PR-2210) for the date, weekday and time of day conditions. Nil means UTC.
	Location    *time.Location
	LoadCatalog CatalogLoader

	catalogLoaded bool
}

// LocalNow returns Now in the store time zone.
func (rc *RuleContext) LocalNow() time.Time {
	if rc.Location == nil {
		return rc.Now.UTC()
	}
	return rc.Now.In(rc.Location)
}

// TotalQuantity returns the sum of line quantities.
func (rc *RuleContext) TotalQuantity() int {
	total := 0
	for _, l := range rc.Lines {
		total += l.Quantity
	}
	return total
}

func (rc *RuleContext) ensureCatalog(ctx context.Context) error {
	if rc.catalogLoaded {
		return nil
	}
	if rc.LoadCatalog == nil {
		return fmt.Errorf("promotion: product facts are not available for this condition")
	}
	if err := rc.LoadCatalog(ctx, rc.Lines); err != nil {
		return fmt.Errorf("promotion: load product facts: %w", err)
	}
	rc.catalogLoaded = true
	return nil
}

type nodeKind int

const (
	kindCombine nodeKind = iota + 1
	kindCartLines
	kindLeaf
	kindFunc
)

// RuleFunc is a programmatic condition (used to read rules saved before the
// rules tree). line is nil when evaluated at cart level.
type RuleFunc func(ctx context.Context, rc *RuleContext, line *RuleLine) (bool, error)

// Node is a parsed rules tree node.
type Node struct {
	kind nodeKind

	// combine and cart_lines
	all      bool
	expect   bool
	children []*Node

	// cart_lines
	measure string // lines | quantity
	countOp Operator
	count   int

	// leaf
	cond  Condition
	ctype ConditionType

	// func
	fn        RuleFunc
	lineScope bool
}

// NewFuncNode wraps fn. A line-scope fn at cart level is true when any line
// matches.
func NewFuncNode(lineScope bool, fn RuleFunc) *Node {
	return &Node{kind: kindFunc, fn: fn, lineScope: lineScope}
}

// AllOf combines nodes with "all are true", skipping nil. It returns nil when
// every node is nil.
func AllOf(nodes ...*Node) *Node {
	var kept []*Node
	for _, n := range nodes {
		if n != nil {
			kept = append(kept, n)
		}
	}
	switch len(kept) {
	case 0:
		return nil
	case 1:
		return kept[0]
	}
	return &Node{kind: kindCombine, all: true, expect: true, children: kept}
}

type nodeJSON struct {
	Type       string            `json:"type"`
	Aggregator string            `json:"aggregator,omitempty"`
	Value      json.RawMessage   `json:"value,omitempty"`
	Conditions []json.RawMessage `json:"conditions,omitempty"`
	Operator   string            `json:"operator,omitempty"`
	Key        string            `json:"key,omitempty"`
	Currency   string            `json:"currency,omitempty"`
	Measure    string            `json:"measure,omitempty"`
	Count      *int              `json:"count,omitempty"`
}

// IsConditionTree reports whether data is a rules tree (root type
// "combine") rather than a single condition saved before PR-1981.
func IsConditionTree(data []byte) bool {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return false
	}
	return head.Type == nodeCombine
}

// ParseConditions parses and validates a rules tree. The root must be a
// "combine" node.
func ParseConditions(data []byte, reg *EvaluatorRegistry) (*Node, error) {
	if !IsConditionTree(data) {
		return nil, fmt.Errorf("conditions: root must be a combine node")
	}
	p := treeParser{reg: reg}
	return p.parse(data, 1, false, "conditions")
}

// ParseActionFilter returns the action's optional "apply_to" tree (nil when
// absent). Only lines matching it get the discount (catalog) or count
// towards the discounted value (cart).
func ParseActionFilter(actions []byte, reg *EvaluatorRegistry) (*Node, error) {
	raw, err := actionFilterRaw(actions)
	if err != nil || raw == nil {
		return nil, err
	}
	if !IsConditionTree(raw) {
		return nil, fmt.Errorf("apply_to: root must be a combine node")
	}
	p := treeParser{reg: reg}
	return p.parse(raw, 1, false, "apply_to")
}

// HasActionFilter reports whether actions carry a non-null "apply_to".
func HasActionFilter(actions []byte) bool {
	raw, err := actionFilterRaw(actions)
	return err == nil && raw != nil
}

func actionFilterRaw(actions []byte) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(actions)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		// Not an object: no filter. The action decoder reports bad JSON.
		return nil, nil
	}
	var head struct {
		ApplyTo json.RawMessage `json:"apply_to"`
	}
	if err := json.Unmarshal(actions, &head); err != nil {
		return nil, fmt.Errorf("actions: %w", err)
	}
	if len(head.ApplyTo) == 0 || string(head.ApplyTo) == "null" {
		return nil, nil
	}
	return head.ApplyTo, nil
}

type treeParser struct {
	reg   *EvaluatorRegistry
	nodes int
}

func (p *treeParser) parse(data []byte, depth int, inLines bool, path string) (*Node, error) {
	if depth > MaxRuleDepth {
		return nil, fmt.Errorf("%s: rules are nested deeper than %d levels", path, MaxRuleDepth)
	}
	p.nodes++
	if p.nodes > MaxRuleNodes {
		return nil, fmt.Errorf("rules have more than %d conditions", MaxRuleNodes)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var nj nodeJSON
	if err := dec.Decode(&nj); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	switch nj.Type {
	case nodeCombine:
		return p.parseGroup(nj, depth, inLines, path)
	case nodeCartLines:
		if inLines {
			return nil, fmt.Errorf("%s: cart_lines cannot be nested in cart_lines", path)
		}
		return p.parseGroup(nj, depth, true, path)
	case "":
		return nil, fmt.Errorf("%s: type is required", path)
	default:
		return p.parseLeaf(nj, path)
	}
}

func (p *treeParser) parseGroup(nj nodeJSON, depth int, inLines bool, path string) (*Node, error) {
	if nj.Key != "" || nj.Currency != "" {
		return nil, fmt.Errorf("%s: %s takes no key or currency", path, nj.Type)
	}
	n := &Node{kind: kindCombine, expect: true}
	switch strings.TrimSpace(nj.Aggregator) {
	case "", "all":
		n.all = true
	case "any":
		n.all = false
	default:
		return nil, fmt.Errorf("%s: aggregator must be all or any", path)
	}
	if len(nj.Value) > 0 && string(nj.Value) != "null" {
		if err := json.Unmarshal(nj.Value, &n.expect); err != nil {
			return nil, fmt.Errorf("%s: value must be true or false", path)
		}
	}
	if nj.Type == nodeCartLines {
		n.kind = kindCartLines
		n.measure = nj.Measure
		if n.measure == "" {
			n.measure = "lines"
		}
		if n.measure != "lines" && n.measure != "quantity" {
			return nil, fmt.Errorf("%s: measure must be lines or quantity", path)
		}
		n.countOp = Operator(nj.Operator)
		if n.countOp == "" {
			n.countOp = OpGte
		}
		switch n.countOp {
		case OpEq, OpGt, OpGte, OpLt, OpLte:
		default:
			return nil, fmt.Errorf("%s: operator must be eq, gt, gte, lt or lte", path)
		}
		n.count = 1
		if nj.Count != nil {
			n.count = *nj.Count
		}
		if n.count < 0 {
			return nil, fmt.Errorf("%s: count must not be negative", path)
		}
	} else if nj.Operator != "" || nj.Measure != "" || nj.Count != nil {
		return nil, fmt.Errorf("%s: combine takes no operator, measure or count", path)
	}
	for i, raw := range nj.Conditions {
		child, err := p.parse(raw, depth+1, inLines, fmt.Sprintf("%s.conditions[%d]", path, i))
		if err != nil {
			return nil, err
		}
		n.children = append(n.children, child)
	}
	return n, nil
}

func (p *treeParser) parseLeaf(nj nodeJSON, path string) (*Node, error) {
	path = path + " (" + nj.Type + ")"
	if nj.Aggregator != "" || nj.Conditions != nil || nj.Measure != "" || nj.Count != nil {
		return nil, fmt.Errorf("%s: a condition takes no aggregator, conditions, measure or count", path)
	}
	def, ok := p.reg.ConditionType(nj.Type)
	if !ok {
		return nil, fmt.Errorf("%s: unknown condition type", path)
	}
	op := Operator(nj.Operator)
	if !containsOperator(def.Operators, op) {
		return nil, fmt.Errorf("%s: operator %q is not allowed", path, nj.Operator)
	}
	key := strings.TrimSpace(nj.Key)
	if def.KeyLabel != "" && key == "" {
		return nil, fmt.Errorf("%s: %s is required", path, strings.ToLower(def.KeyLabel))
	}
	if def.KeyLabel == "" && key != "" {
		return nil, fmt.Errorf("%s: takes no key", path)
	}
	currency := strings.ToUpper(strings.TrimSpace(nj.Currency))
	if def.Operand == OperandMoney {
		if !shared.IsValidCurrency(currency) {
			return nil, fmt.Errorf("%s: currency must be a 3-letter ISO 4217 code", path)
		}
	} else if currency != "" {
		return nil, fmt.Errorf("%s: takes no currency", path)
	}
	value, err := parseConditionValue(def.Operand, op, nj.Value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &Node{
		kind:  kindLeaf,
		ctype: def,
		cond: Condition{
			Type:     def.ID,
			Operator: op,
			Key:      key,
			Currency: currency,
			Value:    append(json.RawMessage(nil), nj.Value...),
			operand:  def.Operand,
			value:    value,
		},
	}, nil
}

// Eval evaluates the tree for the cart.
func (n *Node) Eval(ctx context.Context, rc *RuleContext) (bool, error) {
	return n.eval(ctx, rc, nil)
}

// EvalLine evaluates the tree for one line of rc (as in apply_to).
func (n *Node) EvalLine(ctx context.Context, rc *RuleContext, line *RuleLine) (bool, error) {
	return n.eval(ctx, rc, line)
}

func (n *Node) eval(ctx context.Context, rc *RuleContext, line *RuleLine) (bool, error) {
	switch n.kind {
	case kindCombine:
		return n.evalChildren(ctx, rc, line)
	case kindCartLines:
		measured := 0
		for i := range rc.Lines {
			ok, err := n.evalChildren(ctx, rc, &rc.Lines[i])
			if err != nil {
				return false, err
			}
			if !ok {
				continue
			}
			if n.measure == "quantity" {
				measured += rc.Lines[i].Quantity
			} else {
				measured++
			}
		}
		return compareNumber(n.countOp, float64(measured), []float64{float64(n.count)}), nil
	case kindLeaf:
		if n.ctype.NeedsCatalog {
			if err := rc.ensureCatalog(ctx); err != nil {
				return false, err
			}
		}
		return evalScoped(ctx, rc, line, n.ctype.Scope == ScopeLine, func(l *RuleLine) (bool, error) {
			return n.ctype.Eval(ctx, ConditionInput{Condition: n.cond, Cart: rc, Line: l})
		})
	case kindFunc:
		return evalScoped(ctx, rc, line, n.lineScope, func(l *RuleLine) (bool, error) {
			return n.fn(ctx, rc, l)
		})
	}
	return false, fmt.Errorf("promotion: invalid rules node")
}

// evalScoped runs a line-scope check on line, or on every line (any match)
// when there is no current line. Cart-scope checks get a nil line.
func evalScoped(ctx context.Context, rc *RuleContext, line *RuleLine, lineScope bool, check func(*RuleLine) (bool, error)) (bool, error) {
	if !lineScope {
		return check(nil)
	}
	if line != nil {
		return check(line)
	}
	for i := range rc.Lines {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		ok, err := check(&rc.Lines[i])
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// evalChildren: "all … true" = every child true; "all … false" = every
// child false; "any … true" = some child true; "any … false" = some child
// false. No children is true.
func (n *Node) evalChildren(ctx context.Context, rc *RuleContext, line *RuleLine) (bool, error) {
	for _, child := range n.children {
		got, err := child.eval(ctx, rc, line)
		if err != nil {
			return false, err
		}
		matches := got == n.expect
		if n.all && !matches {
			return false, nil
		}
		if !n.all && matches {
			return true, nil
		}
	}
	return n.all || len(n.children) == 0, nil
}
