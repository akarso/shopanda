package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/platform/id"
)

var _ jobs.GridAdmin = (*JobQueue)(nil)

// jobListWhere is the filter clause of List: type and status exact, id
// contained (a whole UUID compares as uuid, so the primary key serves it).
func jobListWhere(f jobs.ListFilter, args *gridArgs) string {
	var where []string
	if f.Type != "" {
		where = append(where, "type = "+args.add(f.Type))
	}
	if f.Status != "" {
		where = append(where, "status = "+args.add(string(f.Status)))
	}
	if v := strings.ToLower(f.ID); v != "" {
		if id.IsUUID(v) {
			where = append(where, "id = "+args.add(v)+"::uuid")
		} else {
			where = append(where, "id::text LIKE "+args.add("%"+escapeLike(v)+"%")+` ESCAPE '\'`)
		}
	}
	if len(where) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(where, " AND ")
}

// jobListOrder is the ORDER BY list; ties by id in the same direction. No
// Sort is the newest first.
func jobListOrder(f jobs.ListFilter) string {
	if f.Sort == "" {
		return "created_at DESC, id DESC"
	}
	dir := " ASC"
	if f.Desc {
		dir = " DESC"
	}
	col := "created_at"
	switch f.Sort {
	case jobs.SortID:
		return "id" + dir
	case jobs.SortType:
		col = "type"
	case jobs.SortStatus:
		col = "status"
	case jobs.SortAttempts:
		col = "attempts"
	case jobs.SortRunAt:
		col = "run_at"
	}
	return col + dir + ", id" + dir
}

// ListTypes returns up to limit distinct job types in order, with one index
// probe per type (a loose index scan over idx_jobs_type), so a large jobs
// table is not read in full (PR-1918g).
func (q *JobQueue) ListTypes(ctx context.Context, limit int) ([]string, error) {
	if limit <= 0 {
		return nil, nil
	}
	const query = `WITH RECURSIVE t(type) AS (
			(SELECT type FROM jobs ORDER BY type LIMIT 1)
			UNION ALL
			SELECT (SELECT j.type FROM jobs j WHERE j.type > t.type ORDER BY j.type LIMIT 1)
			FROM t WHERE t.type IS NOT NULL
		)
		SELECT type FROM t WHERE type IS NOT NULL LIMIT $1`
	rows, err := q.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("job_queue: list types: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, fmt.Errorf("job_queue: list types scan: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("job_queue: list types rows: %w", err)
	}
	return out, nil
}

// RetryMany retries failed jobs all or nothing (PR-1918g). The rows are
// locked in id order; a missing job or one that is not failed refuses the
// batch. Each job gets what Retry gives it: pending, run now, a fresh try
// budget (retry_base = attempts), attempts kept.
func (q *JobQueue) RetryMany(ctx context.Context, ids []string) error {
	// Each id must be a UUID: they are joined into an array literal.
	for _, v := range ids {
		if jobIDUnusable(v) {
			return fmt.Errorf("job_queue: retry many: invalid id %q", v)
		}
	}
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("job_queue: retry many begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	list := "{" + strings.Join(ids, ",") + "}"
	rows, err := tx.QueryContext(ctx, `SELECT id::text, status FROM jobs WHERE id = ANY($1::uuid[]) ORDER BY id FOR UPDATE`, list)
	if err != nil {
		return fmt.Errorf("job_queue: retry many lock: %w", err)
	}
	status := make(map[string]string, len(ids))
	for rows.Next() {
		var jobID, st string
		if err := rows.Scan(&jobID, &st); err != nil {
			rows.Close()
			return fmt.Errorf("job_queue: retry many scan: %w", err)
		}
		status[jobID] = st
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("job_queue: retry many rows: %w", err)
	}
	rows.Close()

	var refused []jobs.BatchRowError
	for _, jobID := range ids {
		st, ok := status[jobID]
		switch {
		case !ok:
			refused = append(refused, jobs.BatchRowError{JobID: jobID, Message: "job not found"})
		case jobs.Status(st) != jobs.StatusFailed:
			refused = append(refused, jobs.BatchRowError{JobID: jobID, Message: fmt.Sprintf("job is %s, not failed", st)})
		}
	}
	if len(refused) > 0 {
		return &jobs.BatchRefusedError{Rows: refused}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE jobs SET status = 'pending', retry_base = attempts, run_at = NOW(), updated_at = NOW()
			WHERE id = ANY($1::uuid[])`, list); err != nil {
		return fmt.Errorf("job_queue: retry many update: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("job_queue: retry many commit: %w", err)
	}
	return nil
}
