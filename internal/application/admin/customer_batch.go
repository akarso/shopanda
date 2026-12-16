package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/customer"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// CustomerBatch changes status and email verification on many customers in
// one all-or-nothing step (PR-1997b).
type CustomerBatch struct {
	writer customer.CustomerBatchWriter
}

// NewCustomerBatch creates the batch service.
func NewCustomerBatch(writer customer.CustomerBatchWriter) *CustomerBatch {
	if writer == nil {
		panic("CustomerBatch: writer must not be nil")
	}
	return &CustomerBatch{writer: writer}
}

// Apply checks the request, then writes it. Ids are normalized to canonical
// UUID form. No change, a bad status, an empty list or one over
// customer.MaxCustomerBatch is a validation error; a bad or repeated id
// refuses the whole batch with *customer.CustomerBatchRefusedError naming
// each bad id, and nothing is written; so do the writer's refusals (unknown
// customer, admin-role account).
func (b *CustomerBatch) Apply(ctx context.Context, ids []string, changes customer.CustomerBatchChanges) (customer.CustomerBatchResult, error) {
	var none customer.CustomerBatchResult
	if changes.Status == nil && changes.EmailVerified == nil {
		return none, apperror.Validation("choose at least one change")
	}
	if changes.Status != nil && !changes.Status.IsValid() {
		return none, apperror.Validation("status must be active or disabled")
	}
	if len(ids) == 0 {
		return none, apperror.Validation("select at least one customer")
	}
	if len(ids) > customer.MaxCustomerBatch {
		return none, apperror.Validation(fmt.Sprintf("change at most %d customers at once", customer.MaxCustomerBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []customer.CustomerBatchRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, customer.CustomerBatchRowError{CustomerID: raw, Message: "invalid customer id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, customer.CustomerBatchRowError{CustomerID: id, Message: "customer listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return none, &customer.CustomerBatchRefusedError{Rows: refused}
	}
	return b.writer.WriteCustomerBatch(ctx, clean, changes)
}
