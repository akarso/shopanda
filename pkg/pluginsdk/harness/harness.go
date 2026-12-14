package harness

import (
	"database/sql"
	"fmt"
	"io"

	"github.com/akarso/shopanda/internal/domain/media"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/akarso/shopanda/internal/platform/plugin"
	"github.com/akarso/shopanda/pkg/pluginsdk"
)

// Options configures minimal composition-root wiring for AdaptInit.
type Options struct {
	// CartPort binds when CapCart is satisfied; omit for MarkCapabilitySatisfied only.
	CartPort pluginsdk.CartPort
	// JobsPort binds when CapJobs is satisfied; nil installs a stub so
	// Host.Jobs() is non-nil (unlike CapCart mark-only).
	JobsPort pluginsdk.JobsPort
	// MediaStorage binds when CapMedia is satisfied; nil installs a stub so
	// Host.Media() is non-nil.
	MediaStorage media.Storage
	// PaymentsBackend binds when CapPayments is satisfied; nil installs a stub that
	// finds no payment, so Host.Payments() is non-nil.
	PaymentsBackend pluginsdk.PaymentsBackend
	// Satisfy lists capabilities to mark or bind before Init (typically CapCart).
	Satisfy []pluginsdk.Capability
	// DB sets App.Bootstrap.DB so Host.BootstrapDB() works when CapDB is
	// declared (e.g. from OpenIsolated). Nil leaves Bootstrap unset.
	DB *sql.DB
}

// Result is the public surface from AdaptInit. It deliberately does not expose
// *plugin.App so product plugin tests cannot reach core types through pkg/.
type Result struct {
	Host pluginsdk.Host
}

// AdaptInit boots pluginsdk.Adapt(p) against a minimal in-memory composition root
// and returns a Host scoped to the plugin name.
func AdaptInit(p pluginsdk.Plugin, opts Options) (Result, error) {
	if opts.PaymentsBackend == nil {
		opts.PaymentsBackend = harnessPaymentsStub{}
	}
	if p == nil {
		return Result{}, fmt.Errorf("pluginsdk/harness: plugin is nil")
	}
	log := logger.NewWithWriter(io.Discard, "error")
	app := &plugin.App{
		Logger: log,
		Bus:    event.NewBus(log),
	}
	if opts.DB != nil {
		app.Bootstrap = &plugin.Bootstrap{DB: opts.DB}
	}
	for _, cap := range opts.Satisfy {
		switch cap {
		case pluginsdk.CapCart:
			if opts.CartPort != nil {
				if err := app.BindCartPort(opts.CartPort); err != nil {
					return Result{}, err
				}
			} else {
				app.MarkCapabilitySatisfied(cap)
			}
		case pluginsdk.CapJobs:
			port := opts.JobsPort
			if port == nil {
				port = harnessJobsStub{}
			}
			if err := app.BindJobsPort(port); err != nil {
				return Result{}, err
			}
		case pluginsdk.CapPayments:
			if err := app.BindPaymentsPort(opts.PaymentsBackend); err != nil {
				return Result{}, err
			}
		case pluginsdk.CapMedia:
			st := opts.MediaStorage
			if st == nil {
				st = harnessMediaStub{}
			}
			if err := app.BindMediaStorage(st); err != nil {
				return Result{}, err
			}
		case pluginsdk.CapCatalog, pluginsdk.CapCatalogSeed, pluginsdk.CapOrders, pluginsdk.CapDB:
			app.MarkCapabilitySatisfied(cap)
		default:
			app.MarkCapabilitySatisfied(cap)
		}
	}
	bridged := pluginsdk.Adapt(p)
	if err := bridged.Init(app); err != nil {
		return Result{}, fmt.Errorf("pluginsdk/harness: Init: %w", err)
	}
	if err := app.AssertNeedsMet(); err != nil {
		return Result{}, err
	}
	return Result{Host: pluginsdk.AsHostFor(app, p.Name())}, nil
}
