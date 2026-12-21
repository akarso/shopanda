package cms

import (
	"context"
	"fmt"
)

// BlockGridSort is a sortable column of the admin content blocks grid
// (PR-1918f2).
type BlockGridSort string

const (
	BlockSortUpdatedAt BlockGridSort = "updated_at"
	BlockSortTitle     BlockGridSort = "title"
)

// ParseBlockGridSort reads "column" or "-column" (descending); "" is the
// most recently updated first.
func ParseBlockGridSort(s string) (BlockGridSort, bool, error) {
	if s == "" {
		return BlockSortUpdatedAt, true, nil
	}
	desc := s[0] == '-'
	if desc {
		s = s[1:]
	}
	switch BlockGridSort(s) {
	case BlockSortUpdatedAt, BlockSortTitle:
		return BlockGridSort(s), desc, nil
	}
	return "", false, fmt.Errorf("sort must be updated_at or title (prefix - for descending)")
}

// BlockGridFilter selects one page of the admin content blocks grid. Title
// matches part of the title (case-insensitive); Type "" = every type;
// Active nil = both. Rows are ordered by Sort (Desc reverses it; title
// ignores case), then by id in the same direction.
type BlockGridFilter struct {
	Title  string
	Type   BlockType
	Active *bool
	Sort   BlockGridSort
	Desc   bool
	Offset int
	Limit  int
}

// BlockGridReader serves the admin content blocks grid.
type BlockGridReader interface {
	ListBlockGrid(ctx context.Context, f BlockGridFilter) ([]*ContentBlock, error)
	CountBlockGrid(ctx context.Context, f BlockGridFilter) (int, error)
}

// MaxBlockBatch caps one batch activate or deactivate.
const MaxBlockBatch = 500

// BlockBatchRowError names a content block a batch refused.
type BlockBatchRowError struct {
	BlockID string
	Message string
}

// BlockBatchRefusedError is returned when one or more blocks cannot be
// changed. Nothing was written.
type BlockBatchRefusedError struct {
	Rows []BlockBatchRowError
}

func (e *BlockBatchRefusedError) Error() string {
	if len(e.Rows) == 1 {
		return "1 block could not be changed; nothing was changed"
	}
	return fmt.Sprintf("%d blocks could not be changed; nothing was changed", len(e.Rows))
}

// BlockActiveWriter sets the active flag on many blocks in one transaction,
// all or nothing; unknown blocks are refused with *BlockBatchRefusedError.
// It returns the ids it changed, in the order of ids; a block already in
// that state is left as it is and is not returned.
type BlockActiveWriter interface {
	SetBlocksActive(ctx context.Context, ids []string, active bool) ([]string, error)
}
