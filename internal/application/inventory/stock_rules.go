package inventory

import (
	"context"
	"fmt"
	"strings"

	domainconfig "github.com/akarso/shopanda/internal/domain/config"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/event"
)

// ConfigKeyBackorders is the shop setting for selling at zero stock.
const ConfigKeyBackorders = inventory.ConfigKeyBackorders

// ConfigKeyZeroStockDisplay is the shop setting for showing products with
// no stock (PR-1983).
const ConfigKeyZeroStockDisplay = inventory.ConfigKeyZeroStockDisplay

// ShopStockSettings are the shop-wide stock rules.
type ShopStockSettings struct {
	Backorders bool
	// ZeroStockDisplay is never empty once read (missing = out_of_stock).
	// On save, empty keeps the stored value.
	ZeroStockDisplay inventory.ZeroStockDisplay
	// BackInStock is the back-in-stock reminder switch (PR-1984), default off.
	BackInStock bool
	// TrackStock is the shop default for counting stock (PR-1982b),
	// default on.
	TrackStock bool
	// InStockFilter is how listings offer "In stock only" (PR-1983c).
	// Never empty once read (missing = show). On save, empty keeps the
	// stored value.
	InStockFilter inventory.InStockFilterMode
}

// ConfigKeyTrackStock is the shop default for counting stock (PR-1982b).
const ConfigKeyTrackStock = inventory.ConfigKeyTrackStock

// ConfigKeyBackInStock is the shop switch for back-in-stock reminders.
const ConfigKeyBackInStock = inventory.ConfigKeyBackInStock

// BackorderPolicyReader resolves the backorder rule of products. A nil
// reader means backorders are refused everywhere (the behaviour before
// PR-1982).
type BackorderPolicyReader interface {
	BackorderPolicy(ctx context.Context, productID string) (inventory.BackorderPolicy, error)
	BackorderPolicies(ctx context.Context, productIDs []string) (map[string]inventory.BackorderPolicy, error)
}

// StockRules reads shop stock settings from config and product rules from
// their repository, and resolves the product's effective rule.
type StockRules struct {
	config   domainconfig.Repository
	products inventory.ProductStockSettingsRepository

	// bus, set by WithBus, gets inventory.EventStockUpdated after a product
	// save so the page cache and the search index refresh that product.
	bus *event.Bus
	// afterShopSave, set by WithAfterShopSave, runs after the shop
	// settings are stored, and after a product's zero stock display
	// changes (the wiring purges cached pages).
	afterShopSave func(ctx context.Context)
}

// WithBus publishes inventory.EventStockUpdated (product id only) after a
// product's rules are saved.
func (s *StockRules) WithBus(bus *event.Bus) *StockRules {
	s.bus = bus
	return s
}

// WithAfterShopSave runs fn after the shop settings are stored.
func (s *StockRules) WithAfterShopSave(fn func(ctx context.Context)) *StockRules {
	s.afterShopSave = fn
	return s
}

var _ BackorderPolicyReader = (*StockRules)(nil)

// NewStockRules returns StockRules. Both repositories are required.
func NewStockRules(config domainconfig.Repository, products inventory.ProductStockSettingsRepository) *StockRules {
	if config == nil {
		panic("inventory.NewStockRules: nil config repository")
	}
	if products == nil {
		panic("inventory.NewStockRules: nil product stock settings repository")
	}
	return &StockRules{config: config, products: products}
}

