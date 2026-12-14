package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"sync"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	amqp "github.com/rabbitmq/amqp091-go"
)

var _ jobs.Queue = (*JobQueue)(nil)

const (
	queueBackoffBase   = 5 * time.Second
	queueBackoffMax    = 5 * time.Minute
	queueJitterRatio   = 0.25
	amqpConnectTimeout = 30 * time.Second // matches amqp.DefaultDial
	// reconnectMinInterval spaces redials after a closed connection/channel.
	reconnectMinInterval = time.Second
)

// JobQueue implements jobs.Queue using RabbitMQ durable queues.
//
// Delayed delivery uses a dead-letter delay queue: messages published with a TTL
// are routed to the main queue after expiration. Retries and RunAt scheduling
// use the same mechanism. Permanently failed jobs are published to a separate
// durable failed queue for observability.
type JobQueue struct {
	mainQueue   string
	delayQueue  string
	failedQueue string
	log         Logger

	// connMu guards the connection state below. A closed connection or
	// channel is replaced by channel() before the next operation.
	connMu   sync.Mutex
	conn     amqpConn
	ch       amqpChannel
	dial     dialFunc
	now      func() time.Time
	lastDial time.Time
	dialErr  error

	mu       sync.Mutex
	inflight map[string]inflightEntry
}

// inflightEntry keeps the channel the delivery came from: its tag is only
// valid there.
type inflightEntry struct {
	ch  amqpChannel
	tag uint64
	job jobMessage
}

// Logger is the optional structured logger for reconnect events. Nil is a no-op.
type Logger interface {
	Info(event string, fields map[string]interface{})
	Warn(event string, fields map[string]interface{})
}

// amqpChannel is the part of *amqp.Channel the queue uses (test seam).
type amqpChannel interface {
	QueueDeclare(name string, durable, autoDelete, exclusive, noWait bool, args amqp.Table) (amqp.Queue, error)
	Publish(exchange, key string, mandatory, immediate bool, msg amqp.Publishing) error
	Get(queue string, autoAck bool) (amqp.Delivery, bool, error)
	Ack(tag uint64, multiple bool) error
	Nack(tag uint64, multiple, requeue bool) error
	IsClosed() bool
	Close() error
}

// amqpConn is the part of *amqp.Connection the queue uses (test seam).
type amqpConn interface {
	Channel() (amqpChannel, error)
	IsClosed() bool
	Close() error
}

// dialFunc opens a new broker connection. ctx cancels the dial only.
type dialFunc func(ctx context.Context) (amqpConn, error)

// amqpConnection adapts *amqp.Connection to amqpConn.
type amqpConnection struct{ *amqp.Connection }

func (c amqpConnection) Channel() (amqpChannel, error) {
	ch, err := c.Connection.Channel()
	if err != nil {
		return nil, err
	}
	return ch, nil
}

// QueueConfig holds RabbitMQ job queue connection settings.
type QueueConfig struct {
	URL         string
	QueuePrefix string
	// Context cancels the initial connect only. It is not stored on the AMQP
	// connection (reconnects use context.Background() and DefaultDial with a
	// 30s timeout). Nil means context.Background().
	Context context.Context
	// Logger receives reconnect events. Nil disables them.
	Logger Logger
}

// NewJobQueue connects to RabbitMQ and declares durable job queues.
func NewJobQueue(cfg QueueConfig) (*JobQueue, error) {
	if cfg.URL == "" {
		return nil, fmt.Errorf("NewJobQueue: empty url")
	}
	return newJobQueue(cfg, func(ctx context.Context) (amqpConn, error) {
		conn, err := dialAMQP(cfg.URL, ctx)
		if err != nil {
			return nil, err
		}
		return amqpConnection{conn}, nil
	})
}

func newJobQueue(cfg QueueConfig, dial dialFunc) (*JobQueue, error) {
	prefix := cfg.QueuePrefix
	if prefix == "" {
		prefix = "shopanda"
	}
	q := &JobQueue{
		mainQueue:   prefix + ".jobs",
		delayQueue:  prefix + ".jobs.delay",
		failedQueue: prefix + ".jobs.failed",
		log:         cfg.Logger,
		dial:        dial,
		now:         time.Now,
		inflight:    make(map[string]inflightEntry),
	}
	conn, ch, err := q.connect(cfg.Context)
	if err != nil {
		return nil, fmt.Errorf("NewJobQueue: %w", err)
	}
	q.conn, q.ch = conn, ch
	return q, nil
}

