package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestIsHelpArg(t *testing.T) {
	for _, arg := range []string{"help", "--help", "-help", "-h"} {
		if !isHelpArg(arg) {
			t.Errorf("isHelpArg(%q) = false, want true", arg)
		}
	}
	for _, arg := range []string{"", "serve", "admin", "helpme"} {
		if isHelpArg(arg) {
			t.Errorf("isHelpArg(%q) = true, want false", arg)
		}
	}
}

// Help is what an operator runs when the binary refuses to start, so a config
// that does not load must still print core usage.
func TestRunHelp_PrintsCoreUsageWhenConfigFails(t *testing.T) {
	t.Chdir(t.TempDir()) // no config file here: Load fails

	var out, errOut bytes.Buffer
	runHelp(&out, &errOut)

	if !strings.Contains(out.String(), "Usage: app <command>") || !strings.Contains(out.String(), "admin:create") {
		t.Errorf("stdout = %q, want core usage", out.String())
	}
	if !strings.Contains(errOut.String(), "plugin commands not listed: load config:") {
		t.Errorf("stderr = %q, want the config error as the reason", errOut.String())
	}
}
