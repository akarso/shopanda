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

// CartPromotionStep applies cart-level promotions as context-wide discount
// adjustments after catalog line discounts are computed.
//
// Promotions run in priority order. min_cart_total is checked against the
// cart value after line discounts. Each promotion is computed on the cart
// value left after line discounts and earlier cart-level discounts, and
// capped at it. Fixed amounts and min_cart_total apply only when their
// currency matches the cart currency.
//
// Rules-tree conditions (PR-1981) are evaluated on the same cart value. With
// an action apply_to tree, the discount is computed on the matching lines'
// value after line discounts, capped at the cart value left, and the
// adjustment's Lines name those lines so the discount split (and the VAT
// base) keeps it on them.
type CartPromotionStep struct {
	promotions promotion.PromotionRepository
	coupons    promotion.CouponRepository
	evaluators *promotion.EvaluatorRegistry
	facts      promotion.CatalogLoader
	zone       TimeZoneFunc
}

// NewCartPromotionStep returns a new CartPromotionStep.
func NewCartPromotionStep(
	promotions promotion.PromotionRepository,
	coupons promotion.CouponRepository,
	evaluators *promotion.EvaluatorRegistry,
) *CartPromotionStep {
	if evaluators == nil {
		evaluators = promotion.NewEvaluatorRegistry()
	}
	return &CartPromotionStep{
		promotions: promotions,
		coupons:    coupons,
		evaluators: evaluators,
	}
}

// WithCatalogFacts sets the loader for product facts used by rules-tree
// conditions (SKU, category, attribute). Without it such conditions fail.
func (s *CartPromotionStep) WithCatalogFacts(loader promotion.CatalogLoader) *CartPromotionStep {
	s.facts = loader
	return s
}

// WithTimeZone sets the time zone of date, weekday and time of day
// conditions, per the cart's store. Without it they use UTC.
func (s *CartPromotionStep) WithTimeZone(zone TimeZoneFunc) *CartPromotionStep {
	s.zone = zone
	return s
}

func (s *CartPromotionStep) Name() string { return "cart_promotions" }

func (s *CartPromotionStep) Apply(ctx context.Context, pctx *domain.PricingContext) error {
	promos, err := s.promotions.ListActive(ctx, promotion.TypeCart)
	if err != nil {
		return fmt.Errorf("cart promotions: list: %w", err)
	}
	if len(promos) == 0 {
		return nil
	}

	// afterLines is the cart value after line (catalog) discounts. It is the
	// base for min_cart_total eligibility, so a threshold does not depend on
	// the order of cart promotions.
	afterLines := shared.MustZero(pctx.Currency)
	for _, item := range pctx.Items {
		net, err := lineRemaining(item)
		if err != nil {
			return fmt.Errorf("cart promotions: item net total: %w", err)
		}
		afterLines, err = afterLines.Add(net)
		if err != nil {
			return fmt.Errorf("cart promotions: subtotal: %w", err)
		}
	}

	now := time.Now()
	couponCode, _ := pctx.Meta["coupon_code"].(string)
	loc, err := s.zone.location(ctx, pctx)
	if err != nil {
		return fmt.Errorf("cart promotions: %w", err)
	}
	rc := newRuleContext(ctx, pctx, afterLines, s.facts, loc)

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
				return fmt.Errorf("cart promotions: coupon lookup: %w", err)
			}
			if coupon == nil || coupon.PromotionID != p.ID || !coupon.CanRedeem() {
				continue
			}
		}

		conditions, filter, err := s.compileRules(p, afterLines)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: conditions: %w", p.Name, err)
		}
		ok, err := conditions.Eval(ctx, rc)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: condition: %w", p.Name, err)
		}
		if !ok {
			continue
		}

		act, err := decodeCartAction(p.Actions, s.evaluators)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: actions: %w", p.Name, err)
		}
		remaining, err := cartRemaining(afterLines, pctx.Adjustments)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: remaining: %w", p.Name, err)
		}
		var lines []int
		if filter != nil {
			remaining, lines, err = s.matchingRemaining(ctx, rc, filter, pctx, remaining)
			if err != nil {
				return fmt.Errorf("cart promotions: %q: apply_to: %w", p.Name, err)
			}
		}
		if remaining.IsZero() {
			continue
		}
		discount, err := act.compute(ctx, remaining, s.evaluators)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: compute: %w", p.Name, err)
		}
		discount, err = capDiscount(discount, remaining)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: cap: %w", p.Name, err)
		}
		if discount.IsZero() {
			continue
		}

		adj, err := domain.NewAdjustment(domain.AdjustmentDiscount, "promo."+p.ID, discount)
		if err != nil {
			return fmt.Errorf("cart promotions: %q: adjustment: %w", p.Name, err)
		}
		adj.Description = p.Name
		adj.Lines = lines
		pctx.Adjustments = append(pctx.Adjustments, adj)
	}
	return nil
}

