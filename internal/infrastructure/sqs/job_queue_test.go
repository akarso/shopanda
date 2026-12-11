package sqs

import (
	"context"
	"errors"
	"io"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/infrastructure/jobqueue"
	"github.com/akarso/shopanda/internal/platform/logger"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

const (
	testQueueURL  = "https://sqs.test/jobs"
	testFailedURL = "https://sqs.test/jobs-failed"
)

// fakeClient records calls and serves queued ReceiveMessage results.
type fakeClient struct {
	mu         sync.Mutex
	receive    []types.Message
	sent       []*sqs.SendMessageInput
	deleted    []string
	visibility []*sqs.ChangeMessageVisibilityInput
}

func (f *fakeClient) ReceiveMessage(_ context.Context, in *sqs.ReceiveMessageInput, _ ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.receive) == 0 {
		return &sqs.ReceiveMessageOutput{}, nil
	}
	asked := false
	for _, n := range in.MessageSystemAttributeNames {
		if n == types.MessageSystemAttributeNameApproximateReceiveCount {
			asked = true
		}
	}
	m := f.receive[0]
	f.receive = f.receive[1:]
	if !asked {
		m.Attributes = nil
	}
	return &sqs.ReceiveMessageOutput{Messages: []types.Message{m}}, nil
}

func (f *fakeClient) SendMessage(_ context.Context, in *sqs.SendMessageInput, _ ...func(*sqs.Options)) (*sqs.SendMessageOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, in)
	return &sqs.SendMessageOutput{}, nil
}

func (f *fakeClient) DeleteMessage(_ context.Context, in *sqs.DeleteMessageInput, _ ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, aws.ToString(in.ReceiptHandle))
	return &sqs.DeleteMessageOutput{}, nil
}

func (f *fakeClient) ChangeMessageVisibility(_ context.Context, in *sqs.ChangeMessageVisibilityInput, _ ...func(*sqs.Options)) (*sqs.ChangeMessageVisibilityOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.visibility = append(f.visibility, in)
	return &sqs.ChangeMessageVisibilityOutput{}, nil
}

func (f *fakeClient) visibilityCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.visibility)
}

func newTestQueue(t *testing.T, client *fakeClient, beat time.Duration) *JobQueue {
	t.Helper()
	q := newJobQueue(client, QueueConfig{
		QueueURL:       testQueueURL,
		FailedQueueURL: testFailedURL,
		Logger:         logger.NewWithWriter(io.Discard, "error"),
	})
	if beat > 0 {
		q.heartbeatEvery = beat
	}
	t.Cleanup(func() { _ = q.Close() })
	return q
}

func testMessage(t *testing.T, msg jobqueue.Message, receiptHandle string, receiveCount int) types.Message {
	t.Helper()
	body, err := jobqueue.Encode(msg)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return types.Message{
		MessageId:     aws.String("msg-" + receiptHandle),
		ReceiptHandle: aws.String(receiptHandle),
		Body:          aws.String(string(body)),
		Attributes: map[string]string{
			string(types.MessageSystemAttributeNameApproximateReceiveCount): strconv.Itoa(receiveCount),
		},
	}
}

func readyJob(id string, attempts, maxRetries int) jobqueue.Message {
	now := time.Now().UTC().Add(-time.Second)
	return jobqueue.Message{
		ID:         id,
		Type:       "test.job",
		Status:     jobs.StatusPending,
		Attempts:   attempts,
		MaxRetries: maxRetries,
		RunAt:      now,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
}

func TestDequeue_AttemptIncludesReceiveCount(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{testMessage(t, readyJob("job-1", 0, 3), "rh-1", 3)}
	q := newTestQueue(t, client, 0)

	job, err := q.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	if job == nil {
		t.Fatal("Dequeue returned no job")
	}
	if job.Attempts != 3 {
		t.Fatalf("claim attempt = %d, want 3 (stored 0 + receive count 3)", job.Attempts)
	}

	if err := q.Fail(context.Background(), job.ID, job.Attempts, errors.New("boom")); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.sent) != 1 || aws.ToString(client.sent[0].QueueUrl) != testFailedURL {
		t.Fatalf("Fail at max_retries must publish to the failed queue, sent=%d", len(client.sent))
	}
	got, err := jobqueue.Decode([]byte(aws.ToString(client.sent[0].MessageBody)))
	if err != nil {
		t.Fatalf("decode failed-queue body: %v", err)
	}
	if got.Status != jobs.StatusFailed || got.Attempts != 3 {
		t.Fatalf("failed-queue job status=%s attempts=%d, want failed/3", got.Status, got.Attempts)
	}
}

