package integration_test

import (
	"context"
	"io"
	"testing"
	"time"

	integrationApp "github.com/akarso/shopanda/internal/application/integration"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/extapi"
)

// F15 / PR-1940: a plugin EventJobID callback that panics must not kill the
// process; the job is not enqueued and the bus keeps working.
func TestRegisterSyncJobEventTriggers_EventJobIDPanic_NoCrashNoJob(t *testing.T) {
	log := logger.NewWithWriter(io.Discard, "error")
	bus := event.NewBus(log)
	queue := &memQueue{}
	app := &plugin.App{
		Logger:    log,
		Bus:       bus,
		Bootstrap: &plugin.Bootstrap{},
	}
	job := extapi.SyncJob{
		Name:    "export.order",
		Trigger: extapi.OnEvent("order.created"),
		Handler: func(context.Context, extapi.SyncJobContext) error { return nil },
		EventJobID: func(payload map[string]interface{}) string {
			_ = payload["order_id"].(int) // wrong type: panics
			return ""
		},
		EventJobIDSet: true,
	}
	if err := app.Integration("acme").RegisterSyncJob(job); err != nil {
		t.Fatalf("RegisterSyncJob: %v", err)
	}
	if err := integrationApp.RegisterSyncJobEventTriggers(app, bus, queue, log); err != nil {
		t.Fatalf("RegisterSyncJobEventTriggers: %v", err)
	}

	evt := event.Event{Name: "order.created", Data: map[string]interface{}{"order_id": "ord-1"}}
	if err := bus.Publish(context.Background(), evt); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	bus.Drain(2 * time.Second)
	if queue.len() != 0 {
		t.Fatalf("enqueued = %d, want 0", queue.len())
	}
}
