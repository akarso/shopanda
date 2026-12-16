package search

import "testing"

func TestParseRunGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort RunGridSort
		desc bool
		ok   bool
	}{
		{"", RunSortStartedAt, true, true},
		{"started_at", RunSortStartedAt, false, true},
		{"-finished_at", RunSortFinishedAt, true, true},
		{"status", RunSortStatus, false, true},
		{"-status", RunSortStatus, true, true},
		{"scope", "", false, false},
		{"-", "", false, false},
		{"--status", "", false, false},
	} {
		sort, desc, err := ParseRunGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseRunGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestValidRunScopeAndStatus(t *testing.T) {
	for _, s := range []string{RunScopeAll, RunScopeProducts} {
		if !ValidRunScope(s) {
			t.Errorf("scope %q should be valid", s)
		}
	}
	for _, s := range []string{"", "categories", "All"} {
		if ValidRunScope(s) {
			t.Errorf("scope %q should not be valid", s)
		}
	}
	for _, s := range []RunStatus{RunStatusProcessing, RunStatusCompleted, RunStatusFailed} {
		if !ValidRunStatus(s) {
			t.Errorf("status %q should be valid", s)
		}
	}
	for _, s := range []RunStatus{"", "done", "Failed"} {
		if ValidRunStatus(s) {
			t.Errorf("status %q should not be valid", s)
		}
	}
}
