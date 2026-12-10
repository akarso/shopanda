package kafka

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/infrastructure/jobqueue"
	"github.com/segmentio/kafka-go"
)

// fakeTopic is an in-memory single-partition topic.
type fakeTopic struct {
	mu        sync.Mutex
	msgs      []kafka.Message
	committed []int64
}

func (t *fakeTopic) append(m kafka.Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	m.Offset = int64(len(t.msgs))
	t.msgs = append(t.msgs, m)
}

func (t *fakeTopic) keys() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, 0, len(t.msgs))
	for _, m := range t.msgs {
		out = append(out, string(m.Key))
	}
	return out
}

func (t *fakeTopic) commits() []int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]int64(nil), t.committed...)
}

// fakeReader reads a fakeTopic in order, like kafka-go: a fetched message is
// not returned again by this reader, committed or not.
type fakeReader struct {
	t       *fakeTopic
	pos     int
	fetches int
}

func (r *fakeReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	r.t.mu.Lock()
	r.fetches++
	if r.pos < len(r.t.msgs) {
		m := r.t.msgs[r.pos]
		r.pos++
		r.t.mu.Unlock()
		return m, nil
	}
	r.t.mu.Unlock()
	<-ctx.Done()
	return kafka.Message{}, ctx.Err()
}

func (r *fakeReader) CommitMessages(_ context.Context, msgs ...kafka.Message) error {
	r.t.mu.Lock()
	defer r.t.mu.Unlock()
	for _, m := range msgs {
		r.t.committed = append(r.t.committed, m.Offset)
	}
	return nil
}

type fakeWriter struct {
	t   *fakeTopic
	err error
}

func (w *fakeWriter) WriteMessages(_ context.Context, msgs ...kafka.Message) error {
	if w.err != nil {
		return w.err
	}
	for _, m := range msgs {
		w.t.append(kafka.Message{Key: m.Key, Value: m.Value})
	}
	return nil
}

type testQueue struct {
	q                       *JobQueue
	main, delay, failed     *fakeTopic
	mainWriter, delayWriter *fakeWriter
	delayReader             *fakeReader
}

func newTestQueue() *testQueue {
	tq := &testQueue{main: &fakeTopic{}, delay: &fakeTopic{}, failed: &fakeTopic{}}
	tq.mainWriter = &fakeWriter{t: tq.main}
	tq.delayWriter = &fakeWriter{t: tq.delay}
	tq.delayReader = &fakeReader{t: tq.delay}
	tq.q = &JobQueue{
		mainWriter:   tq.mainWriter,
		delayWriter:  tq.delayWriter,
		failedWriter: &fakeWriter{t: tq.failed},
		mainReader:   &fakeReader{t: tq.main},
		delayReader:  tq.delayReader,
		inflight:     make(map[string]inflightEntry),
	}
	return tq
}

