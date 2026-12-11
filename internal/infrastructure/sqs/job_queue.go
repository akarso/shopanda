package sqs

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/infrastructure/jobqueue"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

var _ jobs.Queue = (*JobQueue)(nil)

const (
	maxSQSDelaySeconds          = 900
	processingVisibilitySeconds = int32(300)
	duplicateDelaySeconds       = int32(60)
	heartbeatInterval           = 60 * time.Second
	heartbeatCallTimeout        = 10 * time.Second
)

var errQueueClosed = errors.New("job_queue: closed")

// JobQueue implements jobs.Queue using Amazon SQS.
type JobQueue struct {
	client         sqsAPI
	queueURL       string
	failedQueueURL string

	mu       sync.Mutex
	inflight map[string]inflightEntry
	closed   bool

	heartbeatEvery time.Duration
	log            logger.Logger
}

// sqsAPI is the part of the SQS client the queue uses (test seam).
type sqsAPI interface {
	ReceiveMessage(ctx context.Context, in *sqs.ReceiveMessageInput, opts ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	SendMessage(ctx context.Context, in *sqs.SendMessageInput, opts ...func(*sqs.Options)) (*sqs.SendMessageOutput, error)
	DeleteMessage(ctx context.Context, in *sqs.DeleteMessageInput, opts ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
	ChangeMessageVisibility(ctx context.Context, in *sqs.ChangeMessageVisibilityInput, opts ...func(*sqs.Options)) (*sqs.ChangeMessageVisibilityOutput, error)
}

type inflightEntry struct {
	receiptHandle string
	messageID     string
	job           jobqueue.Message
	// stop ends the visibility heartbeat; done closes when it has exited.
	// Both are nil after Close.
	stop context.CancelFunc
	done chan struct{}
}

// QueueConfig holds SQS job queue connection settings.
type QueueConfig struct {
	QueueURL       string
	FailedQueueURL string
	Region         string
	// Logger receives heartbeat failures. Nil logs JSON to stdout.
	Logger logger.Logger
}

// NewJobQueue creates an SQS-backed job queue client.
func NewJobQueue(ctx context.Context, cfg QueueConfig) (*JobQueue, error) {
	if cfg.QueueURL == "" {
		return nil, fmt.Errorf("NewJobQueue: empty queue_url")
	}
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("NewJobQueue: load aws config: %w", err)
	}
	client := sqs.NewFromConfig(awsCfg)
	if _, err := client.GetQueueAttributes(ctx, &sqs.GetQueueAttributesInput{
		QueueUrl:       aws.String(cfg.QueueURL),
		AttributeNames: []types.QueueAttributeName{types.QueueAttributeNameQueueArn},
	}); err != nil {
		return nil, fmt.Errorf("NewJobQueue: verify queue: %w", err)
	}
	return newJobQueue(client, cfg), nil
}

func newJobQueue(client sqsAPI, cfg QueueConfig) *JobQueue {
	log := cfg.Logger
	if log == nil {
		log = logger.New("info")
	}
	return &JobQueue{
		client:         client,
		queueURL:       cfg.QueueURL,
		failedQueueURL: cfg.FailedQueueURL,
		inflight:       make(map[string]inflightEntry),
		heartbeatEvery: heartbeatInterval,
		log:            log,
	}
}

// Close stops every visibility heartbeat and refuses further Dequeue calls.
// Complete and Fail still work for jobs already claimed. Safe to call twice.
func (q *JobQueue) Close() error {
	q.mu.Lock()
	q.closed = true
	var stopping []inflightEntry
	for id, entry := range q.inflight {
		if entry.stop != nil {
			stopping = append(stopping, entry)
			entry.stop, entry.done = nil, nil
			q.inflight[id] = entry
		}
	}
	q.mu.Unlock()
	for _, entry := range stopping {
		entry.stop()
		<-entry.done
	}
	return nil
}

func sqsDelaySeconds(until time.Time) int32 {
	delay := time.Until(until)
	if delay <= 0 {
		return 0
	}
	seconds := math.Ceil(delay.Seconds())
	if seconds > maxSQSDelaySeconds {
		return maxSQSDelaySeconds
	}
	return int32(seconds)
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
	body, err := jobqueue.Encode(msg)
	if err != nil {
		return err
	}
	input := &sqs.SendMessageInput{
		QueueUrl:    aws.String(q.queueURL),
		MessageBody: aws.String(string(body)),
	}
	if delay := sqsDelaySeconds(msg.RunAt); delay > 0 {
		input.DelaySeconds = delay
	}
	if _, err := q.client.SendMessage(ctx, input); err != nil {
		return fmt.Errorf("job_queue: enqueue: %w", err)
	}
	return nil
}

// Dequeue atomically claims the next pending job.
//
// The claim attempt is the stored attempt count (earlier failures) plus the
// broker's receive count, so a job whose worker died still counts a try.
// While the job is in flight a heartbeat keeps the message hidden.
func (q *JobQueue) Dequeue(ctx context.Context) (*jobs.Job, error) {
	for {
		if q.isClosed() {
			return nil, errQueueClosed
		}
		out, err := q.client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:            aws.String(q.queueURL),
			MaxNumberOfMessages: 1,
			WaitTimeSeconds:     1,
			VisibilityTimeout:   30,
			MessageSystemAttributeNames: []types.MessageSystemAttributeName{
				types.MessageSystemAttributeNameApproximateReceiveCount,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("job_queue: dequeue: %w", err)
		}
		if len(out.Messages) == 0 {
			return nil, nil
		}

		raw := out.Messages[0]
		if raw.Body == nil || raw.ReceiptHandle == nil {
			continue
		}
		jm, err := jobqueue.Decode([]byte(*raw.Body))
		if err != nil {
			if q.failedQueueURL != "" {
				if _, sendErr := q.client.SendMessage(ctx, &sqs.SendMessageInput{
					QueueUrl:    aws.String(q.failedQueueURL),
					MessageBody: raw.Body,
				}); sendErr != nil {
					return nil, fmt.Errorf("job_queue: quarantine poison message: %w", sendErr)
				}
			} else {
				return nil, fmt.Errorf("job_queue: decode message: %w", err)
			}
			if err := q.deleteMessage(ctx, *raw.ReceiptHandle); err != nil {
				return nil, err
			}
			continue
		}

		// Not ready yet: send a delayed copy and drop this one. Changing
		// visibility instead would add receives that are not attempts.
		if remaining := time.Until(jm.RunAt); remaining > 0 {
			if err := q.resend(ctx, raw, sqsDelaySeconds(jm.RunAt)); err != nil {
				return nil, fmt.Errorf("job_queue: defer not-ready job: %w", err)
			}
			continue
		}

		if handled, err := q.handleInflightDuplicate(ctx, jm.ID, raw); handled || err != nil {
			if err != nil {
				return nil, err
			}
			continue
		}

		now := time.Now().UTC()
		jm.Status = jobs.StatusProcessing
		jm.Attempts += receiveCount(raw)
		jm.UpdatedAt = now

		if jm.MaxRetries > 0 && jm.Attempts > jm.MaxRetries {
			if err := q.failExhausted(ctx, jm, raw); err != nil {
				return nil, err
			}
			continue
		}

		if _, err := q.client.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
			QueueUrl:          aws.String(q.queueURL),
			ReceiptHandle:     raw.ReceiptHandle,
			VisibilityTimeout: processingVisibilitySeconds,
		}); err != nil {
			return nil, fmt.Errorf("job_queue: extend processing visibility: %w", err)
		}

		q.mu.Lock()
		q.inflight[jm.ID] = q.withHeartbeatLocked(jm.ID, inflightEntry{
			receiptHandle: *raw.ReceiptHandle,
			messageID:     aws.ToString(raw.MessageId),
			job:           jm,
		})
		q.mu.Unlock()

		job := jm.ToJob()
		return &job, nil
	}
}

