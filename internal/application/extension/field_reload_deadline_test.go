package extension_test

import (
	"context"
	"sync"
	"testing"
	"time"

	domainext "github.com/akarso/shopanda/internal/domain/extension"
)

// hangingFieldRepo is a hung database connection for reloads: ListActive
// blocks until its context is done once hang is closed.
type hangingFieldRepo struct {
	*sharedFieldRepo
	hang      chan struct{}
	entered   chan struct{}
	enterOnce sync.Once
}

func (h *hangingFieldRepo) ListActive(ctx context.Context, scope domainext.TargetType) ([]domainext.ExtensionField, error) {
	select {
	case <-h.hang:
	default:
		return h.sharedFieldRepo.ListActive(ctx, scope)
	}
	h.enterOnce.Do(func() { close(h.entered) })
	<-ctx.Done()
	return nil, ctx.Err()
}

// PR-1946: a reload read that hangs ends at the deadline (the interval),
// logs extension.field_reload.failed, keeps the registry and does not
// block a field write in the meantime.
func TestFieldService_RunReload_HungReadHasDeadline(t *testing.T) {
	const interval = 200 * time.Millisecond
	repo := &hangingFieldRepo{
		sharedFieldRepo: newSharedFieldRepo(),
		hang:            make(chan struct{}),
		entered:         make(chan struct{}),
	}
	const kept = "acme.kept.field"
	field, err := domainext.NewExtensionField(serviceFieldDef(kept))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	if err := repo.Create(context.Background(), field); err != nil {
		t.Fatalf("seed: %v", err)
	}
	reg, svc := bootProcess(t, repo)
	if _, ok := reg.Get(kept); !ok {
		t.Fatal("seeded field not loaded at boot")
	}
	close(repo.hang)

	log := &fieldWarnRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunReload(ctx, interval, log)
	}()
	t.Cleanup(func() { cancel(); <-done })

	select {
	case <-repo.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("reload never read the repository")
	}

	const created = "acme.created.field"
	start := time.Now()
	writeDone := make(chan error, 1)
	go func() {
		_, err := svc.Create(context.Background(), serviceFieldDef(created))
		writeDone <- err
	}()
	select {
	case err := <-writeDone:
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if took := time.Since(start); took > interval {
			t.Fatalf("Create took %v while a reload hung, want at most the deadline %v", took, interval)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Create blocked by a hung reload read for over 2s")
	}

	waitForField(t, "field_reload.failed warning after the deadline", func() bool {
		return log.count("extension.field_reload.failed") >= 1
	})
	if _, ok := reg.Get(kept); !ok {
		t.Fatal("timed-out reload removed a field")
	}
	if _, ok := reg.Get(created); !ok {
		t.Fatal("field created during the hung reload was lost")
	}
}

// staleFieldRepo returns the definitions read before release is closed, as
// a slow reload read that started before a local write would.
type staleFieldRepo struct {
	*sharedFieldRepo
	stale     bool
	snapshot  []domainext.ExtensionField
	entered   chan struct{}
	enterOnce sync.Once
	release   chan struct{}
}

func (s *staleFieldRepo) ListActive(ctx context.Context, scope domainext.TargetType) ([]domainext.ExtensionField, error) {
	if !s.stale {
		return s.sharedFieldRepo.ListActive(ctx, scope)
	}
	s.enterOnce.Do(func() { close(s.entered) })
	select {
	case <-s.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return s.snapshot, nil
}

// PR-1946: the reload reads outside the lock; a read that started before a
// local field write must not undo that write when it finishes.
func TestFieldService_RunReload_StaleReadDoesNotUndoLocalWrite(t *testing.T) {
	repo := &staleFieldRepo{
		sharedFieldRepo: newSharedFieldRepo(),
		entered:         make(chan struct{}),
		release:         make(chan struct{}),
	}
	reg, svc := bootProcess(t, repo)
	repo.stale = true // snapshot stays empty: taken before the Create below

	log := &fieldWarnRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunReload(ctx, time.Second, log)
	}()
	t.Cleanup(func() { cancel(); <-done })

	select {
	case <-repo.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("reload never read the repository")
	}
	const code = "acme.local.field"
	if _, err := svc.Create(context.Background(), serviceFieldDef(code)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	close(repo.release)
	time.Sleep(50 * time.Millisecond)

	if _, ok := reg.Get(code); !ok {
		t.Fatal("stale reload undid the local field create")
	}
}
