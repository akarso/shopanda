package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// PageBatchAction is a batch action on pages.
type PageBatchAction string

const (
	PagePublish   PageBatchAction = "publish"
	PageUnpublish PageBatchAction = "unpublish"
)

// PageBatch publishes or unpublishes many pages in one all-or-nothing step
// (PR-1918f).
type PageBatch struct {
	writer cms.ActiveWriter
}

// NewPageBatch creates the batch service.
func NewPageBatch(writer cms.ActiveWriter) *PageBatch {
	if writer == nil {
		panic("PageBatch: writer must not be nil")
	}
	return &PageBatch{writer: writer}
}

// Apply checks the request, then writes it. It returns the canonical ids and
// the pages that changed (the caller publishes their events). A bad action,
// an empty list or one over cms.MaxActiveBatch is a validation error; a bad
// or repeated id refuses the whole batch with *cms.BatchRefusedError naming
// each one, and nothing is written; so does the writer's refusal of unknown
// pages.
func (b *PageBatch) Apply(ctx context.Context, ids []string, action PageBatchAction) ([]string, []*cms.Page, error) {
	if action != PagePublish && action != PageUnpublish {
		return nil, nil, apperror.Validation("action must be publish or unpublish")
	}
	if len(ids) == 0 {
		return nil, nil, apperror.Validation("select at least one page")
	}
	if len(ids) > cms.MaxActiveBatch {
		return nil, nil, apperror.Validation(fmt.Sprintf("change at most %d pages at once", cms.MaxActiveBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []cms.BatchRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, cms.BatchRowError{PageID: raw, Message: "invalid page id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, cms.BatchRowError{PageID: id, Message: "page listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return nil, nil, &cms.BatchRefusedError{Rows: refused}
	}
	changed, err := b.writer.SetPagesActive(ctx, clean, action == PagePublish)
	if err != nil {
		return nil, nil, err
	}
	return clean, changed, nil
}
