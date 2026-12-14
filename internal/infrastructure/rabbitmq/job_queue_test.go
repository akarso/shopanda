package rabbitmq

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	amqp "github.com/rabbitmq/amqp091-go"
)

// fakeChannel records calls; Get returns queued bodies.
type fakeChannel struct {
	mu        sync.Mutex
	closed    bool
	declared  []string
	published []string // queue names
	acked     []uint64
	pending   [][]byte
	nextTag   uint64
}

func (c *fakeChannel) QueueDeclare(name string, _, _, _, _ bool, _ amqp.Table) (amqp.Queue, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return amqp.Queue{}, amqp.ErrClosed
	}
	c.declared = append(c.declared, name)
	return amqp.Queue{Name: name}, nil
}

func (c *fakeChannel) Publish(_, key string, _, _ bool, _ amqp.Publishing) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return amqp.ErrClosed
	}
	c.published = append(c.published, key)
	return nil
}

func (c *fakeChannel) Get(string, bool) (amqp.Delivery, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return amqp.Delivery{}, false, amqp.ErrClosed
	}
	if len(c.pending) == 0 {
		return amqp.Delivery{}, false, nil
	}
	body := c.pending[0]
	c.pending = c.pending[1:]
	c.nextTag++
	return amqp.Delivery{DeliveryTag: c.nextTag, Body: body}, true, nil
}

func (c *fakeChannel) Ack(tag uint64, _ bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return amqp.ErrClosed
	}
	c.acked = append(c.acked, tag)
	return nil
}

func (c *fakeChannel) Nack(uint64, bool, bool) error { return nil }

func (c *fakeChannel) IsClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

func (c *fakeChannel) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeChannel) counts() (declared, published, acked int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.declared), len(c.published), len(c.acked)
}

type fakeConn struct {
	ch *fakeChannel
}

func (c *fakeConn) Channel() (amqpChannel, error) { return c.ch, nil }
func (c *fakeConn) IsClosed() bool                { return c.ch.IsClosed() }
func (c *fakeConn) Close() error                  { return c.ch.Close() }

// fakeDialer hands out a new connection per dial unless err is set.
type fakeDialer struct {
	mu    sync.Mutex
	err   error
	conns []*fakeConn
}

func (d *fakeDialer) dial(context.Context) (amqpConn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.conns = append(d.conns, nil)
	if d.err != nil {
		return nil, d.err
	}
	c := &fakeConn{ch: &fakeChannel{}}
	d.conns[len(d.conns)-1] = c
	return c, nil
}

func (d *fakeDialer) setErr(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.err = err
}

func (d *fakeDialer) dials() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.conns)
}

func (d *fakeDialer) conn(i int) *fakeConn {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.conns[i]
}

type fakeLogger struct {
	mu     sync.Mutex
	events []string
}

func (l *fakeLogger) Info(event string, _ map[string]interface{}) { l.add(event) }
func (l *fakeLogger) Warn(event string, _ map[string]interface{}) { l.add(event) }

func (l *fakeLogger) add(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *fakeLogger) has(event string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.events {
		if e == event {
			return true
		}
	}
	return false
}

func newFakeQueue(t *testing.T) (*JobQueue, *fakeDialer, *fakeLogger) {
	t.Helper()
	d := &fakeDialer{}
	log := &fakeLogger{}
	q, err := newJobQueue(QueueConfig{QueuePrefix: "t", Logger: log}, d.dial)
	if err != nil {
		t.Fatalf("newJobQueue: %v", err)
	}
	return q, d, log
}

func newTestJob(t *testing.T, id string) jobs.Job {
	t.Helper()
	job, err := jobs.NewJob(id, "test", nil)
	if err != nil {
		t.Fatalf("NewJob: %v", err)
	}
	return job
}

func encodedJob(t *testing.T, id string) []byte {
	t.Helper()
	body, err := json.Marshal(toJobMessage(newTestJob(t, id)))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return body
}

