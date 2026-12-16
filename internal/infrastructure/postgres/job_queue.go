package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/platform/apperror"
	"github.com/jackc/pgx/v5/pgconn"
)

// Compile-time check that JobQueue implements jobs.Queue, jobs.Reader, and
// jobs.Admin — the same Postgres-backed type satisfies the write-oriented
// queue port, the read-only introspection port, and the admin
// retry/cancel port, since it's one table either way. A future
// broker-backed Queue implementation is not expected to implement
// jobs.Reader or jobs.Admin; see those interfaces' doc comments.
var (
	_ jobs.Queue  = (*JobQueue)(nil)
	_ jobs.Reader = (*JobQueue)(nil)
	_ jobs.Admin  = (*JobQueue)(nil)
)

// Backoff parameters for retry delay calculation.
const (
	backoffBase = 5 * time.Second // initial delay
	backoffMax  = 5 * time.Minute // cap
	jitterRatio = 0.25            // ±25% randomization
)

// JobQueue implements jobs.Queue using PostgreSQL with FOR UPDATE SKIP LOCKED.
type JobQueue struct {
	db *sql.DB
}

// NewJobQueue returns a new JobQueue backed by db.
func NewJobQueue(db *sql.DB) (*JobQueue, error) {
	if db == nil {
		return nil, fmt.Errorf("NewJobQueue: nil *sql.DB")
	}
	return &JobQueue{db: db}, nil
}