// handleInflightDuplicate deals with a received message whose job is already
// in flight here. The same message (missed heartbeats) keeps running under the
// new receipt handle; another message for the job is sent again with a delay.
func (q *JobQueue) handleInflightDuplicate(ctx context.Context, id string, raw types.Message) (bool, error) {
	q.mu.Lock()
	entry, exists := q.inflight[id]
	sameMessage := exists && entry.messageID != "" && entry.messageID == aws.ToString(raw.MessageId)
	if sameMessage {
		entry.receiptHandle = *raw.ReceiptHandle
		q.inflight[id] = entry
	}
	q.mu.Unlock()
	if !exists {
		return false, nil
	}
	if sameMessage {
		if _, err := q.client.ChangeMessageVisibility(ctx, &sqs.ChangeMessageVisibilityInput{
			QueueUrl:          aws.String(q.queueURL),
			ReceiptHandle:     raw.ReceiptHandle,
			VisibilityTimeout: processingVisibilitySeconds,
		}); err != nil {
			return true, fmt.Errorf("job_queue: hide in-flight message: %w", err)
		}
		return true, nil
	}
	if err := q.resend(ctx, raw, duplicateDelaySeconds); err != nil {
		return true, fmt.Errorf("job_queue: defer duplicate inflight job: %w", err)
	}
	return true, nil
}

