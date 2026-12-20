package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/review"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// ReviewModeration approves or rejects many reviews in one all-or-nothing
// step (PR-1918c).
type ReviewModeration struct {
	writer review.ModerationWriter
}

// NewReviewModeration creates the batch moderation service.
func NewReviewModeration(writer review.ModerationWriter) *ReviewModeration {
	if writer == nil {
		panic("ReviewModeration: writer must not be nil")
	}
	return &ReviewModeration{writer: writer}
}

// Apply checks the request, then writes it, and returns the canonical ids.
// A bad action, an empty list or one over review.MaxModerationBatch is a
// validation error; a bad or repeated id refuses the whole batch with
// *review.ModerationRefusedError naming each bad id, and nothing is
// written; so do the writer's refusals (unknown or not pending).
func (m *ReviewModeration) Apply(ctx context.Context, ids []string, action review.Moderation) ([]string, error) {
	if action != review.ModerationApprove && action != review.ModerationReject {
		return nil, apperror.Validation("action must be approve or reject")
	}
	if len(ids) == 0 {
		return nil, apperror.Validation("select at least one review")
	}
	if len(ids) > review.MaxModerationBatch {
		return nil, apperror.Validation(fmt.Sprintf("moderate at most %d reviews at once", review.MaxModerationBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []review.ModerationRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, review.ModerationRowError{ReviewID: raw, Message: "invalid review id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, review.ModerationRowError{ReviewID: id, Message: "review listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return nil, &review.ModerationRefusedError{Rows: refused}
	}
	if err := m.writer.ModerateReviews(ctx, clean, action); err != nil {
		return nil, err
	}
	return clean, nil
}
