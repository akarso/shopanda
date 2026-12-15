package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeI18nFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunI18nExtractAndCheck(t *testing.T) {
	root := t.TempDir()
	writeI18nFiles(t, root, map[string]string{
		"tpl/home.html": `{{ t "Welcome" }}{{ tn "{count} item" .N }}{{ t .X }}`,
		"js/a.js":       `t('Show password')`,
		"out/en.yaml":   "language: en\nmessages:\n  \"Welcome\": \"Welcome!\"\n  \"Old\": \"Old\"\n",
	})
	out := filepath.Join(root, "out", "en.yaml")
	var buf bytes.Buffer
	err := runI18n(&buf, []string{"extract", "-templates", filepath.Join(root, "tpl"), "-js", filepath.Join(root, "js"), "-go", "", "-out", out})
	if err != nil {
		t.Fatalf("extract: %v\n%s", err, buf.String())
	}
	report := buf.String()
	for _, want := range []string{"3 msgids", "2 added", "1 removed", "not a quoted string", `fill in the plural forms: "{count} item"`} {
		if !strings.Contains(report, want) {
			t.Errorf("report missing %q:\n%s", want, report)
		}
	}
	data, _ := os.ReadFile(out)
	for _, want := range []string{`"Welcome": "Welcome!"`, `"Show password": "Show password"`, `one: "{count} item"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("en.yaml missing %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), `"Old"`) {
		t.Errorf("unused msgid kept:\n%s", data)
	}

	pl := filepath.Join(root, "pl.yaml")
	writeI18nFiles(t, root, map[string]string{"pl.yaml": "language: pl\nmessages:\n  \"Welcome\": \"Witamy {name}\"\n"})
	buf.Reset()
	err = runI18n(&buf, []string{"check", "-source", out, pl})
	if err == nil {
		t.Fatalf("check: expected error\n%s", buf.String())
	}
	for _, want := range []string{`error: "Welcome": placeholder {name} is not in the msgid`, `warning: "Show password": missing translation`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("check output missing %q:\n%s", want, buf.String())
		}
	}

	writeI18nFiles(t, root, map[string]string{"pl.yaml": "language: pl\nmessages:\n  \"Welcome\": \"Witamy\"\n"})
	buf.Reset()
	if err := runI18n(&buf, []string{"check", "-source", out, pl}); err != nil {
		t.Fatalf("warnings only: %v\n%s", err, buf.String())
	}
	if err := runI18n(&buf, []string{"check", "-strict", "-source", out, pl}); err == nil {
		t.Fatal("-strict with warnings: expected error")
	}
}

func TestRunI18nUsage(t *testing.T) {
	var buf bytes.Buffer
	if err := runI18n(&buf, nil); err == nil {
		t.Fatal("no subcommand: expected error")
	}
	if err := runI18n(&buf, []string{"check"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("check without pack: %v", err)
	}
}
