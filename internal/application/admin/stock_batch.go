package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// StockBatch saves the Inventory grid's changed rows in one all-or-nothing
// step (PR-1972c).
type StockBatch struct {
	writer inventory.StockBatchWriter
}

// NewStockBatch creates the batch service.
func NewStockBatch(writer inventory.StockBatchWriter) *StockBatch {
	if writer == nil {
		panic("StockBatch: writer must not be nil")
	}
	return &StockBatch{writer: writer}
}

// Apply checks every row, then writes them all. Variant ids are normalized
// to canonical UUID form. A bad id, a repeated variant or a negative on-hand
// number refuses the whole batch with *inventory.StockBatchRefusedError
// naming each bad row, and nothing is written; so do the writer's own
// refusals (unknown variant, dynamic-stock bundle, stock changed since the
// page loaded). An empty batch or one over inventory.MaxStockBatchRows is a
// validation error.
func (b *StockBatch) Apply(ctx context.Context, rows []inventory.StockBatchRow) ([]inventory.StockBatchWritten, error) {
	if len(rows) == 0 {
		return nil, apperror.Validation("change at least one stock quantity")
	}
	if len(rows) > inventory.MaxStockBatchRows {
		return nil, apperror.Validation(fmt.Sprintf("save at most %d stock changes at once", inventory.MaxStockBatchRows))
	}
	clean := make([]inventory.StockBatchRow, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	var refused []inventory.StockBatchRowError
	for _, row := range rows {
		raw := strings.TrimSpace(row.VariantID)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, inventory.StockBatchRowError{VariantID: raw, Message: "invalid variant id"})
			continue
		}
		vid := parsed.String()
		if _, dup := seen[vid]; dup {
			refused = append(refused, inventory.StockBatchRowError{VariantID: vid, Message: "variant listed twice"})
			continue
		}
		seen[vid] = struct{}{}
		if row.OnHand < 0 {
			refused = append(refused, inventory.StockBatchRowError{VariantID: vid, Message: "on hand must be 0 or more"})
			continue
		}
		clean = append(clean, inventory.StockBatchRow{VariantID: vid, OnHand: row.OnHand, ExpectedOnHand: row.ExpectedOnHand})
	}
	if len(refused) > 0 {
		return nil, &inventory.StockBatchRefusedError{Rows: refused}
	}
	return b.writer.WriteStockBatch(ctx, clean)
}
