package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

// PR-1945 (F31, D14): attempt numbers never go down, so a stale worker's
// outcome cannot match a claim made after Retry / ReplaceFailed.

func newAttemptsQueue(t *testing.T) (*sql.DB, *postgres.JobQueue) {
	t.Helper()
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM jobs") })
	q, err := postgres.NewJobQueue(db)
	if err != nil {
		t.Fatalf("NewJobQueue: %v", err)
	}
	return db, q
}

// claimJob dequeues and requires the given job back.
func claimJob(t *testing.T, q *postgres.JobQueue, jobID string) *jobs.Job {
	t.Helper()
	got, err := q.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	if got == nil || got.ID != jobID {
		t.Fatalf("Dequeue = %+v, want job %s", got, jobID)
	}
	return got
}

// makeDue clears the retry backoff so the next Dequeue sees the job.
func makeDue(t *testing.T, db *sql.DB, jobID string) {
	t.Helper()
	if _, err := db.Exec(`UPDATE jobs SET run_at = NOW() - INTERVAL '1 second' WHERE id = $1`, jobID); err != nil {
		t.Fatalf("make due: %v", err)
	}
}

// failUntilTerminal claims and fails the job until it is failed; it returns
// the attempt number of every claim.
func failUntilTerminal(t *testing.T, db *sql.DB, q *postgres.JobQueue, jobID string) []int {
	t.Helper()
	ctx := context.Background()
	var claims []int
	for i := 0; i < 50; i++ {
		got := claimJob(t, q, jobID)
		claims = append(claims, got.Attempts)
		if err := q.Fail(ctx, got.ID, got.Attempts, errors.New("boom")); err != nil {
			t.Fatalf("Fail attempt %d: %v", got.Attempts, err)
		}
		d, err := q.Get(ctx, jobID)
		if err != nil || d == nil {
			t.Fatalf("Get: %v %+v", err, d)
		}
		if d.Status == jobs.StatusFailed {
			return claims
		}
		makeDue(t, db, jobID)
	}
	t.Fatalf("job %s never failed; claims %v", jobID, claims)
	return nil
}

