package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/cms"
)

var (
	_ cms.GridReader   = (*PageRepo)(nil)
	_ cms.ActiveWriter = (*PageRepo)(nil)
)

// pageGridWhere is the filter clause and its arguments.
func pageGridWhere(f cms.GridFilter, args *gridArgs) string {
	var where []string
	if v := strings.TrimSpace(f.Title); v != "" {
		where = append(where, `title ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if v := strings.TrimSpace(f.Slug); v != "" {
		where = append(where, `slug ILIKE `+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if f.Active != nil {
		where = append(where, "is_active = "+args.add(*f.Active))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// pageGridOrder is the ORDER BY list; ties by id.
func pageGridOrder(f cms.GridFilter) string {
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	col := "updated_at"
	if f.Sort == cms.SortTitle {
		col = "lower(title)"
	}
	return col + dir + ", id" + dir
}

// ListPageGrid returns one page of the admin pages grid (PR-1918f).
func (r *PageRepo) ListPageGrid(ctx context.Context, f cms.GridFilter) ([]*cms.Page, error) {
	if f.Limit <= 0 || f.Limit > maxGridLimit {
		return nil, fmt.Errorf("page_repo: grid: limit must be 1..%d", maxGridLimit)
	}
	args := &gridArgs{}
	q := `SELECT ` + pageColumns + ` FROM pages` + pageGridWhere(f, args) +
		" ORDER BY " + pageGridOrder(f) + " LIMIT " + args.add(f.Limit) + " OFFSET " + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("page_repo: grid: %w", err)
	}
	defer rows.Close()
	var out []*cms.Page
	for rows.Next() {
		p, err := hydratePage(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("page_repo: grid: scan: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("page_repo: grid: rows: %w", err)
	}
	return out, nil
}

// CountPageGrid counts the pages the filter matches.
func (r *PageRepo) CountPageGrid(ctx context.Context, f cms.GridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pages"+pageGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("page_repo: grid count: %w", err)
	}
	return n, nil
}

// SetPagesActive locks the pages in id order, refuses unknown ones, then
// sets is_active on those not already in that state, in one transaction
// (PR-1918f). It returns the changed pages as stored, in the order of ids.
func (r *PageRepo) SetPagesActive(ctx context.Context, ids []string, active bool) ([]*cms.Page, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("page_repo: batch: begin: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx, `SELECT id::text FROM pages WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return nil, fmt.Errorf("page_repo: batch: lock: %w", err)
	}
	found := make(map[string]bool, len(ids))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("page_repo: batch: scan: %w", err)
		}
		found[id] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("page_repo: batch: rows: %w", err)
	}
	rows.Close()

	var refused []cms.BatchRowError
	for _, id := range ids {
		if !found[id] {
			refused = append(refused, cms.BatchRowError{PageID: id, Message: "page not found"})
		}
	}
	if len(refused) > 0 {
		return nil, &cms.BatchRefusedError{Rows: refused}
	}

	upd, err := tx.QueryContext(ctx, `UPDATE pages SET is_active = $2, updated_at = $3
		WHERE id = ANY($1::uuid[]) AND is_active <> $2 RETURNING `+pageColumns, ids, active, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("page_repo: batch: update: %w", err)
	}
	byID := make(map[string]*cms.Page, len(ids))
	for upd.Next() {
		p, err := hydratePage(upd.Scan)
		if err != nil {
			upd.Close()
			return nil, fmt.Errorf("page_repo: batch: update scan: %w", err)
		}
		byID[p.ID()] = p
	}
	if err := upd.Err(); err != nil {
		upd.Close()
		return nil, fmt.Errorf("page_repo: batch: update rows: %w", err)
	}
	upd.Close()
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("page_repo: batch: commit: %w", err)
	}
	changed := make([]*cms.Page, 0, len(byID))
	for _, id := range ids {
		if p := byID[id]; p != nil {
			changed = append(changed, p)
		}
	}
	return changed, nil
}
