package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// PromotionBatchAction is a batch action on promotions.
type PromotionBatchAction string

const (
	PromotionActivate   PromotionBatchAction = "activate"
	PromotionDeactivate PromotionBatchAction = "deactivate"
)

// PromotionBatch activates or deactivates many promotions in one
// all-or-nothing step (PR-1918e).
type PromotionBatch struct {
	writer promotion.ActiveWriter
}

// NewPromotionBatch creates the batch service.
func NewPromotionBatch(writer promotion.ActiveWriter) *PromotionBatch {
	if writer == nil {
		panic("PromotionBatch: writer must not be nil")
	}
	return &PromotionBatch{writer: writer}
}

// Apply checks the request, then writes it, and returns the canonical ids.
// A bad action, an empty list or one over promotion.MaxActiveBatch is a
// validation error; a bad or repeated id refuses the whole batch with
// *promotion.BatchRefusedError naming each one, and nothing is written; so
// does the writer's refusal of unknown promotions.
func (b *PromotionBatch) Apply(ctx context.Context, ids []string, action PromotionBatchAction) ([]string, error) {
	if action != PromotionActivate && action != PromotionDeactivate {
		return nil, apperror.Validation("action must be activate or deactivate")
	}
	if len(ids) == 0 {
		return nil, apperror.Validation("select at least one promotion")
	}
	if len(ids) > promotion.MaxActiveBatch {
		return nil, apperror.Validation(fmt.Sprintf("change at most %d promotions at once", promotion.MaxActiveBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []promotion.BatchRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, promotion.BatchRowError{PromotionID: raw, Message: "invalid promotion id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, promotion.BatchRowError{PromotionID: id, Message: "promotion listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return nil, &promotion.BatchRefusedError{Rows: refused}
	}
	if err := b.writer.SetPromotionsActive(ctx, clean, action == PromotionActivate); err != nil {
		return nil, err
	}
	return clean, nil
}
