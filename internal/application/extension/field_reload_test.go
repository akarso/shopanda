package extension_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	extensionapp "github.com/akarso/shopanda/internal/application/extension"
	domainext "github.com/akarso/shopanda/internal/domain/extension"
)

// sharedFieldRepo is one database shared by several processes: memFieldRepo
// behind a mutex, with a switch that makes ListActive fail.
type sharedFieldRepo struct {
	mu   sync.Mutex
	mem  *memFieldRepo
	fail atomic.Bool
}

func newSharedFieldRepo() *sharedFieldRepo {
	return &sharedFieldRepo{mem: newMemFieldRepo()}
}

func (s *sharedFieldRepo) Create(ctx context.Context, f domainext.ExtensionField) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Create(ctx, f)
}

func (s *sharedFieldRepo) Save(ctx context.Context, f domainext.ExtensionField) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Save(ctx, f)
}

func (s *sharedFieldRepo) FindByCode(ctx context.Context, code string) (domainext.ExtensionField, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.FindByCode(ctx, code)
}

func (s *sharedFieldRepo) ListActive(ctx context.Context, scope domainext.TargetType) ([]domainext.ExtensionField, error) {
	if s.fail.Load() {
		return nil, errors.New("db down")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.ListActive(ctx, scope)
}

func (s *sharedFieldRepo) SoftDelete(ctx context.Context, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.SoftDelete(ctx, code)
}

func (s *sharedFieldRepo) Retire(ctx context.Context, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mem.Retire(ctx, code)
}

// fieldWarnRecorder captures Warn events; RunReload logs from its own goroutine.
type fieldWarnRecorder struct {
	mu    sync.Mutex
	warns []string
}

func (r *fieldWarnRecorder) Info(string, map[string]interface{})         {}
func (r *fieldWarnRecorder) Error(string, error, map[string]interface{}) {}
func (r *fieldWarnRecorder) Warn(event string, _ map[string]interface{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.warns = append(r.warns, event)
}

func (r *fieldWarnRecorder) count(event string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, w := range r.warns {
		if w == event {
			n++
		}
	}
	return n
}

func runFieldReload(ctx context.Context, svc *extensionapp.FieldService, log *fieldWarnRecorder) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.RunReload(ctx, 5*time.Millisecond, log)
	}()
	return done
}

