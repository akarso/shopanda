package jobs

import "testing"

func TestParseGridSort(t *testing.T) {
	for _, tc := range []struct {
		in   string
		sort GridSort
		desc bool
		ok   bool
	}{
		{"", SortCreatedAt, true, true},
		{"created_at", SortCreatedAt, false, true},
		{"-created_at", SortCreatedAt, true, true},
		{"run_at", SortRunAt, false, true},
		{"-id", SortID, true, true},
		{"type", SortType, false, true},
		{"status", SortStatus, false, true},
		{"-attempts", SortAttempts, true, true},
		{"payload", "", false, false},
		{"-", "", false, false},
		{"--id", "", false, false},
	} {
		sort, desc, err := ParseGridSort(tc.in)
		if (err == nil) != tc.ok || sort != tc.sort || desc != tc.desc {
			t.Errorf("ParseGridSort(%q) = %q, %v, %v", tc.in, sort, desc, err)
		}
	}
}

func TestValidStatus(t *testing.T) {
	for _, s := range []Status{StatusPending, StatusProcessing, StatusDone, StatusFailed, StatusCancelled} {
		if !ValidStatus(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range []Status{"", "Failed", "running"} {
		if ValidStatus(s) {
			t.Errorf("%q should not be valid", s)
		}
	}
}

func TestBatchRefusedErrorText(t *testing.T) {
	if got := (&BatchRefusedError{Rows: []BatchRowError{{}}}).Error(); got != "1 job could not be retried; nothing was changed" {
		t.Error(got)
	}
	if got := (&BatchRefusedError{Rows: []BatchRowError{{}, {}}}).Error(); got != "2 jobs could not be retried; nothing was changed" {
		t.Error(got)
	}
}
