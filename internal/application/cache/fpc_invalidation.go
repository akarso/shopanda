package cache

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/cache"
	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/metrics"
)

// FPCInvalidationSubscriber deletes full-page cache entries by tag when
// catalog / price / stock / CMS entities change (PR-1046). Async on the
// bus so a product save is not blocked by purge latency.
//
// Tag names match what storefront writes via ProductTag / CategoryTag /
// PageTag. Content-block edits have no domain event today — operators
// use purge-by-URL (or clear by cms:/page: tag) until one exists.
type FPCInvalidationSubscriber struct {
	cache cache.Cache
	log   Logger
	obs   *FPCObserver
	// purgeListingsOnStockPrice clears fpc:listing on stock/price events
	// (needed when catalog.visibility.enforce is on so AutoBasis flips can
	// reappear). Off by default — stock churn on every order must not wipe
	// PLP caches while enforcement is disabled.
	purgeListingsOnStockPrice bool
	// zeroStockListing, when set, reports that a product is shown as
	// "hide" at zero stock (PR-1983): its stock change purges listings.
	zeroStockListing func(ctx context.Context, productID string) bool
	// bundleParents, when set, also purges parent kit PDP tags when a leaf
	// product/price/stock changes (PR-1080).
	bundleParents catalog.BundleParentLookup
	menus         cms.MenuRepository
}

// NewFPCInvalidationSubscriber creates an FPCInvalidationSubscriber.
func NewFPCInvalidationSubscriber(c cache.Cache, log Logger) *FPCInvalidationSubscriber {
	if c == nil {
		panic("cache.NewFPCInvalidationSubscriber: nil cache")
	}
	if log == nil {
		panic("cache.NewFPCInvalidationSubscriber: nil logger")
	}
	return &FPCInvalidationSubscriber{cache: c, log: log}
}

// WithObserver attaches FPC purge metrics (PR-1047).
func (s *FPCInvalidationSubscriber) WithObserver(obs *FPCObserver) *FPCInvalidationSubscriber {
	if s != nil {
		s.obs = obs
	}
	return s
}

// WithVisibilityListingPurge enables ListingTag() purge on stock/price
// events (PR-1057). Pass catalog.visibility.enforce.
func (s *FPCInvalidationSubscriber) WithVisibilityListingPurge(enabled bool) *FPCInvalidationSubscriber {
	if s != nil {
		s.purgeListingsOnStockPrice = enabled
	}
	return s
}

// WithZeroStockListingPurge purges fpc:listing on a stock change of a
// product for which hides returns true (zero stock display "hide",
// PR-1983), so it leaves or rejoins listings. Nil turns it off.
func (s *FPCInvalidationSubscriber) WithZeroStockListingPurge(hides func(ctx context.Context, productID string) bool) *FPCInvalidationSubscriber {
	if s != nil {
		s.zeroStockListing = hides
	}
	return s
}

// WithBundleParents enables FPC fan-out to parent bundles that include the
// changed leaf (PR-1080), so kit PDPs drop when a component's visibility
// inputs change. Nil clears the lookup. Returns s for chaining.
func (s *FPCInvalidationSubscriber) WithBundleParents(lookup catalog.BundleParentLookup) *FPCInvalidationSubscriber {
	if s != nil {
		s.bundleParents = lookup
	}
	return s
}

// WithMenus lets page events see whether the page is a footer link.
// Nil means those events do not purge the footer shell.
func (s *FPCInvalidationSubscriber) WithMenus(menus cms.MenuRepository) *FPCInvalidationSubscriber {
	if s != nil {
		s.menus = menus
	}
	return s
}

// Register wires async handlers on the given bus.
func (s *FPCInvalidationSubscriber) Register(bus *event.Bus) {
	if bus == nil {
		panic("FPCInvalidationSubscriber.Register: bus is nil")
	}
	bus.OnAsync(catalog.EventProductCreated, s.HandleProductCreated)
	bus.OnAsync(catalog.EventProductUpdated, s.HandleProductUpdated)
	bus.OnAsync(pricing.EventPriceUpserted, s.HandlePriceUpserted)
	bus.OnAsync(inventory.EventStockUpdated, s.HandleStockUpdated)
	bus.OnAsync(catalog.EventCategoryCreated, s.HandleCategoryCreated)
	bus.OnAsync(catalog.EventCategoryUpdated, s.HandleCategoryUpdated)
	bus.OnAsync(catalog.EventCategoryDeleted, s.HandleCategoryDeleted)
	bus.OnAsync(cms.EventPageCreated, s.HandlePageCreated)
	bus.OnAsync(cms.EventPageUpdated, s.HandlePageUpdated)
	bus.OnAsync(cms.EventPageDeleted, s.HandlePageDeleted)
}

