package pricing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	domain "github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/domain/shared"
)

// CatalogPromotionStep applies catalog-level promotions as per-item discount
// adjustments in the pricing pipeline.
//
// Promotions run in priority order. On each line a promotion is computed on
// the line value left after the earlier promotions' discounts and capped at
// it, so stacked percentages compound and a line never goes below zero.
// Fixed amounts apply only when their currency matches the cart currency.
//
// Automatic promotions (CouponBound=false) always apply when eligible.
// Coupon-bound promotions apply only when Meta["coupon_code"] matches a valid
// coupon linked to the promotion.
//
// Rules-tree conditions (PR-1981) decide whether the promotion applies to the
// cart; the action's optional apply_to tree picks the lines that get the
// discount. A condition saved before the tree (always, min_quantity, plugin
// type) is read as a line filter, as before.
type CatalogPromotionStep struct {
	promotions promotion.PromotionRepository
	coupons    promotion.CouponRepository
	evaluators *promotion.EvaluatorRegistry
	facts      promotion.CatalogLoader
	zone       TimeZoneFunc
}

// NewCatalogPromotionStep returns a new CatalogPromotionStep.
func NewCatalogPromotionStep(
	promotions promotion.PromotionRepository,
	coupons promotion.CouponRepository,
	evaluators *promotion.EvaluatorRegistry,
) *CatalogPromotionStep {
	if evaluators == nil {
		evaluators = promotion.NewEvaluatorRegistry()
	}
	return &CatalogPromotionStep{
		promotions: promotions,
		coupons:    coupons,
		evaluators: evaluators,
	}
}

// WithCatalogFacts sets the loader for product facts used by rules-tree
// conditions (SKU, category, attribute). Without it such conditions fail.
func (s *CatalogPromotionStep) WithCatalogFacts(loader promotion.CatalogLoader) *CatalogPromotionStep {
	s.facts = loader
	return s
}

// WithTimeZone sets the time zone of date, weekday and time of day
// conditions, per the cart's store. Without it they use UTC.
func (s *CatalogPromotionStep) WithTimeZone(zone TimeZoneFunc) *CatalogPromotionStep {
	s.zone = zone
	return s
}

func (s *CatalogPromotionStep) Name() string { return "catalog_promotions" }

// Apply loads active catalog promotions and applies matching discounts to
// each item in the pricing context.
func (s *CatalogPromotionStep) Apply(ctx context.Context, pctx *domain.PricingContext) error {
	promos, err := s.promotions.ListActive(ctx, promotion.TypeCatalog)
	if err != nil {
		return fmt.Errorf("catalog promotions: list: %w", err)
	}
	if len(promos) == 0 {
		return nil
	}

	now := time.Now()
	couponCode, _ := pctx.Meta["coupon_code"].(string)
	var rc *promotion.RuleContext

	for _, p := range promos {
		if !p.IsEligible(now) {
			continue
		}
		if p.CouponBound {
			if couponCode == "" {
				continue
			}
			coupon, err := s.coupons.FindByCode(ctx, couponCode)
			if err != nil {
				return fmt.Errorf("catalog promotions: coupon lookup: %w", err)
			}
			if coupon == nil || coupon.PromotionID != p.ID || !coupon.CanRedeem() {
				continue
			}
		}

		conditions, filter, err := s.compileRules(p)
		if err != nil {
			return fmt.Errorf("catalog promotions: %q: conditions: %w", p.Name, err)
		}
		act, err := decodeCatalogAction(p.Actions, s.evaluators)
		if err != nil {
			return fmt.Errorf("catalog promotions: %q: actions: %w", p.Name, err)
		}
		if rc == nil {
			// Subtotal is the cart value before catalog promotions, so a
			// subtotal condition does not depend on promotion order.
			subtotal, err := itemsRemaining(pctx.Currency, pctx.Items)
			if err != nil {
				return fmt.Errorf("catalog promotions: subtotal: %w", err)
			}
			loc, err := s.zone.location(ctx, pctx)
			if err != nil {
				return fmt.Errorf("catalog promotions: %w", err)
			}
			rc = newRuleContext(ctx, pctx, subtotal, s.facts, loc)
		}
		if conditions != nil {
			ok, err := conditions.Eval(ctx, rc)
			if err != nil {
				return fmt.Errorf("catalog promotions: %q: condition: %w", p.Name, err)
			}
			if !ok {
				continue
			}
		}

		for i := range pctx.Items {
			item := &pctx.Items[i]
			if filter != nil {
				ok, err := filter.EvalLine(ctx, rc, &rc.Lines[i])
				if err != nil {
					return fmt.Errorf("catalog promotions: %q: condition: %w", p.Name, err)
				}
				if !ok {
					continue
				}
			}
			remaining, err := lineRemaining(*item)
			if err != nil {
				return fmt.Errorf("catalog promotions: %q: line remaining: %w", p.Name, err)
			}
			if remaining.IsZero() {
				continue
			}
			discount, err := act.compute(ctx, item, remaining, pctx.Currency, s.evaluators)
			if err != nil {
				return fmt.Errorf("catalog promotions: %q: compute: %w", p.Name, err)
			}
			discount, err = capDiscount(discount, remaining)
			if err != nil {
				return fmt.Errorf("catalog promotions: %q: cap: %w", p.Name, err)
			}
			if discount.IsZero() {
				continue
			}
			adj, err := domain.NewAdjustment(domain.AdjustmentDiscount, "promo."+p.ID, discount)
			if err != nil {
				return fmt.Errorf("catalog promotions: %q: adjustment: %w", p.Name, err)
			}
			adj.Description = p.Name
			item.Adjustments = append(item.Adjustments, adj)
		}
	}
	return nil
}