func waitForField(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// bootProcess mirrors serve/worker boot: plugin code fields first, then
// persisted definitions merged in.
func bootProcess(t *testing.T, repo domainext.FieldRepository, codeFields ...domainext.FieldDef) (*extensionapp.Registry, *extensionapp.FieldService) {
	t.Helper()
	reg := extensionapp.NewRegistry()
	for _, def := range codeFields {
		if err := reg.RegisterOwned(def, "acme"); err != nil {
			t.Fatalf("RegisterOwned %s: %v", def.Code, err)
		}
	}
	if err := reg.LoadPersisted(context.Background(), repo, nil); err != nil {
		t.Fatalf("LoadPersisted: %v", err)
	}
	return reg, extensionapp.NewFieldService(reg, repo)
}

func TestFieldService_RunReload_FollowsChangesFromOtherProcess(t *testing.T) {
	repo := newSharedFieldRepo()
	codeDef := serviceFieldDef("acme.code.field")
	codeDef.Label = "From plugin code"
	// Same code persisted with another definition: the code field must win.
	persistedTwin := serviceFieldDef("acme.code.field")
	persistedTwin.Label = "From database"
	persistedTwin.Visibility = domainext.VisibilityPrivate
	twin, err := domainext.NewExtensionField(persistedTwin)
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	if err := repo.Create(context.Background(), twin); err != nil {
		t.Fatalf("seed twin: %v", err)
	}

	_, svcA := bootProcess(t, repo)
	regB, svcB := bootProcess(t, repo, codeDef)

	ctx, cancel := context.WithCancel(context.Background())
	log := &fieldWarnRecorder{}
	done := runFieldReload(ctx, svcB, log)
	defer func() {
		cancel()
		<-done
	}()

	const code = "acme.reload.field"
	def := serviceFieldDef(code)
	if _, err := svcA.Create(context.Background(), def); err != nil {
		t.Fatalf("A Create: %v", err)
	}
	waitForField(t, "B registers the created field", func() bool {
		_, ok := regB.Get(code)
		return ok
	})

	def.Visibility = domainext.VisibilityPrivate
	def.Label = "Now private"
	if _, err := svcA.Update(context.Background(), code, def); err != nil {
		t.Fatalf("A Update: %v", err)
	}
	waitForField(t, "B replaces the changed field", func() bool {
		f, ok := regB.Get(code)
		return ok && f.Visibility == domainext.VisibilityPrivate && f.Label == "Now private"
	})
	for _, f := range regB.List(extensionapp.ListFilter{}) {
		if f.Code == code {
			t.Fatalf("private field %q still listed without IncludePrivate", code)
		}
	}

	if err := svcA.Delete(context.Background(), code); err != nil {
		t.Fatalf("A Delete: %v", err)
	}
	waitForField(t, "B removes the deleted field", func() bool {
		_, ok := regB.Get(code)
		return !ok
	})

	got, ok := regB.Get("acme.code.field")
	if !ok {
		t.Fatal("plugin code field removed by reload")
	}
	if got.Label != "From plugin code" || got.Visibility != domainext.VisibilityPublic {
		t.Fatalf("plugin code field replaced by persisted twin: %+v", got)
	}
	if owner := regB.Owner("acme.code.field"); owner != "acme" {
		t.Fatalf("plugin code field owner = %q, want acme", owner)
	}
	if n := log.count("extension.field_reload.failed"); n != 0 {
		t.Fatalf("unexpected reload failures: %d", n)
	}
}

func TestFieldService_RunReload_KeepsCodeFieldAbsentFromDatabase(t *testing.T) {
	repo := newSharedFieldRepo()
	reg, svc := bootProcess(t, repo, serviceFieldDef("acme.only.code"))

	ctx, cancel := context.WithCancel(context.Background())
	log := &fieldWarnRecorder{}
	done := runFieldReload(ctx, svc, log)
	// Let several ticks run against an empty database.
	time.Sleep(30 * time.Millisecond)
	cancel()
	<-done

	if _, ok := reg.Get("acme.only.code"); !ok {
		t.Fatal("plugin code field removed by reload")
	}
}

func TestFieldService_RunReload_RepoErrorKeepsRegistry(t *testing.T) {
	repo := newSharedFieldRepo()
	const code = "acme.kept.field"
	field, err := domainext.NewExtensionField(serviceFieldDef(code))
	if err != nil {
		t.Fatalf("NewExtensionField: %v", err)
	}
	if err := repo.Create(context.Background(), field); err != nil {
		t.Fatalf("seed: %v", err)
	}
	reg, svc := bootProcess(t, repo)
	if _, ok := reg.Get(code); !ok {
		t.Fatal("seeded field not loaded at boot")
	}

	// A successful reload would now drop the field; a failed one must not.
	repo.fail.Store(true)
	if err := repo.SoftDelete(context.Background(), code); err != nil {
		t.Fatalf("SoftDelete: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	log := &fieldWarnRecorder{}
	done := runFieldReload(ctx, svc, log)
	waitForField(t, "two failed reloads", func() bool {
		return log.count("extension.field_reload.failed") >= 2
	})
	cancel()
	<-done

	if _, ok := reg.Get(code); !ok {
		t.Fatal("failed reload removed a field")
	}
}

func TestFieldService_RunReload_ReturnsOnCancel(t *testing.T) {
	_, svc := bootProcess(t, newSharedFieldRepo())
	ctx, cancel := context.WithCancel(context.Background())
	done := runFieldReload(ctx, svc, &fieldWarnRecorder{})
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunReload did not return after cancel")
	}
}