func (s *FPCInvalidationSubscriber) HandleProductCreated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(catalog.ProductCreatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	// No cached page can carry product:{newID} yet — purge listing shells
	// so new products can appear once search/DB listing sources catch up.
	if err := s.deleteTag(ctx, ListingTag(), "tag", ListingTag()); err != nil {
		return err
	}
	return s.deleteTag(ctx, ProductTag(data.ProductID), "product_id", data.ProductID)
}

func (s *FPCInvalidationSubscriber) HandleProductUpdated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(catalog.ProductUpdatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	// Category assignment / status changes can move a product into a PLP
	// that does not yet tag this product ID — clear listing shells too.
	if err := s.deleteTag(ctx, ListingTag(), "tag", ListingTag()); err != nil {
		return err
	}
	return s.purgeProductWithBundleParents(ctx, data.ProductID)
}

func (s *FPCInvalidationSubscriber) HandlePriceUpserted(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(pricing.PriceUpsertedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if s.purgeListingsOnStockPrice {
		// Listing shells may omit a product that was unpriced / out of AutoBasis.
		if err := s.deleteTag(ctx, ListingTag(), "tag", ListingTag()); err != nil {
			return err
		}
	}
	return s.purgeProductWithBundleParents(ctx, data.ProductID)
}

func (s *FPCInvalidationSubscriber) HandleStockUpdated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(inventory.StockUpdatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if s.purgeListingsOnStockPrice || (s.zeroStockListing != nil && s.zeroStockListing(ctx, data.ProductID)) {
		if err := s.deleteTag(ctx, ListingTag(), "tag", ListingTag()); err != nil {
			return err
		}
	}
	return s.purgeProductWithBundleParents(ctx, data.ProductID)
}

// purgeProductWithBundleParents clears the product FPC tag for productID
// and every parent bundle that lists it as a component (PR-1080).
func (s *FPCInvalidationSubscriber) purgeProductWithBundleParents(ctx context.Context, productID string) error {
	err := s.deleteTag(ctx, ProductTag(productID), "product_id", productID)
	if s.bundleParents == nil || productID == "" {
		return err
	}
	parents, lookupErr := s.bundleParents.ListBundleIDsByComponentID(ctx, productID)
	if lookupErr != nil {
		s.log.Error("cache.fpc_invalidation.bundle_parents_lookup_failed", lookupErr, map[string]interface{}{
			"product_id": productID,
		})
		return err
	}
	for _, parentID := range parents {
		if parentID == "" || parentID == productID {
			continue
		}
		if parentErr := s.deleteTag(ctx, ProductTag(parentID), "product_id", parentID); parentErr != nil && err == nil {
			err = parentErr
		}
	}
	return err
}

func (s *FPCInvalidationSubscriber) HandleCategoryCreated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(catalog.CategoryCreatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if err := s.deleteTag(ctx, NavigationTag(), "tag", NavigationTag()); err != nil {
		return err
	}
	return s.deleteTag(ctx, CategoryTag(data.CategoryID), "category_id", data.CategoryID)
}

func (s *FPCInvalidationSubscriber) HandleCategoryUpdated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(catalog.CategoryUpdatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if err := s.deleteTag(ctx, NavigationTag(), "tag", NavigationTag()); err != nil {
		return err
	}
	return s.deleteTag(ctx, CategoryTag(data.CategoryID), "category_id", data.CategoryID)
}

func (s *FPCInvalidationSubscriber) HandleCategoryDeleted(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(catalog.CategoryDeletedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if err := s.deleteTag(ctx, NavigationTag(), "tag", NavigationTag()); err != nil {
		return err
	}
	return s.deleteTag(ctx, CategoryTag(data.CategoryID), "category_id", data.CategoryID)
}

// AfterProductsIndexed clears FPC entries once search has applied product
// changes (PR-1046 race: event-time purge can refill from a still-stale
// Meilisearch/index before the reindex job finishes). productIDs nil means
// a full-scan reindex — only the shared listing shell is purged.
func (s *FPCInvalidationSubscriber) AfterProductsIndexed(ctx context.Context, productIDs []string) error {
	if s == nil {
		return nil
	}
	if err := s.deleteTag(ctx, ListingTag(), "tag", ListingTag()); err != nil {
		return err
	}
	for _, id := range productIDs {
		if err := s.deleteTag(ctx, ProductTag(id), "product_id", id); err != nil {
			return err
		}
	}
	return nil
}

func (s *FPCInvalidationSubscriber) HandlePageCreated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(cms.PageCreatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if err := s.deleteTag(ctx, PageTag(data.PageID), "page_id", data.PageID); err != nil {
		return err
	}
	return s.purgeFooterChrome(ctx, data.PageID, false, false, true)
}

func (s *FPCInvalidationSubscriber) HandlePageUpdated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(cms.PageUpdatedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if err := s.deleteTag(ctx, PageTag(data.PageID), "page_id", data.PageID); err != nil {
		return err
	}
	return s.purgeFooterChrome(ctx, data.PageID, data.OldSlug != "", data.ActiveChanged, false)
}

func (s *FPCInvalidationSubscriber) HandlePageDeleted(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(cms.PageDeletedData)
	if !ok {
		return fmt.Errorf("cache.fpc_invalidation: unexpected event data type %T", evt.Data)
	}
	if err := s.deleteTag(ctx, PageTag(data.PageID), "page_id", data.PageID); err != nil {
		return err
	}
	return s.purgeFooterChrome(ctx, data.PageID, false, false, true)
}

// purgeFooterChrome clears fpc:footer when an active footer item of type
// page points at this page and every ancestor is active on an active menu.
// A hidden child, an inactive menu, a body-only edit, and a URL item stay
// off this tag: the rebuilt footer would omit the same link. Turning the
// menu on purges through the menu save. A menu lookup error purges the
// shell and returns the error.
func (s *FPCInvalidationSubscriber) purgeFooterChrome(ctx context.Context, pageID string, slugChanged, activeChanged, lifecycle bool) error {
	if !slugChanged && !activeChanged && !lifecycle {
		return nil
	}
	linked, err := s.footerLinksPage(ctx, pageID)
	if err != nil {
		if delErr := s.deleteTag(ctx, FooterMenuTag(), "tag", FooterMenuTag()); delErr != nil {
			return delErr
		}
		return err
	}
	if !linked {
		return nil
	}
	return s.deleteTag(ctx, FooterMenuTag(), "tag", FooterMenuTag())
}

func (s *FPCInvalidationSubscriber) footerLinksPage(ctx context.Context, pageID string) (bool, error) {
	if s == nil || s.menus == nil || strings.TrimSpace(pageID) == "" {
		return false, nil
	}
	data, err := s.menus.FindByCode(ctx, "footer")
	if err != nil || data == nil {
		return false, err
	}
	if data.Menu == nil || !data.Menu.IsActive() {
		return false, nil
	}
	byID := make(map[string]*cms.MenuItem, len(data.Items))
	for _, item := range data.Items {
		if item != nil && item.ID() != "" {
			byID[item.ID()] = item
		}
	}
	pageID = strings.TrimSpace(pageID)
	for _, item := range data.Items {
		if !footerItemShown(item, byID) || item.LinkType() != cms.LinkTypePage {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(item.LinkTarget()), pageID) {
			return true, nil
		}
	}
	return false, nil
}

// footerItemShown reports whether the renderer can place item in the tree.
// An item is omitted when it or any ancestor is inactive or missing.
func footerItemShown(item *cms.MenuItem, byID map[string]*cms.MenuItem) bool {
	if item == nil || !item.IsActive() {
		return false
	}
	seen := map[string]struct{}{item.ID(): {}}
	parentID := strings.TrimSpace(item.ParentID())
	for parentID != "" {
		if _, ok := seen[parentID]; ok {
			return false
		}
		seen[parentID] = struct{}{}
		parent := byID[parentID]
		if parent == nil || !parent.IsActive() {
			return false
		}
		parentID = strings.TrimSpace(parent.ParentID())
	}
	return true
}

func (s *FPCInvalidationSubscriber) deleteTag(ctx context.Context, tag, idKey, id string) error {
	tag = cache.NormalizeTag(tag)
	if tag == "" || id == "" {
		return nil
	}
	n, err := s.cache.DeleteByTag(ctx, tag)
	if err != nil {
		s.log.Error("cache.fpc_invalidation.error", err, map[string]interface{}{
			idKey: id,
			"tag": tag,
		})
		return fmt.Errorf("cache.fpc_invalidation: delete tag %q: %w", tag, err)
	}
	if n > 0 {
		s.obs.Purge(metrics.FPCPurgeTagInvalidation, n)
		s.log.Info("cache.fpc_invalidation.done", map[string]interface{}{
			idKey:     id,
			"tag":     tag,
			"deleted": n,
		})
	}
	return nil
}
