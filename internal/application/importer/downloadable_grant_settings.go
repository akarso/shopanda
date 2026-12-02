package importer

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/download"
)

// GrantSettingsImportResult is one grant-settings CSV import.
// Applied is empty unless the transaction committed. An upsert error clears it
// before return, and the transaction rolls back.
type GrantSettingsImportResult struct {
	CompositionResult
	Applied []download.GrantSettings
}

// DownloadableGrantSettingsImporter writes per-product download grant
// overrides from CSV. Columns: product_slug, expiry_days, download_limit.
// An empty cell clears that stored override back to the global default.
// A row with both cells empty still stores a row, matching admin PUT.
// A product missing from the file is not deleted. A skipped row rolls the
// whole import back. Assignment units stay off CSV; they are order-tied.
type DownloadableGrantSettingsImporter struct {
	products catalog.ProductRepository
	settings download.SettingsRepository
	tx       grantImportTxStarter
}

type grantImportTxStarter interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

type grantSettingsTxBinder interface {
	WithTx(tx *sql.Tx) download.SettingsRepository
}

type grantProductTxBinder interface {
	WithTx(tx *sql.Tx) catalog.ProductRepository
}

type grantProductLocker interface {
	LockForUpdate(ctx context.Context, id string) (catalog.Type, error)
}

// NewDownloadableGrantSettingsImporter creates a grant-settings CSV importer.
func NewDownloadableGrantSettingsImporter(products catalog.ProductRepository, settings download.SettingsRepository) *DownloadableGrantSettingsImporter {
	if products == nil {
		panic("importer: grant settings importer: product repository must not be nil")
	}
	if settings == nil {
		panic("importer: grant settings importer: settings repository must not be nil")
	}
	return &DownloadableGrantSettingsImporter{products: products, settings: settings}
}

// WithTxStarter wraps the import in one transaction. A skipped row rolls it back.
func (imp *DownloadableGrantSettingsImporter) WithTxStarter(tx grantImportTxStarter) *DownloadableGrantSettingsImporter {
	if imp == nil {
		return nil
	}
	imp.tx = tx
	return imp
}

type plannedGrantSettings struct {
	line     int
	slug     string
	settings download.GrantSettings
}

// Import resolves downloadable product slugs and upserts each override.
// The file is parsed before a transaction opens. Inside the transaction each
// product row is locked and the type is read again. A skipped row leaves
// every stored override unchanged.
func (imp *DownloadableGrantSettingsImporter) Import(ctx context.Context, r io.Reader) (*GrantSettingsImportResult, error) {
	if imp == nil || imp.products == nil || imp.settings == nil {
		return nil, fmt.Errorf("grant settings import: product repository and settings repository are required")
	}
	if imp.tx == nil {
		return nil, fmt.Errorf("grant settings import: transaction starter is required")
	}
	ctx = catalog.WithOperatorProductReadScope(ctx)
	result, planned, err := imp.planGrantSettings(ctx, r)
	if err != nil || result.Skipped > 0 {
		return result, err
	}

	tx, err := imp.tx.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("grant settings import: begin tx: %w", err)
	}
	defer tx.Rollback()

	products, ok := imp.products.(grantProductTxBinder)
	if !ok {
		return nil, fmt.Errorf("grant settings import: product repository does not support transactions")
	}
	settingsBinder, ok := imp.settings.(grantSettingsTxBinder)
	if !ok {
		return nil, fmt.Errorf("grant settings import: settings repository does not support transactions")
	}
	boundProducts := products.WithTx(tx)
	locker, ok := boundProducts.(grantProductLocker)
	if !ok {
		return nil, fmt.Errorf("grant settings import: product repository does not support row locks")
	}
	boundSettings := settingsBinder.WithTx(tx)

	ids := make([]string, 0, len(planned))
	seenID := map[string]struct{}{}
	for _, row := range planned {
		if _, ok := seenID[row.settings.ProductID]; ok {
			continue
		}
		seenID[row.settings.ProductID] = struct{}{}
		ids = append(ids, row.settings.ProductID)
	}
	sort.Strings(ids)
	locked := map[string]catalog.Type{}
	for _, id := range ids {
		typ, err := locker.LockForUpdate(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("grant settings import: lock product %s: %w", id, err)
		}
		locked[id] = typ
	}
	for _, row := range planned {
		if locked[row.settings.ProductID] == catalog.TypeDownloadable {
			continue
		}
		result.Errors = append(result.Errors, fmt.Sprintf("line %d: product %q is not downloadable", row.line, row.slug))
		result.Skipped++
	}
	if result.Skipped > 0 {
		return result, nil
	}

	seen := map[string]bool{}
	for _, row := range planned {
		existing, err := boundSettings.FindByProductID(ctx, row.settings.ProductID)
		if err != nil {
			result.Applied = nil
			result.Added = 0
			result.Updated = 0
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %s", row.line, compositionErrText(err)))
			result.Skipped++
			return result, nil
		}
		existed := existing != nil || seen[row.settings.ProductID]
		if err := boundSettings.Upsert(ctx, &row.settings); err != nil {
			result.Applied = nil
			result.Added = 0
			result.Updated = 0
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %s", row.line, compositionErrText(err)))
			result.Skipped++
			return result, nil
		}
		seen[row.settings.ProductID] = true
		if existed {
			result.Updated++
		} else {
			result.Added++
		}
		result.Applied = append(result.Applied, row.settings)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("grant settings import: commit: %w", err)
	}
	return result, nil
}

