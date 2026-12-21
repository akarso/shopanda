package admin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// backInStockIDs checks a selection of sign-ups: 1..MaxBackInStockBatch
// ids, each a UUID (returned in canonical form) and listed once. Bad or
// repeated ids come back as rows; a bad size is a validation error.
func backInStockIDs(ids []string) ([]string, []inventory.BackInStockRowError, error) {
	if len(ids) == 0 {
		return nil, nil, apperror.Validation("select at least one sign-up")
	}
	if len(ids) > inventory.MaxBackInStockBatch {
		return nil, nil, apperror.Validation(fmt.Sprintf("select at most %d sign-ups at once", inventory.MaxBackInStockBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []inventory.BackInStockRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, inventory.BackInStockRowError{SignupID: raw, Message: "invalid sign-up id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, inventory.BackInStockRowError{SignupID: id, Message: "sign-up listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	return clean, refused, nil
}

// BackInStockSelection checks the ids of an "export selected": the same
// rules as a batch; any bad or repeated id is a validation error naming it.
func BackInStockSelection(ids []string) ([]string, error) {
	clean, refused, err := backInStockIDs(ids)
	if err != nil {
		return nil, err
	}
	if len(refused) > 0 {
		return nil, apperror.Validation(refused[0].SignupID + ": " + refused[0].Message)
	}
	return clean, nil
}

// BackInStockUnsubscribe unsubscribes many sign-ups in one all-or-nothing
// step (PR-1918c2).
type BackInStockUnsubscribe struct {
	writer inventory.BackInStockUnsubscriber
	now    func() time.Time
}

// NewBackInStockUnsubscribe creates the batch service.
func NewBackInStockUnsubscribe(writer inventory.BackInStockUnsubscriber) *BackInStockUnsubscribe {
	if writer == nil {
		panic("BackInStockUnsubscribe: writer must not be nil")
	}
	return &BackInStockUnsubscribe{writer: writer, now: time.Now}
}

// Apply checks the ids, then unsubscribes them and returns the canonical
// ids. An empty list or one over the cap is a validation error; a bad or
// repeated id refuses the batch with *inventory.BackInStockRefusedError
// naming each one, and nothing is written; so do the writer's refusals
// (unknown, not open).
func (u *BackInStockUnsubscribe) Apply(ctx context.Context, ids []string) ([]string, error) {
	clean, refused, err := backInStockIDs(ids)
	if err != nil {
		return nil, err
	}
	if len(refused) > 0 {
		return nil, &inventory.BackInStockRefusedError{Rows: refused}
	}
	if err := u.writer.UnsubscribeBackInStockBatch(ctx, clean, u.now().UTC()); err != nil {
		return nil, err
	}
	return clean, nil
}
