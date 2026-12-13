package inventory

import (
	"errors"
	"fmt"
)

// ConfigKeyBackorders is the shop setting for selling at zero stock
// (PR-1982): "allow" or "refuse". Missing means refuse.
const ConfigKeyBackorders = "inventory.backorders"

// BackorderMode is a product's backorder choice (PR-1982). The empty value
// follows the shop setting.
type BackorderMode string

const (
	BackorderInherit BackorderMode = ""
	BackorderAllow   BackorderMode = "allow"
	BackorderRefuse  BackorderMode = "refuse"
)

// IsValid reports whether m is a known mode (empty = inherit is valid).
func (m BackorderMode) IsValid() bool {
	switch m {
	case BackorderInherit, BackorderAllow, BackorderRefuse:
		return true
	}
	return false
}

// MaxBackorderLimit bounds a per-product backorder limit.
const MaxBackorderLimit = 1_000_000

// UnlimitedBackorderFloor is the stock floor used when backorders are
// allowed without a limit. It keeps SQL arithmetic far from INT overflow.
const UnlimitedBackorderFloor = -1_000_000_000

// ProductStockSettings are a product's own stock rules. The zero value
// (inherit, no limit) means the product follows the shop.
type ProductStockSettings struct {
	ProductID  string
	Backorders BackorderMode
	// BackorderLimit is the most units the stock may go below zero.
	// Nil means no limit. It applies only while backorders are allowed.
	BackorderLimit *int
	// ZeroStockDisplay is how the product shows with no stock (PR-1983);
	// empty follows the shop.
	ZeroStockDisplay ZeroStockDisplay
	// BackInStock is "" (follow the shop) or "off" (PR-1984).
	BackInStock BackInStockMode
}

// Validate checks the mode and the limit range.
func (s ProductStockSettings) Validate() error {
	if s.ProductID == "" {
		return errors.New("stock settings: product id must not be empty")
	}
	if !s.Backorders.IsValid() {
		return fmt.Errorf("stock settings: invalid backorders %q", s.Backorders)
	}
	if !s.BackInStock.IsValid() {
		return fmt.Errorf("stock settings: invalid back in stock %q", s.BackInStock)
	}
	if !s.ZeroStockDisplay.IsValid() {
		return fmt.Errorf("stock settings: invalid zero stock display %q", s.ZeroStockDisplay)
	}
	if s.BackorderLimit != nil && (*s.BackorderLimit < 0 || *s.BackorderLimit > MaxBackorderLimit) {
		return fmt.Errorf("stock settings: backorder limit must be between 0 and %d", MaxBackorderLimit)
	}
	return nil
}

// BackorderPolicy is the resolved backorder rule for one product.
type BackorderPolicy struct {
	Allowed bool
	// Limit is the most units stock may go below zero; nil = no limit.
	Limit *int
}

// ResolveBackorderPolicy applies the product choice over the shop choice.
func ResolveBackorderPolicy(shopAllows bool, p ProductStockSettings) BackorderPolicy {
	allowed := shopAllows
	switch p.Backorders {
	case BackorderAllow:
		allowed = true
	case BackorderRefuse:
		allowed = false
	}
	if !allowed {
		return BackorderPolicy{}
	}
	return BackorderPolicy{Allowed: true, Limit: p.BackorderLimit}
}

// Floor is the lowest stock.quantity a sale may leave: 0 without
// backorders, -Limit with a limit, UnlimitedBackorderFloor without one.
func (p BackorderPolicy) Floor() int {
	if !p.Allowed {
		return 0
	}
	if p.Limit == nil {
		return UnlimitedBackorderFloor
	}
	return -*p.Limit
}

// Sellable is how many units can be sold from quantity (stock.quantity,
// which may be negative when units are owed). Never below 0.
func (p BackorderPolicy) Sellable(quantity int) int {
	n := quantity - p.Floor()
	if n < 0 {
		return 0
	}
	return n
}

// OnBackorder reports that quantity has no units on hand but the policy
// still sells at least one.
func (p BackorderPolicy) OnBackorder(quantity int) bool {
	return quantity <= 0 && p.Sellable(quantity) > 0
}
