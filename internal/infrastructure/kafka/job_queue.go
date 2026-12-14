package kafka

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/infrastructure/jobqueue"
	"github.com/segmentio/kafka-go"
)

var _ jobs.Queue = (*JobQueue)(nil)

const promoteBatchLimit = 100

// promoteInterval is the shortest time between two delay-topic passes.
const promoteInterval = 5 * time.Second

// messageReader is the part of *kafka.Reader the queue uses (test seam).
type messageReader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
}

// messageWriter is the part of *kafka.Writer the queue uses (test seam).
type messageWriter interface {
	WriteMessages(ctx context.Context, msgs ...kafka.Message) error
}

// JobQueue implements jobs.Queue using Kafka topics.
type JobQueue struct {
	mainWriter   messageWriter
	delayWriter  messageWriter
	failedWriter messageWriter
	mainReader   messageReader
	delayReader  messageReader

	mu       sync.Mutex
	inflight map[string]inflightEntry

	// promoteMu guards the delay-topic pass state below.
	promoteMu   sync.Mutex
	lastPromote time.Time
	held        *kafka.Message // fetched from the delay topic, not yet handled
}

type inflightEntry struct {
	msg kafka.Message
	job jobqueue.Message
}

// QueueConfig holds Kafka job queue connection settings.
type QueueConfig struct {
	Brokers     []string
	TopicPrefix string
	// Context cancels the initial broker dial. Nil means context.Background().
	Context context.Context
}

func isTopicExistsErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "Topic already exists") || strings.Contains(msg, "TOPIC_ALREADY_EXISTS")
}

// NewJobQueue connects to Kafka and prepares job topics.
func NewJobQueue(cfg QueueConfig) (*JobQueue, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("NewJobQueue: empty brokers")
	}
	prefix := strings.TrimSpace(cfg.TopicPrefix)
	if prefix == "" {
		prefix = "shopanda"
	}
	mainTopic := prefix + ".jobs"
	delayTopic := prefix + ".jobs.delay"
	failedTopic := prefix + ".jobs.failed"

	ctx := cfg.Context
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := kafka.DialContext(ctx, "tcp", cfg.Brokers[0])
	if err != nil {
		return nil, fmt.Errorf("NewJobQueue: dial: %w", err)
	}
	defer conn.Close()
	// Bound CreateTopics so a broker that accepts TCP then stalls cannot block Init.
	deadline := time.Now().Add(30 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	for _, topic := range []string{mainTopic, delayTopic, failedTopic} {
		if err := conn.CreateTopics(kafka.TopicConfig{
			Topic:             topic,
			NumPartitions:     1,
			ReplicationFactor: 1,
		}); err != nil && !isTopicExistsErr(err) {
			return nil, fmt.Errorf("NewJobQueue: create topic %q: %w", topic, err)
		}
	}
	_ = conn.SetDeadline(time.Time{})

	return &JobQueue{
		mainWriter: &kafka.Writer{
			Addr:     kafka.TCP(cfg.Brokers...),
			Topic:    mainTopic,
			Balancer: &kafka.LeastBytes{},
		},
		delayWriter: &kafka.Writer{
			Addr:     kafka.TCP(cfg.Brokers...),
			Topic:    delayTopic,
			Balancer: &kafka.LeastBytes{},
		},
		failedWriter: &kafka.Writer{
			Addr:     kafka.TCP(cfg.Brokers...),
			Topic:    failedTopic,
			Balancer: &kafka.LeastBytes{},
		},
		mainReader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:  cfg.Brokers,
			Topic:    mainTopic,
			GroupID:  prefix + ".worker",
			MinBytes: 1,
			MaxBytes: 10e6,
		}),
		delayReader: kafka.NewReader(kafka.ReaderConfig{
			Brokers:  cfg.Brokers,
			Topic:    delayTopic,
			GroupID:  prefix + ".delay",
			MinBytes: 1,
			MaxBytes: 10e6,
		}),
		inflight: make(map[string]inflightEntry),
	}, nil
}

func (q *JobQueue) publish(ctx context.Context, writer messageWriter, msg jobqueue.Message) error {
	body, err := jobqueue.Encode(msg)
	if err != nil {
		return err
	}
	if err := writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(msg.ID),
		Value: body,
	}); err != nil {
		return fmt.Errorf("job_queue: publish: %w", err)
	}
	return nil
}

func (q *JobQueue) quarantine(ctx context.Context, reader messageReader, msg kafka.Message) error {
	if err := q.failedWriter.WriteMessages(ctx, kafka.Message{Value: msg.Value}); err != nil {
		return fmt.Errorf("job_queue: quarantine: %w", err)
	}
	if err := reader.CommitMessages(ctx, msg); err != nil {
		return fmt.Errorf("job_queue: quarantine commit: %w", err)
	}
	return nil
}

// maybePromote runs a delay-topic pass at most once per promoteInterval.
func (q *JobQueue) maybePromote(ctx context.Context) error {
	q.promoteMu.Lock()
	defer q.promoteMu.Unlock()
	now := time.Now().UTC()
	if !q.lastPromote.IsZero() && now.Sub(q.lastPromote) < promoteInterval {
		return nil
	}
	q.lastPromote = now
	return q.promoteDelayed(ctx, now)
}

