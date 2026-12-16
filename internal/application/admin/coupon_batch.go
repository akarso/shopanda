package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/promotion"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// CouponBatchAction is a batch action on coupons.
type CouponBatchAction string

const (
	CouponActivate   CouponBatchAction = "activate"
	CouponDeactivate CouponBatchAction = "deactivate"
	CouponDelete     CouponBatchAction = "delete"
)

// CouponBatch activates, deactivates or deletes many coupons in one
// all-or-nothing step (PR-1918e2).
type CouponBatch struct {
	writer promotion.CouponBatchWriter
}

// NewCouponBatch creates the batch service.
func NewCouponBatch(writer promotion.CouponBatchWriter) *CouponBatch {
	if writer == nil {
		panic("CouponBatch: writer must not be nil")
	}
	return &CouponBatch{writer: writer}
}

// Apply checks the request, then writes it, and returns the canonical ids
// and the coupons' codes in the same order. A bad action, an empty list or
// one over promotion.MaxCouponBatch is a validation error; a bad or
// repeated id refuses the whole batch with *promotion.CouponBatchRefusedError
// naming each one, and nothing is written; so does the writer's refusal of
// unknown coupons.
func (b *CouponBatch) Apply(ctx context.Context, ids []string, action CouponBatchAction) ([]string, []string, error) {
	if action != CouponActivate && action != CouponDeactivate && action != CouponDelete {
		return nil, nil, apperror.Validation("action must be activate, deactivate or delete")
	}
	if len(ids) == 0 {
		return nil, nil, apperror.Validation("select at least one coupon")
	}
	if len(ids) > promotion.MaxCouponBatch {
		return nil, nil, apperror.Validation(fmt.Sprintf("change at most %d coupons at once", promotion.MaxCouponBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []promotion.CouponBatchRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, promotion.CouponBatchRowError{CouponID: raw, Message: "invalid coupon id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, promotion.CouponBatchRowError{CouponID: id, Message: "coupon listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return nil, nil, &promotion.CouponBatchRefusedError{Rows: refused}
	}
	var codes []string
	var err error
	if action == CouponDelete {
		codes, err = b.writer.DeleteCoupons(ctx, clean)
	} else {
		codes, err = b.writer.SetCouponsActive(ctx, clean, action == CouponActivate)
	}
	if err != nil {
		return nil, nil, err
	}
	return clean, codes, nil
}
