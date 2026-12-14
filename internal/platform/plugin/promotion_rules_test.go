package plugin_test

import (
	"context"
	"io"
	"testing"
	"time"

	domainpricing "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/extapi"
)

func TestApp_PromotionRules_RegisterCatalogCondition(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	app := &plugin.App{Logger: logger.NewWithWriter(io.Discard, "error")}
	app.SetPromotionEvaluatorRegistry(reg)

	if err := app.PromotionRules("acme.demo").RegisterCatalogCondition("line_over", func(_ context.Context, _ []byte, item *extapi.PromotionPricingItem) (bool, error) {
		return item.TotalAmount >= 5000, nil
	}); err != nil {
		t.Fatalf("RegisterCatalogCondition: %v", err)
	}

	item, err := domainpricing.NewPricingItem("v1", 1, shared.MustNewMoney(6000, "USD"))
	if err != nil {
		t.Fatalf("NewPricingItem: %v", err)
	}
	ok, err := reg.EvalCatalogCondition(context.Background(), "line_over", []byte(`{"type":"line_over"}`), &item)
	if err != nil {
		t.Fatalf("EvalCatalogCondition: %v", err)
	}
	if !ok {
		t.Fatal("expected condition to match")
	}
}

func TestApp_PromotionRules_RegisterCatalogAction(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	app := &plugin.App{Logger: logger.NewWithWriter(io.Discard, "error")}
	app.SetPromotionEvaluatorRegistry(reg)

	if err := app.PromotionRules("acme.demo").RegisterCatalogAction("bonus", func(_ context.Context, _ []byte, item *extapi.PromotionPricingItem) (int64, error) {
		return item.TotalAmount / 10, nil
	}); err != nil {
		t.Fatalf("RegisterCatalogAction: %v", err)
	}

	item, err := domainpricing.NewPricingItem("v1", 1, shared.MustNewMoney(1000, "USD"))
	if err != nil {
		t.Fatalf("NewPricingItem: %v", err)
	}
	got, err := reg.EvalCatalogAction(context.Background(), "bonus", []byte(`{"type":"bonus"}`), &item, "USD")
	if err != nil {
		t.Fatalf("EvalCatalogAction: %v", err)
	}
	if got.Amount() != 100 {
		t.Fatalf("discount = %d", got.Amount())
	}
}

func TestApp_PromotionRules_RejectsNegativeDiscount(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	app := &plugin.App{Logger: logger.NewWithWriter(io.Discard, "error")}
	app.SetPromotionEvaluatorRegistry(reg)

	if err := app.PromotionRules("acme.demo").RegisterCatalogAction("bad", func(_ context.Context, _ []byte, _ *extapi.PromotionPricingItem) (int64, error) {
		return -1, nil
	}); err != nil {
		t.Fatalf("RegisterCatalogAction: %v", err)
	}

	item, err := domainpricing.NewPricingItem("v1", 1, shared.MustNewMoney(1000, "USD"))
	if err != nil {
		t.Fatalf("NewPricingItem: %v", err)
	}
	if _, err := reg.EvalCatalogAction(context.Background(), "bad", []byte(`{"type":"bad"}`), &item, "USD"); err == nil {
		t.Fatal("expected negative discount error")
	}
}

func TestApp_SetPromotionEvaluatorRegistry_NilPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic for nil promotion evaluator registry")
		}
	}()
	app := &plugin.App{}
	app.SetPromotionEvaluatorRegistry(nil)
}

func TestApp_PromotionRules_RequiresSetRegistry(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when promotion evaluator registry not configured")
		}
	}()
	app := &plugin.App{Logger: logger.NewWithWriter(io.Discard, "error")}
	app.PromotionRules("acme.demo")
}

func TestApp_PromotionRules_ConditionTypeSeesShopTimeZone(t *testing.T) {
	reg := promotion.NewEvaluatorRegistry()
	app := &plugin.App{Logger: logger.NewWithWriter(io.Discard, "error")}
	app.SetPromotionEvaluatorRegistry(reg)

	var seen time.Time
	if err := app.PromotionRules("acme.demo").RegisterConditionType(extapi.PromotionConditionType{
		ID: "acme_hour", Label: "Hour", Scope: "cart", Operand: "number", Operators: []string{"eq"},
		Eval: func(_ context.Context, in extapi.PromotionConditionInput) (bool, error) {
			seen = in.Cart.Now
			return in.Compare(float64(in.Cart.Now.Hour()))
		},
	}); err != nil {
		t.Fatalf("RegisterConditionType: %v", err)
	}
	tree, err := promotion.ParseConditions([]byte(`{"type":"combine","conditions":[{"type":"acme_hour","operator":"eq","value":0}]}`), reg)
	if err != nil {
		t.Fatalf("ParseConditions: %v", err)
	}
	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	now := time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC)
	ok, err := tree.Eval(context.Background(), &promotion.RuleContext{Currency: "EUR", Subtotal: shared.MustZero("EUR"), Now: now, Location: warsaw})
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if !ok || seen.Location() != warsaw || !seen.Equal(now) {
		t.Fatalf("plugin saw %v (match %v), want %v in Europe/Warsaw", seen, ok, now)
	}
}
