package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/cms"
)

var (
	_ cms.BlockGridReader   = (*ContentBlockRepo)(nil)
	_ cms.BlockActiveWriter = (*ContentBlockRepo)(nil)
)

// blockGridWhere is the filter clause and its arguments.
func blockGridWhere(f cms.BlockGridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Title); v != "" {
		where = append(where, `title ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if f.Type != "" {
		where = append(where, "block_type = "+args.add(string(f.Type)))
	}
	if f.Active != nil {
		where = append(where, "is_active = "+args.add(*f.Active))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// blockGridOrder is the ORDER BY list; ties by id.
func blockGridOrder(f cms.BlockGridFilter) string {
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	col := "updated_at"
	if f.Sort == cms.BlockSortTitle {
		col = "lower(title)"
	}
	return col + dir + ", id" + dir
}

// ListBlockGrid returns one page of the admin content blocks grid
// (PR-1918f2).
func (r *ContentBlockRepo) ListBlockGrid(ctx context.Context, f cms.BlockGridFilter) ([]*cms.ContentBlock, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("content_block_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	q := `SELECT ` + contentBlockColumns + ` FROM content_blocks` + blockGridWhere(f, args) +
		" ORDER BY " + blockGridOrder(f) + " LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("content_block_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []*cms.ContentBlock
	for rows.Next() {
		b, err := hydrateContentBlock(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("content_block_repo: grid: scan: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("content_block_repo: grid: rows: %w", err)
	}
	return out, nil
}

// CountBlockGrid counts the blocks the filter matches.
func (r *ContentBlockRepo) CountBlockGrid(ctx context.Context, f cms.BlockGridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM content_blocks"+blockGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("content_block_repo: grid count: %w", err)
	}
	return n, nil
}

// SetBlocksActive locks the blocks in id order, refuses unknown ones, then
// sets is_active on those not already in that state, in one transaction
// (PR-1918f2). It returns the changed ids in the order of ids.
func (r *ContentBlockRepo) SetBlocksActive(ctx context.Context, ids []string, active bool) ([]string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("content_block_repo: batch: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id::text, is_active FROM content_blocks WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return nil, fmt.Errorf("content_block_repo: batch: lock: %w", err)
	}
	current := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		var isActive bool
		if err := rows.Scan(&id, &isActive); err != nil {
			rows.Close()
			return nil, fmt.Errorf("content_block_repo: batch: scan: %w", err)
		}
		current[id] = isActive
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("content_block_repo: batch: rows: %w", err)
	}
	rows.Close()

	var refused []cms.BlockBatchRowError
	changed := make([]string, 0, len(ids))
	for _, id := range ids {
		isActive, ok := current[id]
		if !ok {
			refused = append(refused, cms.BlockBatchRowError{BlockID: id, Message: "block not found"})
			continue
		}
		if isActive != active {
			changed = append(changed, id)
		}
	}
	if len(refused) > 0 {
		return nil, &cms.BlockBatchRefusedError{Rows: refused}
	}
	if len(changed) > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE content_blocks SET is_active = $2, updated_at = $3 WHERE id = ANY($1::uuid[])`,
			changed, active, time.Now().UTC()); err != nil {
			return nil, fmt.Errorf("content_block_repo: batch: update: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("content_block_repo: batch: commit: %w", err)
	}
	return changed, nil
}