func (imp *DownloadableGrantSettingsImporter) planGrantSettings(ctx context.Context, r io.Reader) (*GrantSettingsImportResult, []plannedGrantSettings, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	header, err := reader.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("grant settings import: read header: %w", err)
	}
	colIdx := compositionColIndex(header)
	for _, col := range []string{"product_slug", "expiry_days", "download_limit"} {
		if _, ok := colIdx[col]; !ok {
			return nil, nil, fmt.Errorf("grant settings import: missing required column %q", col)
		}
	}

	result := &GrantSettingsImportResult{}
	var planned []plannedGrantSettings
	cache := map[string]*catalog.Product{}
	lineNum := 1
	for {
		lineNum++
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %v", lineNum, err))
			result.Skipped++
			continue
		}
		row := RecordToRow(record, colIdx)
		productSlug := colValRow(row, "product_slug")
		if productSlug == "" {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: product_slug is required", lineNum))
			result.Skipped++
			continue
		}
		expiryDays, err := optionalGrantInt(colValRow(row, "expiry_days"), "expiry_days")
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %s", lineNum, err.Error()))
			result.Skipped++
			continue
		}
		downloadLimit, err := optionalGrantInt(colValRow(row, "download_limit"), "download_limit")
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %s", lineNum, err.Error()))
			result.Skipped++
			continue
		}
		product, err := cachedProductBySlug(ctx, imp.products, cache, productSlug)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: find product slug %q: %v", lineNum, productSlug, err))
			result.Skipped++
			continue
		}
		if product == nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: unknown product slug %q", lineNum, productSlug))
			result.Skipped++
			continue
		}
		if product.Type != catalog.TypeDownloadable {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: product %q is not downloadable", lineNum, productSlug))
			result.Skipped++
			continue
		}
		settings := download.GrantSettings{
			ProductID:     product.ID,
			ExpiryDays:    expiryDays,
			DownloadLimit: downloadLimit,
		}
		if err := settings.Validate(); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("line %d: %s", lineNum, err.Error()))
			result.Skipped++
			continue
		}
		planned = append(planned, plannedGrantSettings{line: lineNum, slug: productSlug, settings: settings})
	}
	return result, planned, nil
}

func optionalGrantInt(raw, name string) (*int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return nil, fmt.Errorf("%s must be an integer", name)
	}
	return &n, nil
}
