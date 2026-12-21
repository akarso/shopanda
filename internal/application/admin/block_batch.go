package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/cms"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/google/uuid"
)

// BlockBatchAction is a batch action on content blocks.
type BlockBatchAction string

const (
	BlockActivate   BlockBatchAction = "activate"
	BlockDeactivate BlockBatchAction = "deactivate"
)

// BlockBatch activates or deactivates many content blocks in one all-or-nothing
// step (PR-1918f2).
type BlockBatch struct {
	writer cms.BlockActiveWriter
}

// NewBlockBatch creates the batch service.
func NewBlockBatch(writer cms.BlockActiveWriter) *BlockBatch {
	if writer == nil {
		panic("BlockBatch: writer must not be nil")
	}
	return &BlockBatch{writer: writer}
}

// Apply checks the request, then writes it. It returns the canonical ids and
// the ids that changed. A bad action, an empty list or one over
// cms.MaxBlockBatch is a validation error; a bad or repeated id refuses the
// whole batch with *cms.BlockBatchRefusedError naming each one, and nothing
// is written; so does the writer's refusal of unknown blocks.
func (b *BlockBatch) Apply(ctx context.Context, ids []string, action BlockBatchAction) ([]string, []string, error) {
	if action != BlockActivate && action != BlockDeactivate {
		return nil, nil, apperror.Validation("action must be activate or deactivate")
	}
	if len(ids) == 0 {
		return nil, nil, apperror.Validation("select at least one block")
	}
	if len(ids) > cms.MaxBlockBatch {
		return nil, nil, apperror.Validation(fmt.Sprintf("change at most %d blocks at once", cms.MaxBlockBatch))
	}
	clean := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	var refused []cms.BlockBatchRowError
	for _, raw := range ids {
		raw = strings.TrimSpace(raw)
		parsed, err := uuid.Parse(raw)
		if err != nil {
			refused = append(refused, cms.BlockBatchRowError{BlockID: raw, Message: "invalid block id"})
			continue
		}
		id := parsed.String()
		if _, dup := seen[id]; dup {
			refused = append(refused, cms.BlockBatchRowError{BlockID: id, Message: "block listed twice"})
			continue
		}
		seen[id] = struct{}{}
		clean = append(clean, id)
	}
	if len(refused) > 0 {
		return nil, nil, &cms.BlockBatchRefusedError{Rows: refused}
	}
	changed, err := b.writer.SetBlocksActive(ctx, clean, action == BlockActivate)
	if err != nil {
		return nil, nil, err
	}
	return clean, changed, nil
}