func TestJobQueue_Retry_StaleOutcomeDoesNotMatchNewClaim(t *testing.T) {
	db, q := newAttemptsQueue(t)
	ctx := context.Background()

	job, _ := jobs.NewJob(id.New(), "stale", nil)
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	// Worker A claims attempt 1 and stalls; its claim is taken back.
	stale := claimJob(t, q, job.ID)
	if stale.Attempts != 1 {
		t.Fatalf("first claim attempt = %d, want 1", stale.Attempts)
	}
	if _, err := db.Exec(`UPDATE jobs SET updated_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, job.ID); err != nil {
		t.Fatal(err)
	}
	if err := q.Requeue(ctx, job.ID, stale.Attempts); err != nil {
		t.Fatalf("Requeue: %v", err)
	}

	// Later claims fail the job to terminal; an admin retries it.
	claims := failUntilTerminal(t, db, q, job.ID)
	if len(claims) != 2 || claims[0] != 2 || claims[1] != 3 {
		t.Fatalf("claims before Retry = %v, want [2 3]", claims)
	}
	if err := q.Retry(ctx, job.ID); err != nil {
		t.Fatalf("Retry: %v", err)
	}

	fresh := claimJob(t, q, job.ID)
	if fresh.Attempts != 4 {
		t.Fatalf("claim after Retry attempt = %d, want 4 (attempts never go down)", fresh.Attempts)
	}

	// Worker A finally reports; it must not close the new run.
	if err := q.Complete(ctx, job.ID, stale.Attempts); !errors.Is(err, jobs.ErrOutcomeNotApplied) {
		t.Fatalf("stale Complete(%d) = %v, want ErrOutcomeNotApplied", stale.Attempts, err)
	}
	if err := q.Fail(ctx, job.ID, stale.Attempts, errors.New("late")); !errors.Is(err, jobs.ErrOutcomeNotApplied) {
		t.Fatalf("stale Fail(%d) = %v, want ErrOutcomeNotApplied", stale.Attempts, err)
	}
	d, err := q.Get(ctx, job.ID)
	if err != nil || d == nil {
		t.Fatalf("Get: %v %+v", err, d)
	}
	if d.Status != jobs.StatusProcessing || d.Attempts != fresh.Attempts {
		t.Fatalf("after stale outcome = %s attempts %d, want processing attempts %d", d.Status, d.Attempts, fresh.Attempts)
	}
	if err := q.Complete(ctx, job.ID, fresh.Attempts); err != nil {
		t.Fatalf("Complete new claim: %v", err)
	}
}

func TestJobQueue_Retry_GivesFullBudgetAgain(t *testing.T) {
	for _, maxRetries := range []int{jobs.DefaultMaxRetries, 5} {
		maxRetries := maxRetries
		t.Run(fmt.Sprintf("max_retries=%d", maxRetries), func(t *testing.T) {
			db, q := newAttemptsQueue(t)
			ctx := context.Background()

			job, _ := jobs.NewJob(id.New(), "budget", nil)
			job.MaxRetries = maxRetries
			if err := q.Enqueue(ctx, job); err != nil {
				t.Fatalf("Enqueue: %v", err)
			}
			first := failUntilTerminal(t, db, q, job.ID)
			if len(first) != maxRetries {
				t.Fatalf("first run claims = %v, want %d claims", first, maxRetries)
			}

			for round := 1; round <= 2; round++ {
				if err := q.Retry(ctx, job.ID); err != nil {
					t.Fatalf("Retry %d: %v", round, err)
				}
				d, err := q.Get(ctx, job.ID)
				if err != nil || d == nil {
					t.Fatalf("Get after Retry: %v %+v", err, d)
				}
				wantAttempts := round * maxRetries
				wantMax := (round + 1) * maxRetries
				if d.Attempts != wantAttempts || d.MaxRetries != wantMax {
					t.Fatalf("Get after Retry %d = %d/%d, want %d/%d", round, d.Attempts, d.MaxRetries, wantAttempts, wantMax)
				}
				list, err := q.List(ctx, jobs.ListFilter{Type: "budget", Limit: 10})
				if err != nil || len(list) != 1 {
					t.Fatalf("List: %v %+v", err, list)
				}
				if list[0].Attempts != wantAttempts || list[0].MaxRetries != wantMax {
					t.Fatalf("List after Retry %d = %d/%d, want %d/%d", round, list[0].Attempts, list[0].MaxRetries, wantAttempts, wantMax)
				}

				claims := failUntilTerminal(t, db, q, job.ID)
				if len(claims) != maxRetries {
					t.Fatalf("round %d claims = %v, want %d claims", round, claims, maxRetries)
				}
				for i, a := range claims {
					if want := wantAttempts + i + 1; a != want {
						t.Fatalf("round %d claims = %v, want attempts from %d", round, claims, wantAttempts+1)
					}
				}
			}
		})
	}
}

func TestJobQueue_Dequeue_MaxRetriesCountsFromRetryBase(t *testing.T) {
	db, q := newAttemptsQueue(t)
	ctx := context.Background()

	job, _ := jobs.NewJob(id.New(), "dequeue_max", nil)
	job.MaxRetries = 2
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	failUntilTerminal(t, db, q, job.ID)
	if err := q.Retry(ctx, job.ID); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	got := claimJob(t, q, job.ID)
	if got.Attempts != 3 || got.MaxRetries != 4 {
		t.Fatalf("Dequeue after Retry = %d/%d, want 3/4", got.Attempts, got.MaxRetries)
	}
	// Last try is still visible to handlers as Attempts >= MaxRetries.
	if err := q.Fail(ctx, got.ID, got.Attempts, errors.New("boom")); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	makeDue(t, db, job.ID)
	last := claimJob(t, q, job.ID)
	if last.Attempts != 4 || last.Attempts < last.MaxRetries {
		t.Fatalf("last claim = %d/%d, want 4/4", last.Attempts, last.MaxRetries)
	}
	var stored int
	if err := db.QueryRow(`SELECT max_retries FROM jobs WHERE id = $1`, job.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 2 {
		t.Fatalf("stored max_retries = %d, want 2 (unchanged)", stored)
	}
}

func TestJobQueue_ReplaceFailed_KeepsAttemptsAndResetsBudget(t *testing.T) {
	db, q := newAttemptsQueue(t)
	ctx := context.Background()

	job, _ := jobs.NewJob(id.New(), "email.send", map[string]interface{}{"v": "old"})
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}
	stale := claimJob(t, q, job.ID)
	if err := q.Fail(ctx, job.ID, stale.Attempts, errors.New("boom")); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	makeDue(t, db, job.ID)
	failUntilTerminal(t, db, q, job.ID)

	repl := job
	repl.Payload = map[string]interface{}{"v": "new"}
	if err := q.ReplaceFailed(ctx, repl); err != nil {
		t.Fatalf("ReplaceFailed: %v", err)
	}
	d, err := q.Get(ctx, job.ID)
	if err != nil || d == nil {
		t.Fatalf("Get: %v %+v", err, d)
	}
	if d.Status != jobs.StatusPending || d.Attempts != 3 || d.MaxRetries != 6 || d.Payload["v"] != "new" {
		t.Fatalf("after ReplaceFailed = %s %d/%d payload %v, want pending 3/6 new", d.Status, d.Attempts, d.MaxRetries, d.Payload)
	}

	claims := failUntilTerminal(t, db, q, job.ID)
	if len(claims) != 3 || claims[0] != 4 || claims[2] != 6 {
		t.Fatalf("claims after ReplaceFailed = %v, want [4 5 6]", claims)
	}
	// The first run's attempt never matches a later claim.
	if err := q.ReplaceFailed(ctx, repl); err != nil {
		t.Fatalf("second ReplaceFailed: %v", err)
	}
	fresh := claimJob(t, q, job.ID)
	if fresh.Attempts == stale.Attempts {
		t.Fatalf("claim after ReplaceFailed reuses attempt %d", fresh.Attempts)
	}
	if err := q.Complete(ctx, job.ID, stale.Attempts); !errors.Is(err, jobs.ErrOutcomeNotApplied) {
		t.Fatalf("stale Complete = %v, want ErrOutcomeNotApplied", err)
	}
}