// compileRules returns the cart conditions and the optional apply_to line
// filter. A pre-tree condition (min_cart_total or plugin type) is checked
// against afterLines, as before.
func (s *CartPromotionStep) compileRules(p promotion.Promotion, afterLines shared.Money) (conditions, filter *promotion.Node, err error) {
	if promotion.IsConditionTree(p.Conditions) {
		conditions, err = promotion.ParseConditions(p.Conditions, s.evaluators)
		if err != nil {
			return nil, nil, err
		}
	} else {
		cond, err := decodeCartCondition(p.Conditions, s.evaluators)
		if err != nil {
			return nil, nil, err
		}
		reg := s.evaluators
		conditions = promotion.NewFuncNode(false, func(ctx context.Context, _ *promotion.RuleContext, _ *promotion.RuleLine) (bool, error) {
			return cond.matches(ctx, afterLines, reg)
		})
	}
	filter, err = promotion.ParseActionFilter(p.Actions, s.evaluators)
	if err != nil {
		return nil, nil, err
	}
	return conditions, filter, nil
}

// matchingRemaining returns the value after line discounts of the lines
// matching filter, capped at remaining, and those lines' indexes (never
// nil, so the discount split keeps the discount on them).
func (s *CartPromotionStep) matchingRemaining(ctx context.Context, rc *promotion.RuleContext, filter *promotion.Node, pctx *domain.PricingContext, remaining shared.Money) (shared.Money, []int, error) {
	matched := shared.MustZero(pctx.Currency)
	lines := []int{}
	for i := range pctx.Items {
		ok, err := filter.EvalLine(ctx, rc, &rc.Lines[i])
		if err != nil {
			return shared.Money{}, nil, err
		}
		if !ok {
			continue
		}
		lines = append(lines, i)
		net, err := lineRemaining(pctx.Items[i])
		if err != nil {
			return shared.Money{}, nil, err
		}
		if matched, err = matched.Add(net); err != nil {
			return shared.Money{}, nil, err
		}
	}
	if matched.Amount() > remaining.Amount() {
		return remaining, lines, nil
	}
	return matched, lines, nil
}

type cartCondition struct {
	typ       string
	value     int
	currency  string
	raw       []byte
	usePlugin bool
}

func decodeCartCondition(data []byte, reg *promotion.EvaluatorRegistry) (cartCondition, error) {
	if len(data) == 0 || string(data) == "null" {
		return cartCondition{}, fmt.Errorf("condition config is required")
	}
	var cfg conditionConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cartCondition{}, fmt.Errorf("decode: %w", err)
	}
	switch cfg.Type {
	case "min_cart_total":
		if cfg.Value <= 0 {
			return cartCondition{}, fmt.Errorf("min_cart_total value must be positive")
		}
		return cartCondition{typ: cfg.Type, value: cfg.Value, currency: cfg.Currency}, nil
	default:
		if reg != nil && reg.HasCartCondition(cfg.Type) {
			return cartCondition{typ: cfg.Type, raw: append([]byte(nil), data...), usePlugin: true}, nil
		}
		return cartCondition{}, fmt.Errorf("unknown cart condition type: %q", cfg.Type)
	}
}

func (c cartCondition) matches(ctx context.Context, subtotal shared.Money, reg *promotion.EvaluatorRegistry) (bool, error) {
	if c.usePlugin {
		return reg.EvalCartCondition(ctx, c.typ, c.raw, subtotal)
	}
	switch c.typ {
	case "min_cart_total":
		if c.currency != subtotal.Currency() {
			// No currency (saved before PR-1914) or another currency: the
			// threshold is in unknown units for this cart, so it never matches.
			return false, nil
		}
		return subtotal.Amount() >= int64(c.value), nil
	default:
		return false, nil
	}
}

