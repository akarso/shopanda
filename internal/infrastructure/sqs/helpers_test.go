package sqs

import (
	"testing"
	"time"
)

func TestSQSDelaySecondsCapsBeforeCast(t *testing.T) {
	until := time.Now().Add(2000 * time.Hour)
	got := sqsDelaySeconds(until)
	if got != 900 {
		t.Fatalf("sqsDelaySeconds = %d, want 900", got)
	}
}
