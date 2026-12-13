package admin_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/interfaces/http/admin"
	"github.com/akarso/shopanda/internal/platform/id"
)

func treePromotionPayload() map[string]interface{} {
	payload := catalogPromotionPayload("Tree Promo")
	payload["rules_mode"] = "advanced"
	payload["conditions"] = map[string]interface{}{
		"type": "combine", "aggregator": "any",
		"conditions": []interface{}{
			map[string]interface{}{"type": "cart_subtotal", "operator": "gte", "value": 5000, "currency": "eur"},
			map[string]interface{}{"type": "cart_lines", "measure": "quantity", "count": 3, "conditions": []interface{}{
				map[string]interface{}{"type": "product_attribute", "key": "color", "operator": "in", "value": []string{"red", "blue"}},
			}},
		},
	}
	payload["actions"] = map[string]interface{}{
		"type": "percentage", "percentage": 15,
		"apply_to": map[string]interface{}{"type": "combine", "conditions": []interface{}{
			map[string]interface{}{"type": "product_category", "operator": "in", "value": []string{"c1"}},
		}},
	}
	return payload
}

func TestPromotionAdminHandler_Create_RuleTree(t *testing.T) {
	var saved *promotion.Promotion
	repo := &mockPromotionAdminRepo{saveFn: func(_ context.Context, p *promotion.Promotion) error {
		saved = p
		return nil
	}}
	h := admin.NewPromotionAdminHandler(repo)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/admin/promotions", promotionBody(t, treePromotionPayload()))
	newPromotionAdminRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
	}
	if !promotion.IsConditionTree(saved.Conditions) || !promotion.HasActionFilter(saved.Actions) {
		t.Fatalf("saved rules lost the tree: %s / %s", saved.Conditions, saved.Actions)
	}
	if _, err := promotion.ParseConditions(saved.Conditions, promotion.NewEvaluatorRegistry()); err != nil {
		t.Fatalf("saved conditions do not parse: %v", err)
	}
	body := parsePageBody(t, rec)
	promo := body["data"].(map[string]interface{})["promotion"].(map[string]interface{})
	if promo["rules_format"] != "tree" || promo["action_type"] != "percentage" {
		t.Fatalf("rules_format=%v action_type=%v", promo["rules_format"], promo["action_type"])
	}
}

func TestPromotionAdminHandler_Create_RuleTreeRejectsInvalid(t *testing.T) {
	cases := map[string]func(map[string]interface{}){
		"unknown condition": func(p map[string]interface{}) {
			p["conditions"] = map[string]interface{}{"type": "combine", "conditions": []interface{}{
				map[string]interface{}{"type": "customer_group", "operator": "in", "value": []string{"vip"}}}}
		},
		"bad operator": func(p map[string]interface{}) {
			p["conditions"] = map[string]interface{}{"type": "combine", "conditions": []interface{}{
				map[string]interface{}{"type": "store", "operator": "gt", "value": 1}}}
		},
		"apply_to with legacy conditions": func(p map[string]interface{}) {
			p["conditions"] = map[string]interface{}{"type": "always"}
		},
		"tiered on cart": func(p map[string]interface{}) {
			p["type"] = "cart"
			p["actions"] = map[string]interface{}{"type": "tiered", "tiers": []interface{}{map[string]interface{}{"min_qty": 2, "percentage": 5}}}
		},
		"unknown action": func(p map[string]interface{}) {
			p["actions"] = map[string]interface{}{"type": "magic"}
		},
		"fixed without currency": func(p map[string]interface{}) {
			p["actions"] = map[string]interface{}{"type": "fixed", "amount": 100}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			repo := &mockPromotionAdminRepo{saveFn: func(context.Context, *promotion.Promotion) error {
				t.Fatal("save must not be called")
				return nil
			}}
			payload := treePromotionPayload()
			mutate(payload)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/api/v1/admin/promotions", promotionBody(t, payload))
			newPromotionAdminRouter(admin.NewPromotionAdminHandler(repo)).ServeHTTP(rec, req)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d; body: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestPromotionAdminHandler_Update_RuleTreeKeepsTreeOnRename(t *testing.T) {
	promoID := id.New()
	stored := &promotion.Promotion{
		ID: promoID, Name: "Tree", Type: promotion.TypeCart, Active: true,
		Conditions: []byte(`{"type":"combine","conditions":[{"type":"cart_quantity","operator":"gte","value":2}]}`),
		Actions:    []byte(`{"type":"percentage","percentage":10}`),
		CreatedAt:  time.Now(), UpdatedAt: time.Now(),
	}
	repo := &mockPromotionAdminRepo{
		findByIDFn: func(context.Context, string) (*promotion.Promotion, error) { cp := *stored; return &cp, nil },
		saveFn: func(_ context.Context, p *promotion.Promotion) error {
			stored = p
			return nil
		},
	}
	router := newPromotionAdminRouter(admin.NewPromotionAdminHandler(repo))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/promotions/"+promoID, strings.NewReader(`{"name":"Renamed"}`)))
	if rec.Code != http.StatusOK || !promotion.IsConditionTree(stored.Conditions) {
		t.Fatalf("rename: status %d, conditions %s; body %s", rec.Code, stored.Conditions, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/v1/admin/promotions/"+promoID, strings.NewReader(`{"action_type":"percentage","action_percentage":20}`)))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("partial guided update on a tree: status %d, want 422; body %s", rec.Code, rec.Body.String())
	}
}

func TestPromotionAdminHandler_RuleTypes(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	if err := reg.RegisterConditionType(promotion.ConditionType{
		ID: "demo.flag", Label: "Demo flag", Scope: promotion.ScopeCart,
		Operand: promotion.OperandBool, Operators: []promotion.Operator{promotion.OpEq},
		Eval: func(context.Context, promotion.ConditionInput) (bool, error) { return true, nil },
	}, "demo"); err != nil {
		t.Fatal(err)
	}
	h := admin.NewPromotionAdminHandler(&mockPromotionAdminRepo{}).WithEvaluators(reg)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/promotions/rule-types", h.RuleTypes())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/admin/promotions/rule-types", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Data struct {
			ConditionTypes []struct {
				ID        string   `json:"id"`
				Scope     string   `json:"scope"`
				Operators []string `json:"operators"`
				KeyLabel  string   `json:"key_label"`
			} `json:"condition_types"`
			Operators []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
			} `json:"operators"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, ct := range body.Data.ConditionTypes {
		ids[ct.ID] = true
		if ct.ID == "product_attribute" && ct.KeyLabel == "" {
			t.Fatal("product_attribute needs a key label")
		}
	}
	for _, want := range []string{"cart_subtotal", "cart_quantity", "product_sku", "product", "product_category", "product_attribute", "customer_signed_in", "date", "weekday", "time_of_day", "store", "currency", "demo.flag"} {
		if !ids[want] {
			t.Fatalf("missing condition type %q in %v", want, ids)
		}
	}
	if len(body.Data.Operators) == 0 || body.Data.Operators[0].ID != "eq" {
		t.Fatalf("operators: %+v", body.Data.Operators)
	}
}