// failExhausted moves a job received more times than max_retries to the
// failed queue (or drops it when none is configured) without running it.
func (q *JobQueue) failExhausted(ctx context.Context, jm jobqueue.Message, raw types.Message) error {
	jm.Status = jobs.StatusFailed
	jm.LastError = fmt.Sprintf("attempt %d exceeds max_retries %d (worker stopped before finishing)", jm.Attempts, jm.MaxRetries)
	if q.failedQueueURL != "" {
		body, err := jobqueue.Encode(jm)
		if err != nil {
			return err
		}
		if _, err := q.client.SendMessage(ctx, &sqs.SendMessageInput{
			QueueUrl:    aws.String(q.failedQueueURL),
			MessageBody: aws.String(string(body)),
		}); err != nil {
			return fmt.Errorf("job_queue: publish exhausted job: %w", err)
		}
	}
	if err := q.deleteMessage(ctx, *raw.ReceiptHandle); err != nil {
		return err
	}
	q.log.Warn("job_queue.sqs.attempts_exhausted", map[string]interface{}{
		"job_id":      jm.ID,
		"job_type":    jm.Type,
		"attempt":     jm.Attempts,
		"max_retries": jm.MaxRetries,
	})
	return nil
}

// resend publishes the received body again with a delay, then deletes the
// received copy.
func (q *JobQueue) resend(ctx context.Context, raw types.Message, delaySeconds int32) error {
	input := &sqs.SendMessageInput{
		QueueUrl:    aws.String(q.queueURL),
		MessageBody: raw.Body,
	}
	if delaySeconds > 0 {
		input.DelaySeconds = delaySeconds
	}
	if _, err := q.client.SendMessage(ctx, input); err != nil {
		return err
	}
	return q.deleteMessage(ctx, *raw.ReceiptHandle)
}

// receiveCount reads ApproximateReceiveCount; missing or invalid counts as 1.
func receiveCount(m types.Message) int {
	n, err := strconv.Atoi(m.Attributes[string(types.MessageSystemAttributeNameApproximateReceiveCount)])
	if err != nil || n < 1 {
		return 1
	}
	return n
}

func (q *JobQueue) isClosed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.closed
}