func delayedMsg(t *testing.T, id string, runAt time.Time) kafka.Message {
	t.Helper()
	body, err := jobqueue.Encode(jobqueue.Message{ID: id, Type: "test.job", Status: "pending", MaxRetries: 3, RunAt: runAt})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return kafka.Message{Key: []byte(id), Value: body}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalInts(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPromoteDelayed_NotDueIsWrittenBackAndPromotedLater(t *testing.T) {
	tq := newTestQueue()
	now := time.Now().UTC()
	tq.delay.append(delayedMsg(t, "A", now.Add(time.Hour)))
	tq.delay.append(delayedMsg(t, "B", now.Add(-time.Minute)))

	if err := tq.q.promoteDelayed(context.Background(), now); err != nil {
		t.Fatalf("pass 1: %v", err)
	}
	if got := tq.main.keys(); !equalStrings(got, []string{"B"}) {
		t.Fatalf("pass 1: main topic keys = %v, want [B]", got)
	}
	if got := tq.delay.keys(); !equalStrings(got, []string{"A", "B", "A"}) {
		t.Fatalf("pass 1: delay topic keys = %v, want [A B A] (A written back)", got)
	}
	if string(tq.delay.msgs[2].Value) != string(tq.delay.msgs[0].Value) {
		t.Fatalf("pass 1: written-back body differs from the original")
	}
	if got := tq.delay.commits(); !equalInts(got, []int64{0, 1}) {
		t.Fatalf("pass 1: delay commits = %v, want [0 1]", got)
	}

	if err := tq.q.promoteDelayed(context.Background(), now.Add(2*time.Hour)); err != nil {
		t.Fatalf("pass 2: %v", err)
	}
	if got := tq.main.keys(); !equalStrings(got, []string{"B", "A"}) {
		t.Fatalf("pass 2: main topic keys = %v, want [B A]", got)
	}
	if got := tq.delay.commits(); !equalInts(got, []int64{0, 1, 2}) {
		t.Fatalf("pass 2: delay commits = %v, want [0 1 2]", got)
	}
}

func TestPromoteDelayed_StopsAtMessageWrittenBackInPass(t *testing.T) {
	tq := newTestQueue()
	now := time.Now().UTC()
	tq.delay.append(delayedMsg(t, "A", now.Add(time.Hour)))

	if err := tq.q.promoteDelayed(context.Background(), now); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if got := tq.delay.keys(); !equalStrings(got, []string{"A", "A"}) {
		t.Fatalf("delay topic keys = %v, want [A A] (one write-back per pass)", got)
	}
	if tq.delayReader.fetches != 2 {
		t.Fatalf("delay fetches = %d, want 2 (stop at the written-back copy)", tq.delayReader.fetches)
	}
	if got := tq.main.keys(); len(got) != 0 {
		t.Fatalf("main topic keys = %v, want none", got)
	}
}

func TestDequeue_SecondCallWithinIntervalSkipsPromotion(t *testing.T) {
	tq := newTestQueue()
	now := time.Now().UTC()
	tq.delay.append(delayedMsg(t, "B", now.Add(-time.Minute)))

	job, err := tq.q.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("dequeue 1: %v", err)
	}
	if job == nil || job.ID != "B" {
		t.Fatalf("dequeue 1: job = %v, want B", job)
	}
	fetches := tq.delayReader.fetches

	tq.delay.append(delayedMsg(t, "C", now.Add(-time.Minute)))
	if _, err := tq.q.Dequeue(context.Background()); err != nil {
		t.Fatalf("dequeue 2: %v", err)
	}
	if tq.delayReader.fetches != fetches {
		t.Fatalf("dequeue 2 within %s ran a promote pass (delay fetches %d -> %d)", promoteInterval, fetches, tq.delayReader.fetches)
	}
	if got := tq.main.keys(); !equalStrings(got, []string{"B"}) {
		t.Fatalf("main topic keys = %v, want [B]", got)
	}
}

func TestPromoteDelayed_PublishFailureDoesNotCommit(t *testing.T) {
	writeErr := errors.New("broker down")

	t.Run("not due, write-back fails", func(t *testing.T) {
		tq := newTestQueue()
		now := time.Now().UTC()
		tq.delay.append(delayedMsg(t, "A", now.Add(time.Hour)))
		tq.delayWriter.err = writeErr

		if err := tq.q.promoteDelayed(context.Background(), now); !errors.Is(err, writeErr) {
			t.Fatalf("err = %v, want %v", err, writeErr)
		}
		if got := tq.delay.commits(); len(got) != 0 {
			t.Fatalf("delay commits = %v, want none", got)
		}

		// The fetched message is kept and handled by the next pass.
		tq.delayWriter.err = nil
		if err := tq.q.promoteDelayed(context.Background(), now); err != nil {
			t.Fatalf("retry pass: %v", err)
		}
		if got := tq.delay.commits(); len(got) == 0 || got[0] != 0 {
			t.Fatalf("retry pass: delay commits = %v, want first commit of offset 0", got)
		}
	})

	t.Run("due, promote fails", func(t *testing.T) {
		tq := newTestQueue()
		now := time.Now().UTC()
		tq.delay.append(delayedMsg(t, "B", now.Add(-time.Minute)))
		tq.mainWriter.err = writeErr

		if err := tq.q.promoteDelayed(context.Background(), now); !errors.Is(err, writeErr) {
			t.Fatalf("err = %v, want %v", err, writeErr)
		}
		if got := tq.delay.commits(); len(got) != 0 {
			t.Fatalf("delay commits = %v, want none", got)
		}

		tq.mainWriter.err = nil
		if err := tq.q.promoteDelayed(context.Background(), now); err != nil {
			t.Fatalf("retry pass: %v", err)
		}
		if got := tq.main.keys(); !equalStrings(got, []string{"B"}) {
			t.Fatalf("retry pass: main topic keys = %v, want [B]", got)
		}
		if got := tq.delay.commits(); !equalInts(got, []int64{0}) {
			t.Fatalf("retry pass: delay commits = %v, want [0]", got)
		}
	})
}