type cartAction struct {
	typ        string
	percentage int
	amount     int64
	currency   string
	raw        []byte
	usePlugin  bool
}

func decodeCartAction(data []byte, reg *promotion.EvaluatorRegistry) (cartAction, error) {
	if len(data) == 0 || string(data) == "null" {
		return cartAction{}, fmt.Errorf("action config is required")
	}
	var cfg actionConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cartAction{}, fmt.Errorf("decode: %w", err)
	}
	switch cfg.Type {
	case "percentage":
		if cfg.Percentage <= 0 || cfg.Percentage > 100 {
			return cartAction{}, fmt.Errorf("percentage must be 1-100, got %d", cfg.Percentage)
		}
		return cartAction{typ: cfg.Type, percentage: cfg.Percentage}, nil
	case "fixed":
		if cfg.Amount <= 0 {
			return cartAction{}, fmt.Errorf("fixed amount must be positive")
		}
		return cartAction{typ: cfg.Type, amount: cfg.Amount, currency: cfg.Currency}, nil
	default:
		if reg != nil && reg.HasCartAction(cfg.Type) {
			return cartAction{typ: cfg.Type, raw: append([]byte(nil), data...), usePlugin: true}, nil
		}
		return cartAction{}, fmt.Errorf("unknown cart action type: %q", cfg.Type)
	}
}

// compute returns the promotion's discount on remaining (the cart value left
// after line discounts and earlier cart-level discounts). Plugin actions get
// remaining as their subtotal. The caller caps the result at remaining.
func (a cartAction) compute(ctx context.Context, remaining shared.Money, reg *promotion.EvaluatorRegistry) (shared.Money, error) {
	currency := remaining.Currency()
	if a.usePlugin {
		return reg.EvalCartAction(ctx, a.typ, a.raw, remaining, currency)
	}
	switch a.typ {
	case "percentage":
		return percentOf(remaining, a.percentage)
	case "fixed":
		if a.currency != currency {
			// No currency (saved before PR-1914) or another currency.
			return shared.Zero(currency)
		}
		return shared.NewMoney(a.amount, currency)
	default:
		return shared.Money{}, fmt.Errorf("unsupported cart action: %q", a.typ)
	}
}

// lineRemaining returns the line total minus its discount adjustments so
// far, never below zero.
func lineRemaining(item domain.PricingItem) (shared.Money, error) {
	net := item.Total
	for _, adj := range item.Adjustments {
		if adj.Type == domain.AdjustmentDiscount {
			reduced, err := net.Sub(adj.Amount)
			if err != nil {
				return shared.Money{}, err
			}
			net = reduced
		}
	}
	if net.IsNegative() {
		return shared.Zero(net.Currency())
	}
	return net, nil
}

// cartRemaining returns the cart value after line discounts minus the
// cart-level discounts already recorded, never below zero.
func cartRemaining(afterLines shared.Money, adjustments []domain.Adjustment) (shared.Money, error) {
	rem := afterLines
	for _, adj := range adjustments {
		if adj.Type != domain.AdjustmentDiscount {
			continue
		}
		reduced, err := rem.Sub(adj.Amount)
		if err != nil {
			return shared.Money{}, err
		}
		rem = reduced
	}
	if rem.IsNegative() {
		return shared.Zero(rem.Currency())
	}
	return rem, nil
}

// capDiscount limits discount to limit and refuses a negative or
// wrong-currency discount.
func capDiscount(discount, limit shared.Money) (shared.Money, error) {
	if discount.Currency() != limit.Currency() {
		return shared.Money{}, fmt.Errorf("discount currency %s, want %s", discount.Currency(), limit.Currency())
	}
	if discount.IsNegative() {
		return shared.Money{}, fmt.Errorf("negative discount %d", discount.Amount())
	}
	if discount.Amount() > limit.Amount() {
		return limit, nil
	}
	return discount, nil
}

// percentOf returns pct percent of m, rounded down.
func percentOf(m shared.Money, pct int) (shared.Money, error) {
	return shared.NewMoney(m.Amount()*int64(pct)/100, m.Currency())
}
