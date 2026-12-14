package event_test

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// lockedBuffer is a goroutine-safe log sink for async handler tests.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// F15 / PR-1940: a panicking async handler must not kill the process; the
// event's other async handlers still run and the panic is logged.
func TestBus_AsyncHandlerPanic_RecoveredAndLogged(t *testing.T) {
	logs := &lockedBuffer{}
	bus := event.NewBus(logger.NewWithWriter(logs, "info"))

	ran := make(chan struct{})
	bus.OnAsync("thing.happened", func(context.Context, event.Event) error {
		panic("unexpected payload")
	})
	bus.OnAsync("thing.happened", func(context.Context, event.Event) error {
		close(ran)
		return nil
	})

	if err := bus.Publish(context.Background(), event.New("thing.happened", "test", nil)); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("second async handler did not run")
	}

	done := make(chan struct{})
	go func() {
		bus.Drain(time.Second)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Drain did not return after a handler panic")
	}

	out := logs.String()
	if !strings.Contains(out, "event.async_handler.panicked") {
		t.Fatalf("panic not logged; logs: %s", out)
	}
	if !strings.Contains(out, "unexpected payload") {
		t.Fatalf("panic value not logged; logs: %s", out)
	}
}