func TestDequeue_StoredAttemptsPlusReceiveCount(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{testMessage(t, readyJob("job-1", 2, 5), "rh-1", 1)}
	q := newTestQueue(t, client, 0)

	job, err := q.Dequeue(context.Background())
	if err != nil || job == nil {
		t.Fatalf("Dequeue: job=%v err=%v", job, err)
	}
	if job.Attempts != 3 {
		t.Fatalf("claim attempt = %d, want 3 (stored 2 + receive count 1)", job.Attempts)
	}
}

func TestDequeue_ReceiveCountPastMaxRetriesGoesToFailedQueue(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{testMessage(t, readyJob("job-1", 0, 3), "rh-1", 4)}
	q := newTestQueue(t, client, 0)

	job, err := q.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	if job != nil {
		t.Fatalf("job past max_retries must not run, got attempt %d", job.Attempts)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.sent) != 1 || aws.ToString(client.sent[0].QueueUrl) != testFailedURL {
		t.Fatalf("want one send to the failed queue, sent=%d", len(client.sent))
	}
	if len(client.deleted) != 1 || client.deleted[0] != "rh-1" {
		t.Fatalf("received copy must be deleted, deleted=%v", client.deleted)
	}
}

func TestDequeue_NotReadyResentWithDelayAndDeleted(t *testing.T) {
	client := &fakeClient{}
	notReady := readyJob("job-1", 0, 3)
	notReady.RunAt = time.Now().UTC().Add(2 * time.Minute)
	client.receive = []types.Message{testMessage(t, notReady, "rh-1", 1)}
	q := newTestQueue(t, client, 0)

	job, err := q.Dequeue(context.Background())
	if err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	if job != nil {
		t.Fatal("not-ready job must not be claimed")
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.visibility) != 0 {
		t.Fatalf("not-ready job must not change visibility, got %d calls", len(client.visibility))
	}
	if len(client.sent) != 1 {
		t.Fatalf("want one re-send, got %d", len(client.sent))
	}
	in := client.sent[0]
	if aws.ToString(in.QueueUrl) != testQueueURL {
		t.Fatalf("re-send queue = %s, want main queue", aws.ToString(in.QueueUrl))
	}
	if in.DelaySeconds < 110 || in.DelaySeconds > 120 {
		t.Fatalf("re-send DelaySeconds = %d, want ~120", in.DelaySeconds)
	}
	if len(client.deleted) != 1 || client.deleted[0] != "rh-1" {
		t.Fatalf("received copy must be deleted, deleted=%v", client.deleted)
	}
}