// Enqueue inserts a new job into the queue.
// Duplicate primary key is Conflict so callers (order confirmation dedupe)
// can treat a republish as already-enqueued without failing the handler.
func (q *JobQueue) Enqueue(ctx context.Context, job jobs.Job) error {
	payload, err := json.Marshal(job.Payload)
	if err != nil {
		return fmt.Errorf("job_queue: marshal payload: %w", err)
	}

	const query = `INSERT INTO jobs (id, type, payload, status, attempts, max_retries, run_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	_, err = q.db.ExecContext(ctx, query,
		job.ID, job.Type, payload, string(job.Status),
		job.Attempts, job.MaxRetries, job.RunAt, job.CreatedAt, job.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return apperror.Conflict("job already enqueued")
		}
		return fmt.Errorf("job_queue: enqueue: %w", err)
	}
	return nil
}

// Dequeue atomically claims the next pending job using FOR UPDATE SKIP LOCKED.
// Returns nil, nil when no jobs are available.
func (q *JobQueue) Dequeue(ctx context.Context) (*jobs.Job, error) {
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("job_queue: begin tx: %w", err)
	}
	defer tx.Rollback()

	// MaxRetries is the effective limit (retry_base + max_retries, PR-1945),
	// so a handler's Attempts >= MaxRetries still means "last try" after a
	// Retry. The stored max_retries is unchanged.
	const selectQ = `SELECT id, type, payload, status, attempts, retry_base + max_retries, run_at, created_at, updated_at
		FROM jobs
		WHERE status = 'pending' AND run_at <= NOW()
		ORDER BY created_at
		FOR UPDATE SKIP LOCKED
		LIMIT 1`

	var j jobs.Job
	var payloadJSON []byte
	var status string

	err = tx.QueryRowContext(ctx, selectQ).Scan(
		&j.ID, &j.Type, &payloadJSON, &status,
		&j.Attempts, &j.MaxRetries, &j.RunAt, &j.CreatedAt, &j.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("job_queue: dequeue select: %w", err)
	}

	j.Status = jobs.Status(status)

	if len(payloadJSON) > 0 {
		if err := json.Unmarshal(payloadJSON, &j.Payload); err != nil {
			return nil, fmt.Errorf("job_queue: unmarshal payload: %w", err)
		}
	}
	if j.Payload == nil {
		j.Payload = map[string]interface{}{}
	}

	const updateQ = `UPDATE jobs SET status = 'processing', attempts = attempts + 1, updated_at = NOW() WHERE id = $1`
	if _, err := tx.ExecContext(ctx, updateQ, j.ID); err != nil {
		return nil, fmt.Errorf("job_queue: dequeue update: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("job_queue: dequeue commit: %w", err)
	}

	j.Status = jobs.StatusProcessing
	j.Attempts++
	return &j, nil
}

// Complete marks a job as done for the given dequeue attempt.
func (q *JobQueue) Complete(ctx context.Context, id string, attempt int) error {
	const query = `UPDATE jobs SET status = 'done', updated_at = NOW()
		WHERE id = $1 AND status = 'processing' AND attempts = $2`
	result, err := q.db.ExecContext(ctx, query, id, attempt)
	if err != nil {
		return fmt.Errorf("job_queue: complete: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("job_queue: complete rows: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("job_queue: complete %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	return nil
}

// retryDelay calculates the backoff duration for a given attempt number.
// Uses exponential backoff (base * 2^attempt) capped at backoffMax, with ±25% jitter.
func retryDelay(attempt int) time.Duration {
	delay := float64(backoffBase) * math.Pow(2, float64(attempt))
	if delay > float64(backoffMax) {
		delay = float64(backoffMax)
	}
	jitter := delay * jitterRatio * (2*rand.Float64() - 1) // range: -jitterRatio..+jitterRatio
	return time.Duration(delay + jitter)
}

// Fail re-queues a job for retry or marks it as permanently failed. jobErr,
// when non-nil, is recorded as the job's last_error (admin introspection,
// PR-1028) — a nil jobErr (the worker's "no handler registered" path)
// leaves last_error unchanged rather than inventing a message on this
// method's behalf.
// Uses atomic conditional UPDATEs to avoid read-then-write races.
func (q *JobQueue) Fail(ctx context.Context, id string, attempt int, jobErr error) error {
	var lastErr interface{}
	if jobErr != nil {
		lastErr = jobErr.Error()
	}

	// First, try to permanently fail jobs that have exhausted retries. The
	// limit counts from retry_base (attempts kept at the last Retry).
	const failQ = `UPDATE jobs SET status = 'failed', updated_at = NOW(),
			last_error = COALESCE($2, last_error)
		WHERE id = $1 AND status = 'processing' AND attempts = $3 AND attempts >= retry_base + max_retries`
	result, err := q.db.ExecContext(ctx, failQ, id, lastErr, attempt)
	if err != nil {
		return fmt.Errorf("job_queue: fail permanent: %w", err)
	}
	failRows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("job_queue: fail rows: %w", err)
	}
	if failRows > 0 {
		return nil
	}

	// Retry path: the delay counts tries since the last Retry. retry_base
	// only changes on a failed row, and the claim match below pins it.
	var retryBase int
	err = q.db.QueryRowContext(ctx,
		`SELECT retry_base FROM jobs WHERE id = $1 AND status = 'processing' AND attempts = $2`,
		id, attempt).Scan(&retryBase)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("job_queue: fail %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	if err != nil {
		if isInvalidTextUUID(err) {
			return fmt.Errorf("job_queue: fail %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
		}
		return fmt.Errorf("job_queue: fail lookup: %w", err)
	}
	delay := retryDelay(attempt - retryBase - 1)
	const retryQ = `UPDATE jobs SET status = 'pending', run_at = NOW() + $2::interval, updated_at = NOW(),
			last_error = COALESCE($3, last_error)
		WHERE id = $1 AND status = 'processing' AND attempts = $4 AND retry_base = $5
		  AND attempts < retry_base + max_retries`
	result, err = q.db.ExecContext(ctx, retryQ, id, fmt.Sprintf("%d milliseconds", delay.Milliseconds()), lastErr, attempt, retryBase)
	if err != nil {
		return fmt.Errorf("job_queue: fail retry: %w", err)
	}
	retryRows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("job_queue: fail retry rows: %w", err)
	}
	if retryRows == 0 {
		return fmt.Errorf("job_queue: fail %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	return nil
}

// List returns a page of jobs matching filter, most recently created
// first unless filter.Sort says otherwise (PR-1918g). Callers are expected to have already applied any limit/offset
// bounds — this method trusts filter.Limit/Offset as given (see
// internal/application/jobs.Service, which owns that policy).
func (q *JobQueue) List(ctx context.Context, filter jobs.ListFilter) ([]jobs.Summary, error) {
	args := &gridArgs{}
	query := `SELECT id, type, status, attempts, retry_base + max_retries, run_at, created_at, updated_at
		FROM jobs` + jobListWhere(filter, args) + ` ORDER BY ` + jobListOrder(filter) +
		` LIMIT ` + args.add(filter.Limit) + ` OFFSET ` + args.add(filter.Offset)

	rows, err := q.db.QueryContext(ctx, query, args.vals...)
	if err != nil {
		return nil, fmt.Errorf("job_queue: list: %w", err)
	}
	defer rows.Close()

	out := make([]jobs.Summary, 0)
	for rows.Next() {
		var s jobs.Summary
		var status string
		if err := rows.Scan(&s.ID, &s.Type, &status, &s.Attempts, &s.MaxRetries, &s.RunAt, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, fmt.Errorf("job_queue: list scan: %w", err)
		}
		s.Status = jobs.Status(status)
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("job_queue: list rows: %w", err)
	}
	return out, nil
}

// Get returns a single job's full detail. Returns (nil, nil) when no job
// with that ID exists, or when the id is not a UUID (jobs.id is uuid —
// same as a miss so CLI/HTTP never surface SQLSTATE 22P02).
func (q *JobQueue) Get(ctx context.Context, jobID string) (*jobs.Detail, error) {
	if jobIDUnusable(jobID) {
		return nil, nil
	}
	const query = `SELECT id, type, payload, status, attempts, retry_base + max_retries, run_at, created_at, updated_at, last_error
		FROM jobs WHERE id = $1`

	var d jobs.Detail
	var payloadJSON []byte
	var status string
	var lastError sql.NullString

	err := q.db.QueryRowContext(ctx, query, jobID).Scan(
		&d.ID, &d.Type, &payloadJSON, &status, &d.Attempts, &d.MaxRetries, &d.RunAt, &d.CreatedAt, &d.UpdatedAt, &lastError)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		if isInvalidTextUUID(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("job_queue: get: %w", err)
	}
	d.Status = jobs.Status(status)
	d.LastError = lastError.String

	// No nil-Payload fallback needed: jobs.payload is NOT NULL DEFAULT
	// '{}', so payloadJSON is always non-empty and Unmarshal always
	// produces a non-nil map.
	if err := json.Unmarshal(payloadJSON, &d.Payload); err != nil {
		return nil, fmt.Errorf("job_queue: get unmarshal payload: %w", err)
	}
	return &d, nil
}

// CountsByStatus returns the number of jobs currently in each status. A
// status with zero jobs is absent from the map, not present with 0.
func (q *JobQueue) CountsByStatus(ctx context.Context) (map[jobs.Status]int, error) {
	const query = `SELECT status, count(*) FROM jobs GROUP BY status`

	rows, err := q.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("job_queue: counts by status: %w", err)
	}
	defer rows.Close()

	out := make(map[jobs.Status]int)
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("job_queue: counts by status scan: %w", err)
		}
		out[jobs.Status(status)] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("job_queue: counts by status rows: %w", err)
	}
	return out, nil
}

// CountsByType returns per-status counts for one job type.
func (q *JobQueue) CountsByType(ctx context.Context, jobType string) (map[jobs.Status]int, error) {
	if strings.TrimSpace(jobType) == "" {
		return nil, fmt.Errorf("job_queue: counts by type: job type required")
	}
	const query = `SELECT status, count(*) FROM jobs WHERE type = $1 GROUP BY status`

	rows, err := q.db.QueryContext(ctx, query, jobType)
	if err != nil {
		return nil, fmt.Errorf("job_queue: counts by type: %w", err)
	}
	defer rows.Close()

	out := make(map[jobs.Status]int)
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("job_queue: counts by type scan: %w", err)
		}
		out[jobs.Status(status)] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("job_queue: counts by type rows: %w", err)
	}
	return out, nil
}

// Requeue moves a job back to pending without resetting attempts.
func (q *JobQueue) Requeue(ctx context.Context, id string, attempt int, opts ...jobs.RequeueOption) error {
	return q.RequeueWithBeforeCommit(ctx, id, attempt, nil, opts...)
}

// RequeueWithBeforeCommit locks the row, validates reclaim predicates, runs
// before (fence release) under FOR UPDATE, then sets pending. A non-nil
// before error or panic aborts — the row stays in its prior status.
//
// Default mode: processing only + min-age (db clock). Terminal mode
// (WithRequeueTerminal): failed/done/cancelled only, no min-age; last_error
// unchanged; run_at=NOW(); attempts kept.
//
// Hooks must use jobs.RequeueTx / pluginsdk.RequeueTx for fence writes so
// they commit with the jobs row (or be independently idempotent). External
// side effects that commit before this TX are not retried on COMMIT failure —
// the reclaim returns the commit error and the row stays in its prior status.
func (q *JobQueue) RequeueWithBeforeCommit(ctx context.Context, jobID string, attempt int, before jobs.RequeueBeforeCommit, opts ...jobs.RequeueOption) error {
	// jobs.id is uuid; a non-UUID must not surface as a raw 22P02.
	if jobIDUnusable(jobID) {
		return fmt.Errorf("job_queue: requeue %s: %w", jobID, jobs.ErrRequeueNotFound)
	}
	settings := jobs.ResolveRequeueOptions(opts)
	tx, err := q.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("job_queue: requeue begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	var attempts int
	var updatedAt time.Time
	var aged bool
	err = tx.QueryRowContext(ctx,
		`SELECT status, attempts, updated_at,
		        (updated_at < NOW() - ($2::bigint * INTERVAL '1 millisecond'))
		 FROM jobs WHERE id = $1 FOR UPDATE`,
		jobID, settings.MinAge.Milliseconds(),
	).Scan(&status, &attempts, &updatedAt, &aged)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("job_queue: requeue %s: %w", jobID, jobs.ErrRequeueNotFound)
	}
	if err != nil {
		if isInvalidTextUUID(err) {
			return fmt.Errorf("job_queue: requeue %s: %w", jobID, jobs.ErrRequeueNotFound)
		}
		return fmt.Errorf("job_queue: requeue lock: %w", err)
	}
	jobStatus := jobs.Status(status)
	if settings.Terminal {
		if !jobs.IsTerminalRequeueStatus(jobStatus) {
			return fmt.Errorf("job_queue: requeue %s status %s: %w", jobID, status, jobs.ErrRequeueNotTerminal)
		}
	} else {
		if jobStatus != jobs.StatusProcessing {
			return fmt.Errorf("job_queue: requeue %s status %s: %w", jobID, status, jobs.ErrRequeueNotProcessing)
		}
		if !aged {
			return fmt.Errorf("job_queue: requeue %s updated_at %s younger than %s (db clock): %w",
				jobID, updatedAt.UTC().Format(time.RFC3339Nano), settings.MinAge, jobs.ErrRequeueTooFresh)
		}
	}
	if attempts != attempt {
		return fmt.Errorf("job_queue: requeue %s attempt %d (have %d): %w", jobID, attempt, attempts, jobs.ErrRequeueWrongAttempt)
	}

	hookCtx := jobs.WithRequeueTx(ctx, tx)
	if before != nil {
		var beforeErr error
		func() {
			defer func() {
				if rec := recover(); rec != nil {
					beforeErr = fmt.Errorf("job_queue: requeue before-commit panic: %v", rec)
				}
			}()
			beforeErr = before(hookCtx, jobID, attempt)
		}()
		if beforeErr != nil {
			return beforeErr
		}
	}

	result, err := tx.ExecContext(ctx,
		`UPDATE jobs SET status = 'pending', run_at = NOW(), updated_at = NOW()
		 WHERE id = $1 AND status = $2 AND attempts = $3`,
		jobID, status, attempt,
	)
	if err != nil {
		return fmt.Errorf("job_queue: requeue update: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("job_queue: requeue rows: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("job_queue: requeue %s: %w", jobID, jobs.ErrRequeueConflict)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("job_queue: requeue commit: %w", err)
	}
	return nil
}

var _ jobs.RequeueHookable = (*JobQueue)(nil)

// Retry moves a failed job back to pending so the worker picks it up
// again. attempts is kept (a stale worker's attempt never matches a new
// claim); retry_base = attempts gives the job max_retries more tries.
// See jobs.Admin for the full contract.
func (q *JobQueue) Retry(ctx context.Context, id string) error {
	return q.transitionStatus(ctx, id, jobs.StatusFailed,
		`UPDATE jobs SET status = 'pending', retry_base = attempts, run_at = NOW(), updated_at = NOW()
			WHERE id = $1 AND status = 'failed'`,
		func(current jobs.Status) string {
			return fmt.Sprintf("job is %s, not failed — only a failed job can be retried", current)
		})
}

// ReplaceFailed writes a new payload onto a failed email.send job, gives it
// a fresh try budget (retry_base = attempts; attempts kept, as in Retry), and
// re-pends it under the same id (invoice email heal).
func (q *JobQueue) ReplaceFailed(ctx context.Context, job jobs.Job) error {
	if jobIDUnusable(job.ID) {
		return jobs.ErrRequeueNotFound
	}
	if job.Type != "" && job.Type != "email.send" {
		return fmt.Errorf("job_queue: replace failed: type must be email.send")
	}
	payload, err := json.Marshal(job.Payload)
	if err != nil {
		return fmt.Errorf("job_queue: replace failed marshal: %w", err)
	}
	res, err := q.db.ExecContext(ctx, `
		UPDATE jobs
		SET payload = $2, status = 'pending', retry_base = attempts, run_at = NOW(),
		    updated_at = NOW(), last_error = NULL
		WHERE id = $1 AND status = 'failed' AND type = 'email.send'`, job.ID, payload)
	if err != nil {
		return fmt.Errorf("job_queue: replace failed: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("job_queue: replace failed rows: %w", err)
	}
	if n == 0 {
		detail, getErr := q.Get(ctx, job.ID)
		if getErr != nil {
			return fmt.Errorf("job_queue: replace failed lookup: %w", getErr)
		}
		if detail == nil {
			return jobs.ErrRequeueNotFound
		}
		return jobs.ErrRequeueNotTerminal
	}
	return nil
}

// Cancel marks a pending job cancelled — it will never be dequeued. See
// jobs.Admin for the full contract, including why a processing job cannot
// be cancelled.
func (q *JobQueue) Cancel(ctx context.Context, id string) error {
	return q.transitionStatus(ctx, id, jobs.StatusPending,
		`UPDATE jobs SET status = 'cancelled', updated_at = NOW()
			WHERE id = $1 AND status = 'pending'`,
		func(current jobs.Status) string {
			if current == jobs.StatusProcessing {
				return "job is currently processing and cannot be cancelled — there is no in-flight cancellation; wait for it to complete or fail, then retry if needed"
			}
			return fmt.Sprintf("job is %s, not pending — only a pending job can be cancelled", current)
		})
}

// transitionStatus is the shared shape behind Retry and Cancel: look up
// the job's current status first (so a wrong-status request gets a 409
// naming the actual status, not a blanket "not found or wrong state"),
// then apply the same conditional UPDATE the worker's own Complete/Fail
// already use to avoid a read-then-write race — if the row no longer
// matches the expected fromStatus by the time the UPDATE runs (status
// changed concurrently between the lookup and here), that race loses
// cleanly as a conflict rather than silently applying to the wrong state.
func (q *JobQueue) transitionStatus(ctx context.Context, jobID string, fromStatus jobs.Status, updateQuery string, conflictMessage func(current jobs.Status) string) error {
	if jobIDUnusable(jobID) {
		return apperror.NotFound("job not found")
	}
	var current string
	err := q.db.QueryRowContext(ctx, `SELECT status FROM jobs WHERE id = $1`, jobID).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return apperror.NotFound("job not found")
	}
	if err != nil {
		if isInvalidTextUUID(err) {
			return apperror.NotFound("job not found")
		}
		return fmt.Errorf("job_queue: transition lookup: %w", err)
	}
	if current != string(fromStatus) {
		return apperror.Conflict(conflictMessage(jobs.Status(current)))
	}

	result, err := q.db.ExecContext(ctx, updateQuery, jobID)
	if err != nil {
		return fmt.Errorf("job_queue: transition update: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("job_queue: transition rows: %w", err)
	}
	if rows == 0 {
		// Status changed between the lookup above and this UPDATE.
		return apperror.Conflict("job status changed concurrently; please retry")
	}
	return nil
}