// connect dials, opens a channel and declares the three job queues.
func (q *JobQueue) connect(ctx context.Context) (amqpConn, amqpChannel, error) {
	conn, err := q.dial(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, nil, fmt.Errorf("channel: %w", err)
	}
	delayArgs := amqp.Table{
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": q.mainQueue,
	}
	for _, spec := range []struct {
		name string
		args amqp.Table
	}{
		{q.mainQueue, nil},
		{q.delayQueue, delayArgs},
		{q.failedQueue, nil},
	} {
		if _, err := ch.QueueDeclare(spec.name, true, false, false, false, spec.args); err != nil {
			_ = ch.Close()
			_ = conn.Close()
			return nil, nil, fmt.Errorf("declare queue %q: %w", spec.name, err)
		}
	}
	return conn, ch, nil
}

// channel returns an open channel. When the connection or channel is closed
// it dials again (at most once per reconnectMinInterval), declares the queues
// and drops in-flight entries of the old channel: the broker requeues their
// unacked messages itself.
func (q *JobQueue) channel() (amqpChannel, error) {
	q.connMu.Lock()
	defer q.connMu.Unlock()
	if !q.conn.IsClosed() && !q.ch.IsClosed() {
		return q.ch, nil
	}
	now := q.now()
	if !q.lastDial.IsZero() && now.Sub(q.lastDial) < reconnectMinInterval {
		if q.dialErr != nil {
			return nil, q.dialErr
		}
		return nil, fmt.Errorf("job_queue: reconnect: %w", amqp.ErrClosed)
	}
	q.lastDial = now
	_ = q.ch.Close()
	_ = q.conn.Close()

	conn, ch, err := q.connect(context.Background())
	if err != nil {
		q.dialErr = fmt.Errorf("job_queue: reconnect: %w", err)
		if q.log != nil {
			q.log.Warn("job_queue.rabbitmq.reconnect_failed", map[string]interface{}{"error": err.Error()})
		}
		return nil, q.dialErr
	}
	q.conn, q.ch, q.dialErr = conn, ch, nil

	q.mu.Lock()
	dropped := len(q.inflight)
	q.inflight = make(map[string]inflightEntry)
	q.mu.Unlock()

	if q.log != nil {
		q.log.Info("job_queue.rabbitmq.reconnected", map[string]interface{}{"dropped_inflight": dropped})
	}
	return ch, nil
}

// dialAMQP connects with amqp.DefaultDial (30s TCP + handshake deadline) so a
// blackholed broker cannot stall forever. cancelCtx aborts the initial dial only;
// Config.Dial stays DefaultDial so reconnect after bootSignal.Stop still works.
func dialAMQP(url string, cancelCtx context.Context) (*amqp.Connection, error) {
	if cancelCtx == nil {
		cancelCtx = context.Background()
	}
	if err := cancelCtx.Err(); err != nil {
		return nil, err
	}
	type outcome struct {
		conn *amqp.Connection
		err  error
	}
	done := make(chan outcome, 1)
	go func() {
		conn, err := amqp.DialConfig(url, amqp.Config{
			Dial: amqp.DefaultDial(amqpConnectTimeout),
		})
		done <- outcome{conn, err}
	}()
	select {
	case <-cancelCtx.Done():
		go func() {
			if r := <-done; r.conn != nil {
				_ = r.conn.Close()
			}
		}()
		return nil, cancelCtx.Err()
	case r := <-done:
		return r.conn, r.err
	}
}

func (q *JobQueue) publishTo(ch amqpChannel, queue string, msg jobMessage, delay time.Duration) error {
	body, err := jsonMarshalJobMessage(msg)
	if err != nil {
		return err
	}
	pub := amqp.Publishing{
		ContentType:  "application/json",
		Body:         body,
		DeliveryMode: amqp.Persistent,
	}
	if delay > 0 {
		pub.Expiration = strconv.FormatInt(delay.Milliseconds(), 10)
	}
	if err := ch.Publish("", queue, false, false, pub); err != nil {
		return fmt.Errorf("job_queue: publish: %w", err)
	}
	return nil
}

// Enqueue inserts a new job into the queue.
func (q *JobQueue) Enqueue(ctx context.Context, job jobs.Job) error {
	_ = ctx
	msg := toJobMessage(job)
	if msg.Status == "" {
		msg.Status = jobs.StatusPending
	}
	if msg.MaxRetries == 0 {
		msg.MaxRetries = jobs.DefaultMaxRetries
	}
	ch, err := q.channel()
	if err != nil {
		return err
	}
	if delay := time.Until(msg.RunAt); delay > 0 {
		return q.publishTo(ch, q.delayQueue, msg, delay)
	}
	return q.publishTo(ch, q.mainQueue, msg, 0)
}

