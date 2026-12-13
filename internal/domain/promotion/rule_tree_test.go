package promotion_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
)

func ruleCart(t *testing.T) *promotion.RuleContext {
	t.Helper()
	return &promotion.RuleContext{
		Currency:   "EUR",
		Subtotal:   shared.MustNewMoney(8000, "EUR"),
		CustomerID: "c1",
		StoreCode:  "de",
		StoreID:    "s-de",
		// Saturday.
		Now: time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC),
		Lines: []promotion.RuleLine{
			{VariantID: "v1", Quantity: 2},
			{VariantID: "v2", Quantity: 3},
		},
		LoadCatalog: func(_ context.Context, lines []promotion.RuleLine) error {
			lines[0].SKU, lines[0].ProductID, lines[0].CategoryIDs = "SHOE-1", "p1", []string{"shoes", "clothing"}
			lines[0].Attributes = map[string]interface{}{"color": "Red", "size": float64(42)}
			lines[1].SKU, lines[1].ProductID, lines[1].CategoryIDs = "HAT-1", "p2", []string{"hats"}
			lines[1].Attributes = map[string]interface{}{"color": "blue", "material": []interface{}{"wool", "silk"}}
			return nil
		},
	}
}

func evalTree(t *testing.T, tree string) bool {
	t.Helper()
	n, err := promotion.ParseConditions([]byte(tree), promotion.NewEvaluatorRegistry())
	if err != nil {
		t.Fatalf("parse %s: %v", tree, err)
	}
	got, err := n.Eval(context.Background(), ruleCart(t))
	if err != nil {
		t.Fatalf("eval %s: %v", tree, err)
	}
	return got
}