func TestDequeue_NotReadyBeyond900sResentWithMaxDelay(t *testing.T) {
	client := &fakeClient{}
	notReady := readyJob("job-1", 0, 3)
	notReady.RunAt = time.Now().UTC().Add(time.Hour)
	client.receive = []types.Message{testMessage(t, notReady, "rh-1", 1)}
	q := newTestQueue(t, client, 0)

	if _, err := q.Dequeue(context.Background()); err != nil {
		t.Fatalf("Dequeue: %v", err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.sent) != 1 || client.sent[0].DelaySeconds != maxSQSDelaySeconds {
		t.Fatalf("want one re-send with DelaySeconds=%d", maxSQSDelaySeconds)
	}
}

func TestHeartbeat_ExtendsWhileInFlightAndStopsOnComplete(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{testMessage(t, readyJob("job-1", 0, 3), "rh-1", 1)}
	q := newTestQueue(t, client, 10*time.Millisecond)

	job, err := q.Dequeue(context.Background())
	if err != nil || job == nil {
		t.Fatalf("Dequeue: job=%v err=%v", job, err)
	}
	claimCalls := client.visibilityCount()

	waitFor(t, func() bool { return client.visibilityCount() >= claimCalls+2 })
	client.mu.Lock()
	last := client.visibility[len(client.visibility)-1]
	client.mu.Unlock()
	if aws.ToString(last.ReceiptHandle) != "rh-1" || last.VisibilityTimeout != processingVisibilitySeconds {
		t.Fatalf("heartbeat extended rh=%s to %d s, want rh-1 to %d s",
			aws.ToString(last.ReceiptHandle), last.VisibilityTimeout, processingVisibilitySeconds)
	}

	if err := q.Complete(context.Background(), job.ID, job.Attempts); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	assertNoMoreBeats(t, client)
}

func TestHeartbeat_StopsOnFail(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{testMessage(t, readyJob("job-1", 0, 3), "rh-1", 1)}
	q := newTestQueue(t, client, 10*time.Millisecond)

	job, err := q.Dequeue(context.Background())
	if err != nil || job == nil {
		t.Fatalf("Dequeue: job=%v err=%v", job, err)
	}
	claimCalls := client.visibilityCount()
	waitFor(t, func() bool { return client.visibilityCount() > claimCalls })

	if err := q.Fail(context.Background(), job.ID, job.Attempts, errors.New("boom")); err != nil {
		t.Fatalf("Fail: %v", err)
	}
	assertNoMoreBeats(t, client)
}

func TestHeartbeat_StopsOnClose(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{testMessage(t, readyJob("job-1", 0, 3), "rh-1", 1)}
	q := newTestQueue(t, client, 10*time.Millisecond)

	job, err := q.Dequeue(context.Background())
	if err != nil || job == nil {
		t.Fatalf("Dequeue: job=%v err=%v", job, err)
	}
	claimCalls := client.visibilityCount()
	waitFor(t, func() bool { return client.visibilityCount() > claimCalls })

	if err := q.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	assertNoMoreBeats(t, client)

	if _, err := q.Dequeue(context.Background()); err == nil {
		t.Fatal("Dequeue after Close must fail")
	}
	// Complete after Close still deletes the message.
	if err := q.Complete(context.Background(), job.ID, job.Attempts); err != nil {
		t.Fatalf("Complete after Close: %v", err)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 2s")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func assertNoMoreBeats(t *testing.T, client *fakeClient) {
	t.Helper()
	// Complete/Fail/Close wait for the heartbeat goroutine to exit, so the
	// count is final at this point.
	after := client.visibilityCount()
	time.Sleep(50 * time.Millisecond)
	if got := client.visibilityCount(); got != after {
		t.Fatalf("heartbeat kept extending after stop: %d -> %d calls", after, got)
	}
}

func TestDequeue_SameInflightMessageKeepsRunningUnderNewHandle(t *testing.T) {
	client := &fakeClient{}
	first := testMessage(t, readyJob("job-1", 0, 3), "rh-1", 1)
	again := first
	again.ReceiptHandle = aws.String("rh-2")
	again.Attributes = map[string]string{
		string(types.MessageSystemAttributeNameApproximateReceiveCount): "2",
	}
	client.receive = []types.Message{first, again}
	q := newTestQueue(t, client, 0)

	job, err := q.Dequeue(context.Background())
	if err != nil || job == nil {
		t.Fatalf("Dequeue: job=%v err=%v", job, err)
	}
	if next, err := q.Dequeue(context.Background()); err != nil || next != nil {
		t.Fatalf("second Dequeue: job=%v err=%v, want nothing", next, err)
	}
	if err := q.Complete(context.Background(), job.ID, job.Attempts); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.sent) != 0 {
		t.Fatalf("same message must not be sent again, sent=%d", len(client.sent))
	}
	if len(client.deleted) != 1 || client.deleted[0] != "rh-2" {
		t.Fatalf("Complete must delete with the newest handle, deleted=%v", client.deleted)
	}
}

func TestDequeue_OtherMessageForInflightJobResentWithDelay(t *testing.T) {
	client := &fakeClient{}
	client.receive = []types.Message{
		testMessage(t, readyJob("job-1", 0, 3), "rh-1", 1),
		testMessage(t, readyJob("job-1", 0, 3), "rh-2", 1),
	}
	q := newTestQueue(t, client, 0)

	if job, err := q.Dequeue(context.Background()); err != nil || job == nil {
		t.Fatalf("Dequeue: job=%v err=%v", job, err)
	}
	if next, err := q.Dequeue(context.Background()); err != nil || next != nil {
		t.Fatalf("second Dequeue: job=%v err=%v, want nothing", next, err)
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.sent) != 1 || client.sent[0].DelaySeconds != duplicateDelaySeconds {
		t.Fatalf("duplicate must be re-sent with %d s delay, sent=%d", duplicateDelaySeconds, len(client.sent))
	}
	if len(client.deleted) != 1 || client.deleted[0] != "rh-2" {
		t.Fatalf("duplicate copy must be deleted, deleted=%v", client.deleted)
	}
}
