package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/infrastructure/postgres"
	"github.com/akarso/shopanda/internal/platform/migrate"
)

func jobGridQueue(t *testing.T) (*postgres.JobQueue, func(id, typ, status string, attempts int, runAt, createdAt time.Time)) {
	t.Helper()
	db := testDB(t)
	if _, err := migrate.Run(db, "../../../migrations"); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	db.Exec("DELETE FROM jobs")
	t.Cleanup(func() { db.Exec("DELETE FROM jobs") })
	q, err := postgres.NewJobQueue(db)
	if err != nil {
		t.Fatal(err)
	}
	add := func(id, typ, status string, attempts int, runAt, createdAt time.Time) {
		t.Helper()
		mustExec(t, db, `INSERT INTO jobs (id, type, status, attempts, max_retries, run_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, 3, $5, $6, $6)`, id, typ, status, attempts, runAt, createdAt)
	}
	return q, add
}

// PR-1918g: every sort both ways with ties by id; the id, type and status
// filters.
func TestJobQueue_Grid(t *testing.T) {
	q, add := jobGridQueue(t)
	ctx := context.Background()
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	// Ids, types, statuses, attempts, run and created times in different
	// orders; c and d tie on type, status and attempts.
	a := "a0000000-0000-4000-8000-00000000000a"
	b := "b0000000-0000-4000-8000-00000000000b"
	c := "c0000000-0000-4000-8000-00000000000c"
	d := "d0000000-0000-4000-8000-00000000000d"
	add(a, "webhook.deliver", "failed", 3, base.Add(time.Hour), base.Add(2*time.Hour))
	add(b, "email.send", "pending", 0, base.Add(3*time.Hour), base)
	add(c, "search.reindex", "done", 1, base, base.Add(3*time.Hour))
	add(d, "search.reindex", "done", 1, base.Add(2*time.Hour), base.Add(time.Hour))

	list := func(f jobs.ListFilter) []string {
		t.Helper()
		if f.Limit == 0 {
			f.Limit = 100
		}
		rows, err := q.List(ctx, f)
		if err != nil {
			t.Fatalf("List(%+v): %v", f, err)
		}
		out := []string{}
		for _, r := range rows {
			out = append(out, r.ID[:1])
		}
		return out
	}
	eq := func(label string, got []string, want string) {
		t.Helper()
		if strings.Join(got, "") != want {
			t.Fatalf("%s = %v, want %s", label, got, want)
		}
	}
	eq("default: newest first", list(jobs.ListFilter{}), "cadb")
	eq("default ignores Desc", list(jobs.ListFilter{Desc: true}), "cadb")
	eq("created asc", list(jobs.ListFilter{Sort: jobs.SortCreatedAt}), "bdac")
	eq("created desc", list(jobs.ListFilter{Sort: jobs.SortCreatedAt, Desc: true}), "cadb")
	eq("run at asc", list(jobs.ListFilter{Sort: jobs.SortRunAt}), "cadb")
	eq("run at desc", list(jobs.ListFilter{Sort: jobs.SortRunAt, Desc: true}), "bdac")
	eq("id asc", list(jobs.ListFilter{Sort: jobs.SortID}), "abcd")
	eq("id desc", list(jobs.ListFilter{Sort: jobs.SortID, Desc: true}), "dcba")
	eq("type asc, ties by id", list(jobs.ListFilter{Sort: jobs.SortType}), "bcda")
	eq("type desc", list(jobs.ListFilter{Sort: jobs.SortType, Desc: true}), "adcb")
	eq("status asc", list(jobs.ListFilter{Sort: jobs.SortStatus}), "cdab")
	eq("status desc", list(jobs.ListFilter{Sort: jobs.SortStatus, Desc: true}), "badc")
	eq("attempts asc", list(jobs.ListFilter{Sort: jobs.SortAttempts}), "bcda")
	eq("attempts desc", list(jobs.ListFilter{Sort: jobs.SortAttempts, Desc: true}), "adcb")
	eq("page", list(jobs.ListFilter{Sort: jobs.SortID, Offset: 1, Limit: 2}), "bc")

	eq("type", list(jobs.ListFilter{Type: "search.reindex"}), "cd")
	eq("status", list(jobs.ListFilter{Status: jobs.StatusFailed}), "a")
	eq("type and status", list(jobs.ListFilter{Type: "search.reindex", Status: jobs.StatusPending}), "")
	eq("part of the id", list(jobs.ListFilter{ID: "000000b"}), "b")
	eq("part of the id, upper case", list(jobs.ListFilter{ID: "000000B"}), "b")
	eq("a shared part", list(jobs.ListFilter{ID: "-4000-8000-"}), "cadb")
	eq("whole id", list(jobs.ListFilter{ID: c}), "c")
	eq("whole id, upper case", list(jobs.ListFilter{ID: strings.ToUpper(d)}), "d")
	eq("id and status", list(jobs.ListFilter{ID: c, Status: jobs.StatusFailed}), "")
	eq("no match", list(jobs.ListFilter{ID: "ffff"}), "")
	eq("LIKE wildcards are literal", list(jobs.ListFilter{ID: "%"}), "")
}

