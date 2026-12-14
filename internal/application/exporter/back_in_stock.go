package exporter

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
)

const backInStockPageSize = 500

var backInStockCSVHeader = []string{
	"created_at", "status", "email", "customer_id", "product_id", "product_slug", "product_name",
	"confirmed_at", "notified_at", "unsubscribed_at", "consent_text",
}

// BackInStockExporter writes back-in-stock sign-ups to CSV (PR-2114), e.g.
// for a data access request filtered by address.
type BackInStockExporter struct {
	lister inventory.BackInStockLister
}

// NewBackInStockExporter creates a BackInStockExporter.
func NewBackInStockExporter(lister inventory.BackInStockLister) *BackInStockExporter {
	return &BackInStockExporter{lister: lister}
}

// Export writes every sign-up matching f (its Offset and Limit are ignored)
// and returns how many rows it wrote. Times are RFC 3339 in UTC.
func (exp *BackInStockExporter) Export(ctx context.Context, w io.Writer, f inventory.BackInStockListFilter) (int, error) {
	writer := csv.NewWriter(w)
	if err := writer.Write(backInStockCSVHeader); err != nil {
		return 0, fmt.Errorf("back-in-stock export: write header: %w", err)
	}
	count := 0
	for offset := 0; ; offset += backInStockPageSize {
		f.Offset, f.Limit = offset, backInStockPageSize
		rows, err := exp.lister.ListBackInStock(ctx, f)
		if err != nil {
			return count, fmt.Errorf("back-in-stock export: list: %w", err)
		}
		for _, r := range rows {
			if err := writer.Write(backInStockCSVRecord(r)); err != nil {
				return count, fmt.Errorf("back-in-stock export: write row: %w", err)
			}
			count++
		}
		if len(rows) < backInStockPageSize {
			break
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return count, fmt.Errorf("back-in-stock export: flush: %w", err)
	}
	return count, nil
}

func backInStockCSVRecord(r inventory.BackInStockListRow) []string {
	cells := []string{
		csvTime(&r.CreatedAt), string(r.Status), r.Email, r.CustomerID, r.ProductID, r.ProductSlug, r.ProductName,
		csvTime(r.ConfirmedAt), csvTime(r.NotifiedAt), csvTime(r.UnsubscribedAt), r.ConsentText,
	}
	for i := range cells {
		cells[i] = sanitizeCSVCell(cells[i])
	}
	return cells
}

func csvTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
