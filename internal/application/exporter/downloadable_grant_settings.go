package exporter

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/akarso/shopanda/internal/domain/catalog"
	"github.com/akarso/shopanda/internal/domain/download"
)

// DownloadableGrantSettingsExporter writes per-product download grant
// overrides as CSV. Columns: product_slug, expiry_days, download_limit.
// An empty cell means that stored override is clear and the global default
// applies. Products with no override row are omitted. Assignment units are
// not exported.
type DownloadableGrantSettingsExporter struct {
	settings download.SettingsRepository
}

// NewDownloadableGrantSettingsExporter creates a grant-settings CSV exporter.
func NewDownloadableGrantSettingsExporter(settings download.SettingsRepository) *DownloadableGrantSettingsExporter {
	if settings == nil {
		panic("exporter: grant settings exporter: settings repository must not be nil")
	}
	return &DownloadableGrantSettingsExporter{settings: settings}
}

// Export reads downloadable grant-settings rows under operator scope.
// Draft and archived downloadable products stay included. A product that is
// no longer downloadable is not a row in this file. An empty slug returns an
// error before any CSV byte is written. The CLI treats that error as a failed
// hook, so runIOCommand deletes the temp file and does not rename it into place.
func (exp *DownloadableGrantSettingsExporter) Export(ctx context.Context, w io.Writer) (*CompositionResult, error) {
	if exp == nil || exp.settings == nil {
		return nil, fmt.Errorf("grant settings export: settings repository is required")
	}
	ctx = catalog.WithOperatorProductReadScope(ctx)
	rows, err := exp.settings.ListDownloadable(ctx)
	if err != nil {
		return nil, fmt.Errorf("grant settings export: list settings: %w", err)
	}
	for _, row := range rows {
		if strings.TrimSpace(row.Slug) == "" {
			return nil, fmt.Errorf("grant settings export: product %q has no slug", row.ProductID)
		}
	}
	writer := csv.NewWriter(w)
	if err := writer.Write([]string{"product_slug", "expiry_days", "download_limit"}); err != nil {
		return nil, fmt.Errorf("grant settings export: write header: %w", err)
	}
	result := &CompositionResult{}
	for _, row := range rows {
		if err := writer.Write([]string{row.Slug, grantIntCell(row.ExpiryDays), grantIntCell(row.DownloadLimit)}); err != nil {
			return nil, fmt.Errorf("grant settings export: write row: %w", err)
		}
		result.Rows++
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("grant settings export: flush csv: %w", err)
	}
	return result, nil
}

func grantIntCell(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}