func TestRuleTree_Conditions(t *testing.T) {
	cases := []struct {
		name string
		tree string
		want bool
	}{
		{"empty is true", `{"type":"combine"}`, true},
		{"subtotal gte", `{"type":"combine","conditions":[{"type":"cart_subtotal","operator":"gte","value":8000,"currency":"EUR"}]}`, true},
		{"subtotal other currency", `{"type":"combine","conditions":[{"type":"cart_subtotal","operator":"gte","value":1,"currency":"USD"}]}`, false},
		{"quantity between", `{"type":"combine","conditions":[{"type":"cart_quantity","operator":"between","value":[5,6]}]}`, true},
		{"sku in any line", `{"type":"combine","conditions":[{"type":"product_sku","operator":"in","value":["hat-1"]}]}`, true},
		{"category with parent", `{"type":"combine","conditions":[{"type":"product_category","operator":"in","value":["clothing"]}]}`, true},
		{"cart has no shoe", `{"type":"combine","value":false,"conditions":[{"type":"product_category","operator":"in","value":["shoes"]}]}`, false},
		{"attribute eq case-insensitive", `{"type":"combine","conditions":[{"type":"product_attribute","key":"color","operator":"eq","value":"red"}]}`, true},
		{"attribute number gt", `{"type":"combine","conditions":[{"type":"product_attribute","key":"size","operator":"gt","value":41}]}`, true},
		{"attribute list contains", `{"type":"combine","conditions":[{"type":"product_attribute","key":"material","operator":"contains","value":"sil"}]}`, true},
		{"missing attribute neq", `{"type":"combine","conditions":[{"type":"product_attribute","key":"brand","operator":"neq","value":"x"}]}`, true},
		{"any of false", `{"type":"combine","aggregator":"any","value":false,"conditions":[{"type":"customer_signed_in","operator":"eq","value":true},{"type":"currency","operator":"in","value":["USD"]}]}`, true},
		{"all of false", `{"type":"combine","aggregator":"all","value":false,"conditions":[{"type":"customer_signed_in","operator":"eq","value":true}]}`, false},
		{"weekday", `{"type":"combine","conditions":[{"type":"weekday","operator":"in","value":["sat","sun"]}]}`, true},
		{"overnight time", `{"type":"combine","conditions":[{"type":"time_of_day","operator":"between","value":["22:00","06:00"]}]}`, true},
		{"date range", `{"type":"combine","conditions":[{"type":"date","operator":"between","value":["2026-12-01","2026-12-24"]}]}`, true},
		{"store code", `{"type":"combine","conditions":[{"type":"store","operator":"in","value":["DE"]}]}`, true},
		{"store not in", `{"type":"combine","conditions":[{"type":"store","operator":"not_in","value":["s-de"]}]}`, false},
		{"same line needed", `{"type":"combine","conditions":[{"type":"cart_lines","conditions":[
			{"type":"product_sku","operator":"eq","value":"HAT-1"},
			{"type":"product_attribute","key":"color","operator":"eq","value":"red"}]}]}`, false},
		{"lines by quantity", `{"type":"combine","conditions":[{"type":"cart_lines","measure":"quantity","operator":"gte","count":3,"conditions":[
			{"type":"product_category","operator":"in","value":["hats"]}]}]}`, true},
		{"nested", `{"type":"combine","aggregator":"any","conditions":[
			{"type":"combine","conditions":[{"type":"cart_quantity","operator":"gt","value":100}]},
			{"type":"combine","conditions":[{"type":"line_quantity","operator":"gte","value":3}]}]}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalTree(t, tc.tree); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRuleTree_LazyCatalog(t *testing.T) {
	rc := ruleCart(t)
	calls := 0
	load := rc.LoadCatalog
	rc.LoadCatalog = func(ctx context.Context, lines []promotion.RuleLine) error {
		calls++
		return load(ctx, lines)
	}
	reg := promotion.NewEvaluatorRegistry()
	plain, _ := promotion.ParseConditions([]byte(`{"type":"combine","conditions":[{"type":"cart_quantity","operator":"gte","value":1}]}`), reg)
	if _, err := plain.Eval(context.Background(), rc); err != nil || calls != 0 {
		t.Fatalf("cart-only tree loaded facts: calls=%d err=%v", calls, err)
	}
	sku, _ := promotion.ParseConditions([]byte(`{"type":"combine","conditions":[{"type":"product_sku","operator":"eq","value":"x"},{"type":"product_sku","operator":"eq","value":"y"}]}`), reg)
	if _, err := sku.Eval(context.Background(), rc); err != nil {
		t.Fatal(err)
	}
	if _, err := sku.Eval(context.Background(), rc); err != nil || calls != 1 {
		t.Fatalf("want one load, got %d (err %v)", calls, err)
	}
}

func TestRuleTree_ActionFilter(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	f, err := promotion.ParseActionFilter([]byte(`{"type":"percentage","percentage":10,"apply_to":{"type":"combine","conditions":[{"type":"product_category","operator":"in","value":["shoes"]}]}}`), reg)
	if err != nil || f == nil {
		t.Fatalf("filter: %v %v", f, err)
	}
	rc := ruleCart(t)
	first, _ := f.EvalLine(context.Background(), rc, &rc.Lines[0])
	second, _ := f.EvalLine(context.Background(), rc, &rc.Lines[1])
	if !first || second {
		t.Fatalf("got %v %v, want true false", first, second)
	}
	if none, err := promotion.ParseActionFilter([]byte(`{"type":"percentage","percentage":10}`), reg); err != nil || none != nil {
		t.Fatalf("no apply_to: %v %v", none, err)
	}
	if none, err := promotion.ParseActionFilter([]byte(`[]`), reg); err != nil || none != nil {
		t.Fatalf("array actions: %v %v", none, err)
	}
}

func TestRuleTree_Invalid(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	cases := map[string]string{
		"not a tree":         `{"type":"min_cart_total","value":5}`,
		"unknown type":       `{"type":"combine","conditions":[{"type":"nope","operator":"eq","value":1}]}`,
		"bad operator":       `{"type":"combine","conditions":[{"type":"product","operator":"gt","value":["p1"]}]}`,
		"money no currency":  `{"type":"combine","conditions":[{"type":"cart_subtotal","operator":"gte","value":5}]}`,
		"money fraction":     `{"type":"combine","conditions":[{"type":"cart_subtotal","operator":"gte","value":5.5,"currency":"EUR"}]}`,
		"in needs list":      `{"type":"combine","conditions":[{"type":"product_sku","operator":"in","value":"A"}]}`,
		"between needs two":  `{"type":"combine","conditions":[{"type":"cart_quantity","operator":"between","value":[1]}]}`,
		"between reversed":   `{"type":"combine","conditions":[{"type":"cart_quantity","operator":"between","value":[5,1]}]}`,
		"bad date":           `{"type":"combine","conditions":[{"type":"date","operator":"eq","value":"24.12.2026"}]}`,
		"bad weekday":        `{"type":"combine","conditions":[{"type":"weekday","operator":"in","value":["monday"]}]}`,
		"attribute key":      `{"type":"combine","conditions":[{"type":"product_attribute","operator":"eq","value":"red"}]}`,
		"unknown field":      `{"type":"combine","foo":1}`,
		"bad aggregator":     `{"type":"combine","aggregator":"most"}`,
		"lines in lines":     `{"type":"combine","conditions":[{"type":"cart_lines","conditions":[{"type":"cart_lines"}]}]}`,
		"lines bad measure":  `{"type":"combine","conditions":[{"type":"cart_lines","measure":"weight"}]}`,
		"leaf with children": `{"type":"combine","conditions":[{"type":"cart_quantity","operator":"eq","value":1,"conditions":[]}]}`,
		"empty text":         `{"type":"combine","conditions":[{"type":"product_sku","operator":"eq","value":" "}]}`,
	}
	for name, tree := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := promotion.ParseConditions([]byte(tree), reg); err == nil {
				t.Fatalf("expected error for %s", tree)
			}
		})
	}
	deep := strings.Repeat(`{"type":"combine","conditions":[`, promotion.MaxRuleDepth+1) + strings.Repeat(`]}`, promotion.MaxRuleDepth+1)
	if _, err := promotion.ParseConditions([]byte(deep), reg); err == nil || !strings.Contains(err.Error(), "deeper") {
		t.Fatalf("expected depth error, got %v", err)
	}
}

func TestRegisterConditionType(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	def := promotion.ConditionType{
		ID: "product_name", Label: "Product name", Scope: promotion.ScopeLine,
		Operand: promotion.OperandText, Operators: []promotion.Operator{promotion.OpContains}, NeedsCatalog: true,
		Eval: func(_ context.Context, in promotion.ConditionInput) (bool, error) {
			return in.Compare(in.Line.ProductName)
		},
	}
	if err := reg.RegisterConditionType(def, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterConditionType(def, "demo"); err == nil {
		t.Fatal("expected duplicate error")
	}
	bad := def
	bad.ID = "combine"
	if err := reg.RegisterConditionType(bad, "demo"); err == nil {
		t.Fatal("expected reserved id error")
	}
	bad = def
	bad.ID, bad.Operators = "x_weekday", []promotion.Operator{promotion.OpContains}
	bad.Operand = promotion.OperandWeekday
	if err := reg.RegisterConditionType(bad, "demo"); err == nil {
		t.Fatal("expected operator/operand error")
	}
	types := reg.ConditionTypes()
	if types[0].ID != "cart_subtotal" || types[len(types)-1].ID != "product_name" {
		t.Fatalf("unexpected order: first %s last %s", types[0].ID, types[len(types)-1].ID)
	}
	n, err := promotion.ParseConditions([]byte(`{"type":"combine","conditions":[{"type":"product_name","operator":"contains","value":"boot"}]}`), reg)
	if err != nil {
		t.Fatal(err)
	}
	rc := ruleCart(t)
	rc.LoadCatalog = func(_ context.Context, lines []promotion.RuleLine) error {
		lines[1].ProductName = "Winter Boots"
		return nil
	}
	if ok, err := n.Eval(context.Background(), rc); err != nil || !ok {
		t.Fatalf("plugin type: %v %v", ok, err)
	}
}
