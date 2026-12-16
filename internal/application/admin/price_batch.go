package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/pricing"
	"github.com/akarso/shopanda/internal/domain/shared"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// PriceBatch saves the Bulk Prices grid's changed rows in one all-or-nothing
// step (PR-1972b).
type PriceBatch struct {
	writer pricing.PriceBatchWriter
}

// NewPriceBatch creates the batch service.
func NewPriceBatch(writer pricing.PriceBatchWriter) *PriceBatch {
	if writer == nil {
		panic("PriceBatch: writer must not be nil")
	}
	return &PriceBatch{writer: writer}
}

// Apply checks every row, then writes them all for the store and currency.
// Variant ids are normalized to canonical UUID form. A bad id, a repeated
// variant or a negative amount refuses the whole batch with
// *pricing.PriceBatchRefusedError naming each bad row, and nothing is
// written; so do the writer's own refusals (unknown variant, grouped
// product, dynamic-priced bundle). An empty batch, one over
// pricing.MaxPriceBatchRows, or an invalid currency is a validation error.
func (b *PriceBatch) Apply(ctx context.Context, storeID, currency string, rows []pricing.PriceBatchRow) ([]pricing.WrittenPrice, error) {
	if !shared.IsValidCurrency(currency) {
		return nil, apperror.Validation(fmt.Sprintf("invalid currency %q", currency))
	}
	if len(rows) == 0 {
		return nil, apperror.Validation("change at least one price")
	}
	if len(rows) > pricing.MaxPriceBatchRows {
		return nil, apperror.Validation(fmt.Sprintf("save at most %d prices at once", pricing.MaxPriceBatchRows))
	}
	clean := make([]pricing.PriceBatchRow, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	var refused []pricing.PriceBatchRowError
	for _, row := range rows {
		raw := strings.TrimSpace(row.VariantID)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, pricing.PriceBatchRowError{VariantID: raw, Message: "invalid variant id"})
			continue
		}
		vid := parsed.String()
		if _, dup := seen[vid]; dup {
			refused = append(refused, pricing.PriceBatchRowError{VariantID: vid, Message: "variant listed twice"})
			continue
		}
		seen[vid] = struct{}{}
		if row.Amount < 0 {
			refused = append(refused, pricing.PriceBatchRowError{VariantID: vid, Message: "price must be 0 or more"})
			continue
		}
		clean = append(clean, pricing.PriceBatchRow{VariantID: vid, Amount: row.Amount})
	}
	if len(refused) > 0 {
		return nil, &pricing.PriceBatchRefusedError{Rows: refused}
	}
	return b.writer.WritePriceBatch(ctx, storeID, currency, clean)
}
