package cron

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// recordingLogger keeps every Warn event so tests can assert on
// scheduler.minutes.skipped.
type recordingLogger struct {
	mu    sync.Mutex
	warns []loggedEvent
}

type loggedEvent struct {
	msg    string
	fields map[string]interface{}
}

func (*recordingLogger) Info(string, map[string]interface{})         {}
func (*recordingLogger) Error(string, error, map[string]interface{}) {}
func (l *recordingLogger) Warn(msg string, fields map[string]interface{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, loggedEvent{msg: msg, fields: fields})
}

func (l *recordingLogger) warnEvents() []loggedEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]loggedEvent(nil), l.warns...)
}

func counter(s *Scheduler, name, spec string) *atomic.Int32 {
	var n atomic.Int32
	s.Register(name, spec, func() { n.Add(1) })
	return &n
}

// F30: a clock step back inside the same minute must not run that minute
// again.
func TestScheduler_Tick_ClockStepBackDoesNotRefire(t *testing.T) {
	s := New(testLogger{})
	n := counter(s, "every-minute", "* * * * *")

	s.tick(time.Date(2026, 4, 7, 10, 0, 30, 0, time.UTC))
	s.tick(time.Date(2026, 4, 7, 10, 0, 10, 0, time.UTC))
	s.wg.Wait()

	if got := n.Load(); got != 1 {
		t.Fatalf("fires = %d, want 1", got)
	}
}

// A step back into an earlier minute is also a no-op.
func TestScheduler_Tick_EarlierMinuteIsNoop(t *testing.T) {
	s := New(testLogger{})
	n := counter(s, "every-minute", "* * * * *")

	s.tick(time.Date(2026, 4, 7, 10, 5, 0, 0, time.UTC))
	s.tick(time.Date(2026, 4, 7, 10, 3, 0, 0, time.UTC))
	s.wg.Wait()

	if got := n.Load(); got != 1 {
		t.Fatalf("fires = %d, want 1", got)
	}
}

// F30: a skipped minute is caught up on the next tick.
func TestScheduler_Tick_CatchesUpMissedMinute(t *testing.T) {
	s := New(testLogger{})
	n := counter(s, "at-02", "2 * * * *")

	s.tick(time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC))
	s.tick(time.Date(2026, 4, 7, 10, 3, 0, 0, time.UTC))
	s.wg.Wait()

	if got := n.Load(); got != 1 {
		t.Fatalf("fires = %d, want 1 (10:02 caught up)", got)
	}
}

// A gap longer than 5 minutes evaluates only the 5 most recent minutes and
// warns about the rest.
func TestScheduler_Tick_LongGapEvaluatesLastFiveMinutes(t *testing.T) {
	log := &recordingLogger{}
	s := New(log)
	old := counter(s, "at-10", "10 * * * *")    // 10:10, outside the window
	recent := counter(s, "at-16", "16 * * * *") // 10:16, first minute of the window
	now := counter(s, "at-20", "20 * * * *")    // 10:20, the current minute

	s.tick(time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC))
	s.tick(time.Date(2026, 4, 7, 10, 20, 0, 0, time.UTC))
	s.wg.Wait()

	if got := old.Load(); got != 0 {
		t.Errorf("at-10 fires = %d, want 0 (outside catch-up window)", got)
	}
	if got := recent.Load(); got != 1 {
		t.Errorf("at-16 fires = %d, want 1", got)
	}
	if got := now.Load(); got != 1 {
		t.Errorf("at-20 fires = %d, want 1", got)
	}

	warns := log.warnEvents()
	if len(warns) != 1 || warns[0].msg != "scheduler.minutes.skipped" {
		t.Fatalf("warns = %+v, want one scheduler.minutes.skipped", warns)
	}
	f := warns[0].fields
	if f["count"] != 15 {
		t.Errorf("count = %v, want 15 (10:01..10:15)", f["count"])
	}
	wantFrom := time.Date(2026, 4, 7, 10, 1, 0, 0, time.UTC)
	wantTo := time.Date(2026, 4, 7, 10, 15, 0, 0, time.UTC)
	if f["from"] != wantFrom || f["to"] != wantTo {
		t.Errorf("from/to = %v/%v, want %v/%v", f["from"], f["to"], wantFrom, wantTo)
	}
}

// A task matching several caught-up minutes fires once in that tick.
func TestScheduler_Tick_CatchUpFiresTaskOnce(t *testing.T) {
	s := New(testLogger{})
	n := counter(s, "every-minute", "* * * * *")

	s.tick(time.Date(2026, 4, 7, 10, 0, 0, 0, time.UTC))
	s.tick(time.Date(2026, 4, 7, 10, 4, 0, 0, time.UTC))
	s.wg.Wait()

	if got := n.Load(); got != 2 {
		t.Fatalf("fires = %d, want 2 (10:00, then once for 10:01..10:04)", got)
	}
}

// Start arms its timer from the injected clock and ticks the minute that
// clock reports.
func TestScheduler_Start_UsesInjectedClock(t *testing.T) {
	s := New(testLogger{})
	fired := make(chan struct{}, 1)
	s.Register("at-10-01", "1 10 * * *", func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	})
	base := time.Date(2026, 4, 7, 10, 0, 59, 900_000_000, time.UTC)
	start := time.Now()
	s.now = func() time.Time { return base.Add(time.Since(start)) }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Start(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
		s.Stop()
	}()

	select {
	case <-fired:
	case <-time.After(3 * time.Second):
		t.Fatal("task due at the injected clock's next minute did not fire")
	}
}
