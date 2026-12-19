package postgres

import (
	"context"
	"fmt"
	"strings"

	domainsearch "github.com/akarso/shopanda/internal/domain/search"
)

var _ domainsearch.RunGridReader = (*SearchIndexRunRepo)(nil)

const maxRunGridLimit = maxGridLimit

// runGridWhere is the filter clause of ListRunGrid and CountRunGrid.
func runGridWhere(f domainsearch.RunGridFilter, args *gridArgs) string {
	var where []string
	if v := strings.ToLower(f.ID); v != "" {
		where = append(where, "lower(id) LIKE "+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
	}
	if f.Scope != "" {
		where = append(where, "scope = "+args.add(f.Scope))
	}
	if f.Status != "" {
		where = append(where, "status = "+args.add(string(f.Status)))
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// runGridOrder is the ORDER BY list; ties by id in the same direction. No
// Sort is the most recently started first (idx_search_index_runs_started_at_id).
func runGridOrder(f domainsearch.RunGridFilter) string {
	if f.Sort == "" {
		return "started_at DESC, id DESC"
	}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	col := "started_at"
	switch f.Sort {
	case domainsearch.RunSortFinishedAt:
		col = "finished_at"
	case domainsearch.RunSortStatus:
		col = "status"
	}
	return col + dir + ", id" + dir
}

// ListRunGrid returns a page of runs for the history grid (PR-1918g2).
// Limit must be 1..100 (a negative offset fails in Postgres).
func (r *SearchIndexRunRepo) ListRunGrid(ctx context.Context, f domainsearch.RunGridFilter) ([]domainsearch.Run, error) {
	if f.Limit <= 0 || f.Limit > maxRunGridLimit {
		return nil, fmt.Errorf("search_index_run_repo: grid: limit must be 1..%d", maxRunGridLimit)
	}
	args := &gridArgs{}
	q := `SELECT id, scope, scope_params, status, total_count, processed_count, error_count,
		started_at, finished_at, last_error
		FROM search_index_runs` + runGridWhere(f, args) + ` ORDER BY ` + runGridOrder(f) +
		` LIMIT ` + args.add(f.Limit) + ` OFFSET ` + args.add(f.Offset)
	rows, err := r.db.QueryContext(ctx, q, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("search_index_run_repo: grid: %w", err)
	}
	defer rows.Close()
	return scanRunRows(rows)
}

// CountRunGrid counts the runs the filter matches, paging ignored.
func (r *SearchIndexRunRepo) CountRunGrid(ctx context.Context, f domainsearch.RunGridFilter) (int, error) {
	args := &gridArgs{}
	var n int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM search_index_runs`+runGridWhere(f, args), args.vals...).Scan(&n); err != nil {
		return 0, fmt.Errorf("search_index_run_repo: grid count: %w", err)
	}
	return n, nil
}
