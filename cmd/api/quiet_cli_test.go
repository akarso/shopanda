package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/platform/config"
	"github.com/akarso/shopanda/internal/platform/logger"
)

func TestIsServiceCommand(t *testing.T) {
	for _, args := range [][]string{nil, {"serve"}, {"dev"}, {"worker"}, {"scheduler"}} {
		if !isServiceCommand(args) {
			t.Errorf("isServiceCommand(%q) = false, want true", args)
		}
	}
	for _, args := range [][]string{{"migrate"}, {"admin:create"}, {"config:export"}, {"admin"}} {
		if isServiceCommand(args) {
			t.Errorf("isServiceCommand(%q) = true, want false", args)
		}
	}
}

// The registry that finds plugin commands runs without a database, so the
// core/postgres-* plugins fail Init there. Those lines must not reach the
// operator for an unknown or core command.
func TestBootstrapPluginCLIRegistry_DoesNotLogPluginLifecycle(t *testing.T) {
	var buf bytes.Buffer
	log := logger.NewWithWriter(&buf, "info")
	cfg := &config.Config{}
	ran, err := runPluginCLICommand(cfg, log, func() (*pluginCLIRuntime, error) {
		return bootstrapPluginCLIRegistry(cfg, log)
	}, "admin", nil)
	if err != nil || ran {
		t.Fatalf("runPluginCLICommand = (%v, %v), want (false, nil)", ran, err)
	}
	if buf.Len() != 0 {
		t.Errorf("logged %q, want nothing", buf.String())
	}
}

// A usage error is not an admin action: it must fail before the database is
// opened and before an audit entry is written.
func TestRunAdminCommands_UsageErrorBeforeDatabase(t *testing.T) {
	cfg := &config.Config{} // no database: opening one would fail differently
	cases := []struct {
		name string
		run  func() error
	}{
		{"admin:create", func() error { return runAdminCreate(&bytes.Buffer{}, cfg, nil, nil) }},
		{"admin:disable", func() error { return runAdminDisable(&bytes.Buffer{}, cfg, nil, nil) }},
		{"admin:set-password", func() error { return runAdminSetPassword(&bytes.Buffer{}, cfg, nil, nil) }},
	}
	for _, tc := range cases {
		err := tc.run()
		if err == nil || !strings.Contains(err.Error(), tc.name+": --email is required") {
			t.Errorf("%s: error = %v, want the usage error", tc.name, err)
		}
	}
}
