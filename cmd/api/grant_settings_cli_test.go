package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/akarso/shopanda/internal/domain/download"
	"github.com/akarso/shopanda/internal/platform/logger"
)

func TestGrantSettingsIOCommands_AreDispatched(t *testing.T) {
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatalf("read main.go: %v", err)
	}
	body := string(src)
	for _, want := range []string{
		`case "import:downloadable-grant-settings":`,
		`return runImportDownloadableGrantSettings(cfg, log)`,
		`case "export:downloadable-grant-settings":`,
		`return runExportDownloadableGrantSettings(cfg, log)`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("main.go missing %s", want)
		}
	}
}

func TestGrantSettingsIOCommands_NeedAFile(t *testing.T) {
	orig := append([]string(nil), os.Args...)
	t.Cleanup(func() { os.Args = orig })
	log := logger.New("error")
	for _, cmd := range []struct {
		name string
		run  func() error
	}{
		{name: "import:downloadable-grant-settings", run: func() error { return runImportDownloadableGrantSettings(nil, log) }},
		{name: "export:downloadable-grant-settings", run: func() error { return runExportDownloadableGrantSettings(nil, log) }},
	} {
		os.Args = []string{"app", cmd.name}
		err := cmd.run()
		if err == nil || !strings.Contains(err.Error(), cmd.name) {
			t.Fatalf("%s err = %v", cmd.name, err)
		}
	}
}

func TestAuditGrantSettingsUpserts_NilDBDoesNotFail(t *testing.T) {
	log := &memLogger{}
	days := 30
	auditGrantSettingsUpserts(context.Background(), nil, log, []download.GrantSettings{{
		ProductID:     "p1",
		ExpiryDays:    &days,
		DownloadLimit: nil,
	}})
	if len(log.err) != 1 || log.err[0] != "cli.audit.repo_failed" {
		t.Fatalf("audit errors = %#v", log.err)
	}
}