// withHeartbeatLocked starts the visibility heartbeat for id unless the queue
// is closed. Caller holds q.mu.
func (q *JobQueue) withHeartbeatLocked(id string, entry inflightEntry) inflightEntry {
	entry.stop, entry.done = nil, nil
	if q.closed {
		return entry
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	entry.stop, entry.done = cancel, done
	go q.heartbeat(ctx, id, done)
	return entry
}

// heartbeat extends the message's visibility every heartbeatEvery until
// stopped. A failed extension is logged and tried again on the next beat.
func (q *JobQueue) heartbeat(ctx context.Context, id string, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(q.heartbeatEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		q.mu.Lock()
		entry, ok := q.inflight[id]
		q.mu.Unlock()
		if !ok || entry.done != done {
			return
		}
		callCtx, cancel := context.WithTimeout(ctx, heartbeatCallTimeout)
		_, err := q.client.ChangeMessageVisibility(callCtx, &sqs.ChangeMessageVisibilityInput{
			QueueUrl:          aws.String(q.queueURL),
			ReceiptHandle:     aws.String(entry.receiptHandle),
			VisibilityTimeout: processingVisibilitySeconds,
		})
		cancel()
		if err != nil && ctx.Err() == nil {
			q.log.Error("job_queue.sqs.visibility_extend_failed", err, map[string]interface{}{
				"job_id": id,
			})
		}
	}
}

func stopHeartbeat(entry inflightEntry) {
	if entry.stop == nil {
		return
	}
	entry.stop()
	<-entry.done
}

func (q *JobQueue) deleteMessage(ctx context.Context, receiptHandle string) error {
	_, err := q.client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(q.queueURL),
		ReceiptHandle: aws.String(receiptHandle),
	})
	if err != nil {
		return fmt.Errorf("job_queue: delete message: %w", err)
	}
	return nil
}

// takeInflight removes and returns the inflight entry when attempt matches,
// and stops its heartbeat.
func (q *JobQueue) takeInflight(id string, attempt int) (inflightEntry, error) {
	q.mu.Lock()
	entry, ok := q.inflight[id]
	if !ok || entry.job.Attempts != attempt {
		q.mu.Unlock()
		return inflightEntry{}, fmt.Errorf("job_queue: %s attempt %d: %w", id, attempt, jobs.ErrOutcomeNotApplied)
	}
	delete(q.inflight, id)
	q.mu.Unlock()
	stopHeartbeat(entry)
	return entry, nil
}

// restoreInflight puts an entry back after a failed outcome and restarts
// its heartbeat.
func (q *JobQueue) restoreInflight(id string, entry inflightEntry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, exists := q.inflight[id]; !exists {
		q.inflight[id] = q.withHeartbeatLocked(id, entry)
	}
}

// Complete marks a job as done.
func (q *JobQueue) Complete(ctx context.Context, id string, attempt int) error {
	entry, err := q.takeInflight(id, attempt)
	if err != nil {
		return err
	}
	if err := q.deleteMessage(ctx, entry.receiptHandle); err != nil {
		q.restoreInflight(id, entry)
		return err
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
		body, err := jobqueue.Encode(msg)
		if err != nil {
			q.restoreInflight(id, entry)
			return err
		}
		if q.failedQueueURL != "" {
			_, publishErr = q.client.SendMessage(ctx, &sqs.SendMessageInput{
				QueueUrl:    aws.String(q.failedQueueURL),
				MessageBody: aws.String(string(body)),
			})
		}
	} else {
		delay := jobqueue.RetryDelay(msg.Attempts - 1)
		msg.Status = jobs.StatusPending
		msg.RunAt = now.Add(delay)
		body, err := jobqueue.Encode(msg)
		if err != nil {
			q.restoreInflight(id, entry)
			return err
		}
		input := &sqs.SendMessageInput{
			QueueUrl:    aws.String(q.queueURL),
			MessageBody: aws.String(string(body)),
		}
		if delaySec := sqsDelaySeconds(msg.RunAt); delaySec > 0 {
			input.DelaySeconds = delaySec
		}
		_, publishErr = q.client.SendMessage(ctx, input)
	}
	if publishErr != nil {
		q.restoreInflight(id, entry)
		return fmt.Errorf("job_queue: fail publish: %w", publishErr)
	}

	if err := q.deleteMessage(ctx, entry.receiptHandle); err != nil {
		q.restoreInflight(id, entry)
		return err
	}
	return nil
}

// Requeue is unsupported on this broker-backed queue (no queryable processing row).
func (q *JobQueue) Requeue(context.Context, string, int, ...jobs.RequeueOption) error {
	return jobs.ErrRequeueUnsupported
}