// compileRules returns the cart-level conditions (nil = always) and the line
// filter (nil = every line). A pre-tree condition becomes the line filter.
func (s *CatalogPromotionStep) compileRules(p promotion.Promotion) (conditions, filter *promotion.Node, err error) {
	if promotion.IsConditionTree(p.Conditions) {
		conditions, err = promotion.ParseConditions(p.Conditions, s.evaluators)
		if err != nil {
			return nil, nil, err
		}
	} else {
		cond, err := decodeCatalogCondition(p.Conditions, s.evaluators)
		if err != nil {
			return nil, nil, err
		}
		if cond.typ != "always" {
			reg := s.evaluators
			filter = promotion.NewFuncNode(true, func(ctx context.Context, _ *promotion.RuleContext, line *promotion.RuleLine) (bool, error) {
				return cond.matches(ctx, line.Item, reg)
			})
		}
	}
	applyTo, err := promotion.ParseActionFilter(p.Actions, s.evaluators)
	if err != nil {
		return nil, nil, err
	}
	return conditions, promotion.AllOf(filter, applyTo), nil
}

// ── condition / action decoding ─────────────────────────────────────────

type conditionConfig struct {
	Type     string `json:"type"`
	Value    int    `json:"value,omitempty"`
	Currency string `json:"currency,omitempty"`
}

type catalogCondition struct {
	typ       string
	value     int
	raw       []byte
	usePlugin bool
}

func decodeCatalogCondition(data []byte, reg *promotion.EvaluatorRegistry) (catalogCondition, error) {
	if len(data) == 0 || string(data) == "null" {
		return catalogCondition{typ: "always"}, nil
	}
	var cfg conditionConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return catalogCondition{}, fmt.Errorf("decode: %w", err)
	}
	switch cfg.Type {
	case "always":
		return catalogCondition{typ: cfg.Type}, nil
	case "min_quantity":
		if cfg.Value <= 0 {
			return catalogCondition{}, fmt.Errorf("min_quantity value must be positive, got %d", cfg.Value)
		}
		return catalogCondition{typ: cfg.Type, value: cfg.Value}, nil
	default:
		if reg != nil && reg.HasCatalogCondition(cfg.Type) {
			return catalogCondition{typ: cfg.Type, raw: append([]byte(nil), data...), usePlugin: true}, nil
		}
		return catalogCondition{}, fmt.Errorf("unknown condition type: %q", cfg.Type)
	}
}

func (c catalogCondition) matches(ctx context.Context, item *domain.PricingItem, reg *promotion.EvaluatorRegistry) (bool, error) {
	if c.usePlugin {
		return reg.EvalCatalogCondition(ctx, c.typ, c.raw, item)
	}
	switch c.typ {
	case "always":
		return true, nil
	case "min_quantity":
		return item.Quantity >= c.value, nil
	default:
		return false, nil
	}
}

type actionConfig struct {
	Type       string `json:"type"`
	Percentage int    `json:"percentage,omitempty"`
	Amount     int64  `json:"amount,omitempty"`
	Currency   string `json:"currency,omitempty"`
	Tiers      []struct {
		MinQty     int `json:"min_qty"`
		Percentage int `json:"percentage"`
	} `json:"tiers,omitempty"`
	BuyQty int `json:"buy_qty,omitempty"`
	GetQty int `json:"get_qty,omitempty"`
}