// Shop returns the shop-wide stock settings.
func (s *StockRules) Shop(ctx context.Context) (ShopStockSettings, error) {
	raw, err := s.config.Get(ctx, ConfigKeyBackorders)
	if err != nil {
		return ShopStockSettings{}, fmt.Errorf("stock rules: read %s: %w", ConfigKeyBackorders, err)
	}
	mode, _ := raw.(string)
	rawDisplay, err := s.config.Get(ctx, ConfigKeyZeroStockDisplay)
	if err != nil {
		return ShopStockSettings{}, fmt.Errorf("stock rules: read %s: %w", ConfigKeyZeroStockDisplay, err)
	}
	display, _ := rawDisplay.(string)
	rawBIS, err := s.config.Get(ctx, ConfigKeyBackInStock)
	if err != nil {
		return ShopStockSettings{}, fmt.Errorf("stock rules: read %s: %w", ConfigKeyBackInStock, err)
	}
	rawTrack, err := s.config.Get(ctx, ConfigKeyTrackStock)
	if err != nil {
		return ShopStockSettings{}, fmt.Errorf("stock rules: read %s: %w", ConfigKeyTrackStock, err)
	}
	track, _ := rawTrack.(string)
	filter, err := s.InStockFilter(ctx)
	if err != nil {
		return ShopStockSettings{}, err
	}
	return ShopStockSettings{
		Backorders:       strings.TrimSpace(mode) == string(inventory.BackorderAllow),
		ZeroStockDisplay: inventory.ResolveZeroStockDisplay(inventory.ZeroStockDisplay(strings.TrimSpace(display)), ""),
		BackInStock:      configTrue(rawBIS),
		TrackStock:       strings.TrimSpace(track) != string(inventory.TrackStockOff),
		InStockFilter:    filter,
	}, nil
}

// InStockFilter returns how storefront listings offer the "In stock only"
// filter (PR-1983c).
func (s *StockRules) InStockFilter(ctx context.Context) (inventory.InStockFilterMode, error) {
	raw, err := s.config.Get(ctx, inventory.ConfigKeyInStockFilter)
	if err != nil {
		return "", fmt.Errorf("stock rules: read %s: %w", inventory.ConfigKeyInStockFilter, err)
	}
	stored, _ := raw.(string)
	return inventory.ResolveInStockFilter(strings.TrimSpace(stored)), nil
}

// configTrue reads a stored boolean (JSON true or the string "true").
func configTrue(v interface{}) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true")
	}
	return false
}

// SaveShop stores the shop-wide stock settings.
func (s *StockRules) SaveShop(ctx context.Context, shop ShopStockSettings) error {
	mode := inventory.BackorderRefuse
	if shop.Backorders {
		mode = inventory.BackorderAllow
	}
	track := inventory.TrackStockOff
	if shop.TrackStock {
		track = inventory.TrackStockOn
	}
	values := map[string]interface{}{
		ConfigKeyBackorders:  string(mode),
		ConfigKeyBackInStock: shop.BackInStock,
		ConfigKeyTrackStock:  string(track),
	}
	if shop.ZeroStockDisplay != inventory.ZeroStockInherit {
		if err := inventory.ValidateShopZeroStockDisplay(shop.ZeroStockDisplay); err != nil {
			return err
		}
		values[ConfigKeyZeroStockDisplay] = string(shop.ZeroStockDisplay)
	}
	if shop.InStockFilter != "" {
		if err := inventory.ValidateInStockFilter(shop.InStockFilter); err != nil {
			return err
		}
		values[inventory.ConfigKeyInStockFilter] = string(shop.InStockFilter)
	}
	if err := s.config.SetMany(ctx, values); err != nil {
		return err
	}
	if s.afterShopSave != nil {
		s.afterShopSave(ctx)
	}
	return nil
}

// Product returns the product's own stored rules.
func (s *StockRules) Product(ctx context.Context, productID string) (inventory.ProductStockSettings, error) {
	return s.products.GetProductStockSettings(ctx, productID)
}

// SaveProduct stores the product's own rules.
func (s *StockRules) SaveProduct(ctx context.Context, settings inventory.ProductStockSettings) error {
	before, err := s.products.GetProductStockSettings(ctx, settings.ProductID)
	if err != nil {
		return err
	}
	if err := s.products.SaveProductStockSettings(ctx, settings); err != nil {
		return err
	}
	// A product leaving "hide" must come back on listings that do not
	// carry its tag: purge them like a shop change (PR-1983). Turning
	// tracking on or off changes whether it is in stock (PR-1982b).
	changed := before.ZeroStockDisplay != settings.ZeroStockDisplay || before.TrackStock != settings.TrackStock
	if changed && s.afterShopSave != nil {
		s.afterShopSave(ctx)
	}
	if s.bus != nil {
		_ = s.bus.Publish(ctx, event.New(inventory.EventStockUpdated, "inventory.stock_rules", inventory.StockUpdatedData{
			ProductID: settings.ProductID,
		}))
	}
	return nil
}