// Dequeue atomically claims the next pending job.
func (q *JobQueue) Dequeue(ctx context.Context) (*jobs.Job, error) {
	_ = ctx
	ch, err := q.channel()
	if err != nil {
		return nil, fmt.Errorf("job_queue: dequeue: %w", err)
	}
	delivery, ok, err := ch.Get(q.mainQueue, false)
	if err != nil {
		return nil, fmt.Errorf("job_queue: dequeue: %w", err)
	}
	if !ok {
		return nil, nil
	}

	msg, err := decodeJobMessageBytes(delivery.Body)
	if err != nil {
		_ = ch.Publish("", q.failedQueue, false, false, amqp.Publishing{
			ContentType:  "application/octet-stream",
			Body:         delivery.Body,
			DeliveryMode: amqp.Persistent,
		})
		_ = ch.Nack(delivery.DeliveryTag, false, false)
		return nil, err
	}

	msg.Status = jobs.StatusProcessing
	msg.Attempts++
	msg.UpdatedAt = time.Now().UTC()

	q.mu.Lock()
	q.inflight[msg.ID] = inflightEntry{ch: ch, tag: delivery.DeliveryTag, job: msg}
	q.mu.Unlock()

	job := msg.toJob()
	return &job, nil
}

// takeInflight removes and returns the inflight entry when attempt matches.
func (q *JobQueue) takeInflight(id string, attempt int) (inflightEntry, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.inflight[id]
	if !ok || entry.job.Attempts != attempt {
		return inflightEntry{}, fmt.Errorf("job_queue: %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	delete(q.inflight, id)
	if entry.ch.IsClosed() {
		// The broker requeues the delivery; it runs again (at-least-once).
		return inflightEntry{}, fmt.Errorf("job_queue: %s attempt %d: channel closed: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	return entry, nil
}

func (q *JobQueue) restoreInflight(id string, entry inflightEntry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.inflight[id]; !exists {
		q.inflight[id] = entry
	}
}

// Complete marks a job as done.
func (q *JobQueue) Complete(ctx context.Context, id string, attempt int) error {
	entry, err := q.takeInflight(id, attempt)
	if err != nil {
		return err
	}
	if err := entry.ch.Ack(entry.tag, false); err != nil {
		q.restoreInflight(id, entry)
		return fmt.Errorf("job_queue: complete ack: %w", err)
	}
	_ = ctx
	return nil
}

func queueRetryDelay(attempt int) time.Duration {
	delay := float64(queueBackoffBase) * math.Pow(2, float64(attempt))
	if delay > float64(queueBackoffMax) {
		delay = float64(queueBackoffMax)
	}
	jitter := delay * queueJitterRatio * (2*rand.Float64() - 1)
	return time.Duration(delay + jitter)
}

// Fail re-queues a job for retry or marks it as permanently failed.
func (q *JobQueue) Fail(ctx context.Context, id string, attempt int, jobErr error) error {
	_ = ctx
	entry, err := q.takeInflight(id, attempt)
	if err != nil {
		return err
	}

	msg := entry.job
	now := time.Now().UTC()
	msg.UpdatedAt = now
	if jobErr != nil {
		msg.LastError = jobErr.Error()
	}

	var publishErr error
	if msg.Attempts >= msg.MaxRetries {
		msg.Status = jobs.StatusFailed
		publishErr = q.publishTo(entry.ch, q.failedQueue, msg, 0)
	} else {
		delay := queueRetryDelay(msg.Attempts - 1)
		msg.Status = jobs.StatusPending
		msg.RunAt = now.Add(delay)
		publishErr = q.publishTo(entry.ch, q.delayQueue, msg, delay)
	}
	if publishErr != nil {
		q.restoreInflight(id, entry)
		return publishErr
	}

	if err := entry.ch.Ack(entry.tag, false); err != nil {
		q.restoreInflight(id, entry)
		return fmt.Errorf("job_queue: fail ack: %w", err)
	}
	return nil
}

// Requeue is unsupported on this broker-backed queue (no queryable processing row).
func (q *JobQueue) Requeue(context.Context, string, int, ...jobs.RequeueOption) error {
	return jobs.ErrRequeueUnsupported
}

func jsonMarshalJobMessage(msg jobMessage) ([]byte, error) {
	data, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("job_queue: marshal job %q: %w", msg.ID, err)
	}
	return data, nil
}

func decodeJobMessageBytes(data []byte) (jobMessage, error) {
	var msg jobMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		return jobMessage{}, fmt.Errorf("job_queue: unmarshal job: %w", err)
	}
	return msg, nil
}