func TestJobQueue_ListTypes(t *testing.T) {
	q, add := jobGridQueue(t)
	ctx := context.Background()
	if got, err := q.ListTypes(ctx, 10); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty table: %v %v", got, err)
	}
	now := time.Now().UTC()
	for i, typ := range []string{"webhook.deliver", "email.send", "email.send", "search.reindex", "a.first"} {
		add(fmt.Sprintf("e0000000-0000-4000-8000-%012d", i), typ, "pending", 0, now, now)
	}
	got, err := q.ListTypes(ctx, 10)
	if err != nil || strings.Join(got, ",") != "a.first,email.send,search.reindex,webhook.deliver" {
		t.Fatalf("types = %v %v", got, err)
	}
	if got, err := q.ListTypes(ctx, 2); err != nil || strings.Join(got, ",") != "a.first,email.send" {
		t.Fatalf("limit: %v %v", got, err)
	}
	if got, err := q.ListTypes(ctx, 0); err != nil || got != nil {
		t.Fatalf("zero limit: %v %v", got, err)
	}
}

// PR-1918g: all or nothing; a retried job is what Retry makes it.
func TestJobQueue_RetryMany(t *testing.T) {
	q, add := jobGridQueue(t)
	ctx := context.Background()
	old := time.Now().UTC().Add(-48 * time.Hour)
	f1 := "f0000000-0000-4000-8000-000000000001"
	f2 := "f0000000-0000-4000-8000-000000000002"
	done := "f0000000-0000-4000-8000-000000000003"
	pending := "f0000000-0000-4000-8000-000000000004"
	missing := "f0000000-0000-4000-8000-000000000005"
	add(f1, "email.send", "failed", 4, old, old)
	add(f2, "email.send", "failed", 2, old, old)
	add(done, "email.send", "done", 1, old, old)
	add(pending, "email.send", "pending", 0, old, old)

	err := q.RetryMany(ctx, []string{f1, done, missing, pending})
	var refused *jobs.BatchRefusedError
	if !errors.As(err, &refused) || fmt.Sprint(refused.Rows) != fmt.Sprint([]jobs.BatchRowError{
		{JobID: done, Message: "job is done, not failed"},
		{JobID: missing, Message: "job not found"},
		{JobID: pending, Message: "job is pending, not failed"},
	}) {
		t.Fatalf("refused: %v", err)
	}
	if d, _ := q.Get(ctx, f1); d == nil || d.Status != jobs.StatusFailed {
		t.Fatalf("nothing changes on a refusal: %+v", d)
	}

	if err := q.RetryMany(ctx, []string{f2, f1}); err != nil {
		t.Fatal(err)
	}
	for id, attempts := range map[string]int{f1: 4, f2: 2} {
		d, err := q.Get(ctx, id)
		if err != nil || d == nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if d.Status != jobs.StatusPending || d.Attempts != attempts || d.MaxRetries != attempts+3 || time.Since(d.RunAt) > time.Minute || time.Since(d.UpdatedAt) > time.Minute {
			t.Fatalf("%s after retry: %+v", id, d.Summary)
		}
	}
	if d, _ := q.Get(ctx, done); d.Status != jobs.StatusDone || time.Since(d.UpdatedAt) < time.Hour {
		t.Fatalf("other jobs are left alone: %+v", d.Summary)
	}
	if err := q.RetryMany(ctx, []string{f1}); !errors.As(err, &refused) || refused.Rows[0].Message != "job is pending, not failed" || refused.Error() != "1 job could not be retried; nothing was changed" {
		t.Fatalf("again: %v", err)
	}
	if err := q.RetryMany(ctx, nil); err != nil {
		t.Fatalf("empty: %v", err)
	}
	if err := q.RetryMany(ctx, []string{"not-a-uuid"}); err == nil || errors.As(err, &refused) {
		t.Fatalf("bad id: %v", err)
	}
	add("f0000000-0000-4000-8000-000000000006", "email.send", "failed", 1, old, old)
	add("f0000000-0000-4000-8000-000000000007", "email.send", "failed", 1, old, old)
	if err := q.RetryMany(ctx, []string{"f0000000-0000-4000-8000-000000000006,f0000000-0000-4000-8000-000000000007"}); err == nil || errors.As(err, &refused) {
		t.Fatalf("two ids in one: %v", err)
	}
	if d, _ := q.Get(ctx, "f0000000-0000-4000-8000-000000000006"); d.Status != jobs.StatusFailed {
		t.Fatalf("an id cannot smuggle others into the array: %+v", d.Summary)
	}
}