// promoteDelayed moves due jobs from the delay topic to the main topic.
// A not-due job is written back to the delay topic and then committed, so it
// is fetched again by a later pass. The pass stops at a job it already wrote
// back; that message is kept in q.held and handled first by the next pass.
// A message whose handling fails is kept the same way. Caller holds promoteMu.
func (q *JobQueue) promoteDelayed(ctx context.Context, now time.Time) error {
	seen := make(map[string]struct{})
	for i := 0; i < promoteBatchLimit; i++ {
		msg, ok, err := q.nextDelayed(ctx)
		if err != nil || !ok {
			return err
		}

		jm, err := jobqueue.Decode(msg.Value)
		if err != nil {
			if qErr := q.quarantine(ctx, q.delayReader, msg); qErr != nil {
				q.held = &msg
				return qErr
			}
			continue
		}

		if _, dup := seen[jm.ID]; dup {
			q.held = &msg
			return nil
		}

		target := q.mainWriter
		if jm.RunAt.After(now) {
			target = q.delayWriter
			seen[jm.ID] = struct{}{}
		}
		if err := target.WriteMessages(ctx, kafka.Message{
			Key:   []byte(jm.ID),
			Value: msg.Value,
		}); err != nil {
			q.held = &msg
			return fmt.Errorf("job_queue: promote publish: %w", err)
		}
		if err := q.delayReader.CommitMessages(ctx, msg); err != nil {
			q.held = &msg
			return fmt.Errorf("job_queue: promote commit: %w", err)
		}
	}
	return nil
}

// nextDelayed returns the held message, else fetches one. ok is false when
// the delay topic has nothing ready within the short fetch timeout.
func (q *JobQueue) nextDelayed(ctx context.Context) (kafka.Message, bool, error) {
	if q.held != nil {
		msg := *q.held
		q.held = nil
		return msg, true, nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	msg, err := q.delayReader.FetchMessage(fetchCtx)
	cancel()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return kafka.Message{}, false, nil
		}
		return kafka.Message{}, false, fmt.Errorf("job_queue: promote delayed: %w", err)
	}
	return msg, true, nil
}

// Enqueue inserts a new job into the queue.
func (q *JobQueue) Enqueue(ctx context.Context, job jobs.Job) error {
	msg := jobqueue.FromJob(job)
	if msg.Status == "" {
		msg.Status = jobs.StatusPending
	}
	if msg.MaxRetries == 0 {
		msg.MaxRetries = jobs.DefaultMaxRetries
	}
	writer := q.mainWriter
	if delay := time.Until(msg.RunAt); delay > 0 {
		writer = q.delayWriter
	}
	return q.publish(ctx, writer, msg)
}

// Dequeue atomically claims the next pending job.
func (q *JobQueue) Dequeue(ctx context.Context) (*jobs.Job, error) {
	if err := q.maybePromote(ctx); err != nil {
		return nil, err
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	msg, err := q.mainReader.FetchMessage(fetchCtx)
	cancel()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, nil
		}
		return nil, fmt.Errorf("job_queue: dequeue: %w", err)
	}

	jm, err := jobqueue.Decode(msg.Value)
	if err != nil {
		if qErr := q.quarantine(ctx, q.mainReader, msg); qErr != nil {
			return nil, qErr
		}
		return nil, err
	}

	now := time.Now().UTC()
	if jm.Status != jobs.StatusProcessing {
		jm.Status = jobs.StatusProcessing
		jm.Attempts++
		jm.UpdatedAt = now
	}
	encoded, err := jobqueue.Encode(jm)
	if err != nil {
		return nil, err
	}
	msg.Value = encoded

	q.mu.Lock()
	q.inflight[jm.ID] = inflightEntry{msg: msg, job: jm}
	q.mu.Unlock()

	job := jm.ToJob()
	return &job, nil
}

// takeInflight removes and returns the inflight entry when attempt matches.
// Missing/mismatched claims return ErrOutcomeNotApplied (not a hard error).
func (q *JobQueue) takeInflight(id string, attempt int) (inflightEntry, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.inflight[id]
	if !ok || entry.job.Attempts != attempt {
		return inflightEntry{}, fmt.Errorf("job_queue: %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	delete(q.inflight, id)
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
	if err := q.mainReader.CommitMessages(ctx, entry.msg); err != nil {
		q.restoreInflight(id, entry)
		return fmt.Errorf("job_queue: complete commit: %w", err)
	}
	return nil
}

// Fail re-queues a job for retry or marks it as permanently failed.
func (q *JobQueue) Fail(ctx context.Context, id string, attempt int, jobErr error) error {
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
		publishErr = q.publish(ctx, q.failedWriter, msg)
	} else {
		delay := jobqueue.RetryDelay(msg.Attempts - 1)
		msg.Status = jobs.StatusPending
		msg.RunAt = now.Add(delay)
		publishErr = q.publish(ctx, q.delayWriter, msg)
	}
	if publishErr != nil {
		q.restoreInflight(id, entry)
		return publishErr
	}

	if err := q.mainReader.CommitMessages(ctx, entry.msg); err != nil {
		q.restoreInflight(id, entry)
		return fmt.Errorf("job_queue: fail commit: %w", err)
	}
	return nil
}

// Requeue is unsupported on this broker-backed queue (no queryable processing row).
func (q *JobQueue) Requeue(context.Context, string, int, ...jobs.RequeueOption) error {
	return jobs.ErrRequeueUnsupported
}