// BackorderPolicy resolves one product's backorder rule.
func (s *StockRules) BackorderPolicy(ctx context.Context, productID string) (inventory.BackorderPolicy, error) {
	shop, err := s.Shop(ctx)
	if err != nil {
		return inventory.BackorderPolicy{}, err
	}
	own, err := s.products.GetProductStockSettings(ctx, productID)
	if err != nil {
		return inventory.BackorderPolicy{}, err
	}
	return resolvePolicy(shop, own), nil
}

// resolvePolicy is the product's backorder and tracking rule over the shop's.
func resolvePolicy(shop ShopStockSettings, own inventory.ProductStockSettings) inventory.BackorderPolicy {
	p := inventory.ResolveBackorderPolicy(shop.Backorders, own)
	p.Untracked = !inventory.ResolveTrackStock(shop.TrackStock, own)
	return p
}

// BackorderPolicies resolves the rule of many products in two reads.
func (s *StockRules) BackorderPolicies(ctx context.Context, productIDs []string) (map[string]inventory.BackorderPolicy, error) {
	out := make(map[string]inventory.BackorderPolicy, len(productIDs))
	if len(productIDs) == 0 {
		return out, nil
	}
	shop, err := s.Shop(ctx)
	if err != nil {
		return nil, err
	}
	own, err := s.products.ListProductStockSettings(ctx, productIDs)
	if err != nil {
		return nil, err
	}
	for _, pid := range productIDs {
		out[pid] = resolvePolicy(shop, own[pid])
	}
	return out, nil
}

// BackInStockOffered reports whether the product offers the back-in-stock
// reminder (PR-1984): shop switch on and the product did not turn it off.
func (s *StockRules) BackInStockOffered(ctx context.Context, productID string) (bool, error) {
	shop, err := s.Shop(ctx)
	if err != nil {
		return false, err
	}
	if !shop.BackInStock {
		return false, nil
	}
	own, err := s.products.GetProductStockSettings(ctx, productID)
	if err != nil {
		return false, err
	}
	return inventory.BackInStockOffered(shop.BackInStock, own), nil
}

// ZeroStockDisplays resolves how each product shows with no stock
// (PR-1983), in two reads.
func (s *StockRules) ZeroStockDisplays(ctx context.Context, productIDs []string) (map[string]inventory.ZeroStockDisplay, error) {
	out := make(map[string]inventory.ZeroStockDisplay, len(productIDs))
	if len(productIDs) == 0 {
		return out, nil
	}
	shop, err := s.Shop(ctx)
	if err != nil {
		return nil, err
	}
	own, err := s.products.ListProductStockSettings(ctx, productIDs)
	if err != nil {
		return nil, err
	}
	for _, pid := range productIDs {
		out[pid] = inventory.ResolveZeroStockDisplay(shop.ZeroStockDisplay, own[pid].ZeroStockDisplay)
	}
	return out, nil
}

// HidesAtZeroStock reports that the product's zero stock display is
// "hide", whatever its stock: a stock change can then move it on or off
// listings, so the page cache purges listings (PR-1983). Errors count as
// true (purge rather than serve a stale listing).
func (s *StockRules) HidesAtZeroStock(ctx context.Context, productID string) bool {
	m, err := s.ZeroStockDisplays(ctx, []string{productID})
	if err != nil {
		return true
	}
	return m[productID] == inventory.ZeroStockHide
}

// ResolveBackorderPolicy is the nil-safe lookup the sell paths use: a nil
// reader refuses backorders and tracks stock.
func ResolveBackorderPolicy(ctx context.Context, r BackorderPolicyReader, productID string) (inventory.BackorderPolicy, error) {
	if r == nil {
		return inventory.BackorderPolicy{}, nil
	}
	p, err := r.BackorderPolicy(ctx, productID)
	if err != nil {
		return inventory.BackorderPolicy{}, fmt.Errorf("product %s backorder rule: %w", productID, err)
	}
	return p, nil
}
