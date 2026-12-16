package jobs

import (
	"context"
	"fmt"
	"strings"

	domainjobs "github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// ListTypes returns the job types in the queue, in order, for the grid's
// Type select (at most domainjobs.MaxJobTypesListed).
func (s *Service) ListTypes(ctx context.Context) ([]string, error) {
	if s.grid == nil {
		return nil, apperror.Internal("jobs: grid is not configured")
	}
	return s.grid.ListTypes(ctx, domainjobs.MaxJobTypesListed)
}

// RetryMany retries many failed jobs in one all-or-nothing step
// (PR-1918g). An empty list or one over domainjobs.MaxRetryBatch is a
// validation error; a bad or repeated id, a missing job or one that is not
// failed refuses the whole batch with *domainjobs.BatchRefusedError naming
// each one, and nothing changes. It returns the canonical ids.
func (s *Service) RetryMany(ctx context.Context, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, apperror.Validation("select at least one job")
	}
	if len(ids) > domainjobs.MaxRetryBatch {
		return nil, apperror.Validation(fmt.Sprintf("retry at most %d jobs at once", domainjobs.MaxRetryBatch))
	}
	if s.grid == nil {
		return nil, apperror.Internal("jobs: grid is not configured")
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []domainjobs.BatchRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, domainjobs.BatchRowError{JobID: raw, Message: "invalid job id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, domainjobs.BatchRowError{JobID: id, Message: "job listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return nil, &domainjobs.BatchRefusedError{Rows: refused}
	}
	if err := s.grid.RetryMany(ctx, clean); err != nil {
		return nil, err
	}
	return clean, nil
}