func TestJobQueue_ReconnectsAfterChannelClosed(t *testing.T) {
	q, d, log := newFakeQueue(t)
	_ = d.conn(0).ch.Close()

	if err := q.Enqueue(context.Background(), newTestJob(t, "00000000-0000-0000-0000-000000000001")); err != nil {
		t.Fatalf("Enqueue after channel close: %v", err)
	}
	if got := d.dials(); got != 2 {
		t.Fatalf("dials = %d, want 2", got)
	}
	declared, published, _ := d.conn(1).ch.counts()
	if declared != 3 || published != 1 {
		t.Fatalf("new channel declared=%d published=%d, want 3 and 1", declared, published)
	}
	if !log.has("job_queue.rabbitmq.reconnected") {
		t.Fatal("missing job_queue.rabbitmq.reconnected log")
	}
}

func TestJobQueue_InflightFromOldChannelNotApplied(t *testing.T) {
	q, d, _ := newFakeQueue(t)
	ctx := context.Background()
	old := d.conn(0).ch
	old.pending = [][]byte{
		encodedJob(t, "00000000-0000-0000-0000-000000000001"),
		encodedJob(t, "00000000-0000-0000-0000-000000000002"),
	}
	first, err := q.Dequeue(ctx)
	if err != nil || first == nil {
		t.Fatalf("Dequeue: job=%v err=%v", first, err)
	}
	second, err := q.Dequeue(ctx)
	if err != nil || second == nil {
		t.Fatalf("Dequeue: job=%v err=%v", second, err)
	}

	_ = old.Close()
	if _, err := q.Dequeue(ctx); err != nil {
		t.Fatalf("Dequeue after close: %v", err)
	}

	if err := q.Complete(ctx, first.ID, first.Attempts); !errors.Is(err, jobs.ErrOutcomeNotApplied) {
		t.Fatalf("Complete = %v, want ErrOutcomeNotApplied", err)
	}
	if err := q.Fail(ctx, second.ID, second.Attempts, errors.New("boom")); !errors.Is(err, jobs.ErrOutcomeNotApplied) {
		t.Fatalf("Fail = %v, want ErrOutcomeNotApplied", err)
	}
	if _, published, acked := d.conn(1).ch.counts(); published != 0 || acked != 0 {
		t.Fatalf("new channel published=%d acked=%d, want 0 and 0", published, acked)
	}
}

func TestJobQueue_DialFailureSpacedOneSecond(t *testing.T) {
	q, d, log := newFakeQueue(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	q.now = func() time.Time { return now }
	dialErr := errors.New("connection refused")
	d.setErr(dialErr)
	_ = d.conn(0).ch.Close()
	job := newTestJob(t, "00000000-0000-0000-0000-000000000001")

	if err := q.Enqueue(ctx, job); !errors.Is(err, dialErr) {
		t.Fatalf("Enqueue = %v, want dial error", err)
	}
	if got := d.dials(); got != 2 {
		t.Fatalf("dials = %d, want 2", got)
	}
	if !log.has("job_queue.rabbitmq.reconnect_failed") {
		t.Fatal("missing job_queue.rabbitmq.reconnect_failed log")
	}

	d.setErr(nil)
	now = now.Add(999 * time.Millisecond)
	if err := q.Enqueue(ctx, job); !errors.Is(err, dialErr) {
		t.Fatalf("Enqueue within 1s = %v, want dial error", err)
	}
	if got := d.dials(); got != 2 {
		t.Fatalf("dials within 1s = %d, want 2", got)
	}

	now = now.Add(time.Millisecond)
	if err := q.Enqueue(ctx, job); err != nil {
		t.Fatalf("Enqueue after 1s: %v", err)
	}
	if got := d.dials(); got != 3 {
		t.Fatalf("dials after 1s = %d, want 3", got)
	}
}
