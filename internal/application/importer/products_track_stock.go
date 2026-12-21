package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/inventory"
)

// StockSettingsStore reads and stores a product's own stock rules.
// *postgres.ProductStockSettingsRepo implements it.
type StockSettingsStore interface {
	GetProductStockSettings(ctx context.Context, productID string) (inventory.ProductStockSettings, error)
	SaveProductStockSettings(ctx context.Context, s inventory.ProductStockSettings) error
}

// WithStockSettings lets the track_stock column set whether new products
// count stock (PR-1982d).
func (imp *ProductImporter) WithStockSettings(store StockSettingsStore) *ProductImporter {
	imp.stockSettings = store
	return imp
}

// parseTrackStock reads the track_stock cell: empty follows the shop, "on"
// or "off" (any case) is the product's choice.
func (row *productImportRow) parseTrackStock(raw string) {
	mode := inventory.TrackStockMode(strings.ToLower(raw))
	if !mode.IsValid() {
		row.trackStockErr = fmt.Sprintf("invalid track_stock %q: use on, off or leave it empty to follow the shop setting", raw)
		return
	}
	row.trackStock = mode
}

// groupTrackStock is the slug group's choice: every row empty, or every row
// the same (an empty cell counts as following the shop when any is set).
func groupTrackStock(slug string, rows []productImportRow) (inventory.TrackStockMode, []string) {
	mode, conflict, seen := slugGroupConsensus(rows, func(r productImportRow) string { return string(r.trackStock) }, "")
	if !conflict {
		return inventory.TrackStockMode(mode), nil
	}
	shown := make([]string, len(seen))
	for i, v := range seen {
		shown[i] = v
		if v == "" {
			shown[i] = "(shop setting)"
		}
	}
	return "", []string{fmt.Sprintf("conflicting track_stock values for slug %q: %s (empty cells count as the shop setting when any track_stock is set)", slug, strings.Join(shown, ", "))}
}

// checkTrackStockStore refuses a set value when the import has no store.
func (imp *ProductImporter) checkTrackStockStore(mode inventory.TrackStockMode) []string {
	if mode == inventory.TrackStockInherit || imp.stockSettings != nil {
		return nil
	}
	return []string{"track_stock needs the product stock settings store (not available to this import)"}
}

// existingTrackStockMismatches refuses a different choice for an existing
// product: CSV creates products, it does not update them.
func (imp *ProductImporter) existingTrackStockMismatches(ctx context.Context, existing *catalog.Product, mode inventory.TrackStockMode) []string {
	if mode == inventory.TrackStockInherit {
		return nil
	}
	stored, err := imp.stockSettings.GetProductStockSettings(ctx, existing.ID)
	if err != nil {
		return []string{fmt.Sprintf("track_stock: load stored setting: %v", err)}
	}
	if stored.TrackStock == mode {
		return nil
	}
	shown := fmt.Sprintf("has track_stock %s", stored.TrackStock)
	if stored.TrackStock == inventory.TrackStockInherit {
		shown = "follows the shop setting"
	}
	return []string{fmt.Sprintf(
		"track_stock updates via CSV are not supported (product %q %s, CSV has %q); change it in the product's stock settings",
		existing.Slug, shown, mode,
	)}
}

// pendingTrackStock is the choice of a product created in this run.
type pendingTrackStock struct {
	slug  string
	lines []int
	mode  inventory.TrackStockMode
}

// saveTrackStock stores the choice of each created product, keeping any
// other stock rule already stored. A failure is a row error; the product
// stays and follows the shop.
func (imp *ProductImporter) saveTrackStock(ctx context.Context, pending []pendingTrackStock, created map[string]string, result *Result) {
	for _, pt := range pending {
		productID, ok := created[pt.slug]
		if !ok {
			continue
		}
		err := imp.storeTrackStock(ctx, productID, pt.mode)
		if err != nil {
			for _, line := range pt.lines {
				result.Errors = append(result.Errors, fmt.Sprintf("line %d: track_stock: save: %v", line, err))
			}
		}
	}
}

func (imp *ProductImporter) storeTrackStock(ctx context.Context, productID string, mode inventory.TrackStockMode) error {
	settings, err := imp.stockSettings.GetProductStockSettings(ctx, productID)
	if err != nil {
		return err
	}
	settings.TrackStock = mode
	return imp.stockSettings.SaveProductStockSettings(ctx, settings)
}