type promotionTier struct {
	minQty     int
	percentage int
}

type catalogAction struct {
	typ        string
	percentage int
	amount     int64
	currency   string
	tiers      []promotionTier
	buyQty     int
	getQty     int
	raw        []byte
	usePlugin  bool
}

func decodeCatalogAction(data []byte, reg *promotion.EvaluatorRegistry) (catalogAction, error) {
	if len(data) == 0 || string(data) == "null" {
		return catalogAction{}, fmt.Errorf("action config is required")
	}
	var cfg actionConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return catalogAction{}, fmt.Errorf("decode: %w", err)
	}
	switch cfg.Type {
	case "percentage":
		if cfg.Percentage <= 0 || cfg.Percentage > 100 {
			return catalogAction{}, fmt.Errorf("percentage must be 1-100, got %d", cfg.Percentage)
		}
		return catalogAction{typ: cfg.Type, percentage: cfg.Percentage}, nil
	case "fixed":
		if cfg.Amount <= 0 {
			return catalogAction{}, fmt.Errorf("fixed amount must be positive")
		}
		return catalogAction{typ: cfg.Type, amount: cfg.Amount, currency: cfg.Currency}, nil
	case "tiered":
		if len(cfg.Tiers) == 0 {
			return catalogAction{}, fmt.Errorf("tiered action requires at least one tier")
		}
		tiers := make([]promotionTier, len(cfg.Tiers))
		prev := 0
		for i, tier := range cfg.Tiers {
			if tier.MinQty <= 0 {
				return catalogAction{}, fmt.Errorf("tier %d min_qty must be positive", i)
			}
			if tier.MinQty <= prev {
				return catalogAction{}, fmt.Errorf("tier min_qty values must be strictly increasing")
			}
			if tier.Percentage <= 0 || tier.Percentage > 100 {
				return catalogAction{}, fmt.Errorf("tier %d percentage must be 1-100", i)
			}
			tiers[i] = promotionTier{minQty: tier.MinQty, percentage: tier.Percentage}
			prev = tier.MinQty
		}
		return catalogAction{typ: cfg.Type, tiers: tiers}, nil
	case "buy_x_get_y":
		if cfg.BuyQty <= 0 {
			return catalogAction{}, fmt.Errorf("buy_qty must be positive")
		}
		if cfg.GetQty <= 0 {
			return catalogAction{}, fmt.Errorf("get_qty must be positive")
		}
		return catalogAction{typ: cfg.Type, buyQty: cfg.BuyQty, getQty: cfg.GetQty}, nil
	default:
		if reg != nil && reg.HasCatalogAction(cfg.Type) {
			return catalogAction{typ: cfg.Type, raw: append([]byte(nil), data...), usePlugin: true}, nil
		}
		return catalogAction{}, fmt.Errorf("unknown action type: %q", cfg.Type)
	}
}

// compute returns the promotion's discount for item. Core actions work on
// remaining (the line value left after earlier discounts); plugin actions get
// the item as before. The caller caps the result at remaining.
func (a catalogAction) compute(ctx context.Context, item *domain.PricingItem, remaining shared.Money, currency string, reg *promotion.EvaluatorRegistry) (shared.Money, error) {
	if a.usePlugin {
		return reg.EvalCatalogAction(ctx, a.typ, a.raw, item, currency)
	}
	switch a.typ {
	case "percentage":
		return percentOf(remaining, a.percentage)
	case "fixed":
		if a.currency != currency {
			// No currency (saved before PR-1914) or another currency: the
			// amount is in unknown units for this cart, so it does not apply.
			return shared.Zero(currency)
		}
		perItem, err := shared.NewMoney(a.amount, currency)
		if err != nil {
			return shared.Money{}, err
		}
		return perItem.MulChecked(int64(item.Quantity))
	case "tiered":
		pct := a.tierPercentage(item.Quantity)
		if pct == 0 {
			return shared.Zero(currency)
		}
		return percentOf(remaining, pct)
	case "buy_x_get_y":
		bundle := a.buyQty + a.getQty
		sets := item.Quantity / bundle
		if sets == 0 {
			return shared.Zero(currency)
		}
		freeItems := sets * a.getQty
		return item.UnitPrice.MulChecked(int64(freeItems))
	default:
		return shared.Money{}, fmt.Errorf("unsupported action: %q", a.typ)
	}
}

func (a catalogAction) tierPercentage(qty int) int {
	matched := 0
	for _, tier := range a.tiers {
		if qty >= tier.minQty {
			matched = tier.percentage
		}
	}
	return matched
}
