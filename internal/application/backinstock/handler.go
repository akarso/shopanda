package backinstock

import (
	"context"
	"fmt"

	"github.com/akarso/shopanda/internal/domain/inventory"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/platform/event"
	"github.com/akarso/shopanda/internal/platform/id"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// NotifyJobType sends back-in-stock emails. Payload product_id limits the
// run to one product; without it every ready subscription is sent (the
// scheduled scan, which also covers stock imports and ERP sync that
// publish no stock event).
const NotifyJobType = "inventory.back_in_stock.notify"

// NotifyHandler runs NotifyJobType on the worker.
type NotifyHandler struct {
	svc *Service
}

// NewNotifyHandler returns the job handler.
func NewNotifyHandler(svc *Service) *NotifyHandler {
	if svc == nil {
		panic("backinstock.NewNotifyHandler: nil service")
	}
	return &NotifyHandler{svc: svc}
}

// Type returns NotifyJobType.
func (h *NotifyHandler) Type() string { return NotifyJobType }

// Handle sends the ready emails. Idempotent: claimed subscriptions are not
// claimed again.
func (h *NotifyHandler) Handle(ctx context.Context, job jobs.Job) error {
	productID, _ := job.Payload["product_id"].(string)
	_, err := h.svc.NotifyReady(ctx, productID)
	return err
}

// WaitingCounter counts a product's open subscriptions.
type WaitingCounter interface {
	CountBackInStockWaiting(ctx context.Context, productID string) (inventory.BackInStockWaiting, error)
}

// StockSubscriber queues a notify job when stock changes for a product
// with confirmed subscriptions. It needs only the repository and the
// queue, so the worker process can register it on its own bus.
type StockSubscriber struct {
	repo  WaitingCounter
	queue jobs.Queue
	log   logger.Logger
}

// NewStockSubscriber returns the subscriber.
func NewStockSubscriber(repo WaitingCounter, queue jobs.Queue, log logger.Logger) *StockSubscriber {
	if repo == nil || queue == nil || log == nil {
		panic("backinstock.NewStockSubscriber: repo, queue and log are required")
	}
	return &StockSubscriber{repo: repo, queue: queue, log: log}
}

// Register listens to inventory.EventStockUpdated on bus.
func (s *StockSubscriber) Register(bus *event.Bus) {
	bus.OnAsync(inventory.EventStockUpdated, s.HandleStockUpdated)
}

// HandleStockUpdated queues a notify job for the product when someone is
// waiting. Admin edits, order cancel and reservation releases publish this
// event; imports and sync are covered by the scheduled scan.
func (s *StockSubscriber) HandleStockUpdated(ctx context.Context, evt event.Event) error {
	data, ok := evt.Data.(inventory.StockUpdatedData)
	if !ok {
		return fmt.Errorf("back_in_stock: unexpected event data type %T", evt.Data)
	}
	if data.ProductID == "" {
		return nil
	}
	w, err := s.repo.CountBackInStockWaiting(ctx, data.ProductID)
	if err != nil {
		return err
	}
	if w.Confirmed == 0 {
		return nil
	}
	enqueueNotify(ctx, s.queue, s.log, data.ProductID)
	return nil
}

// enqueueNotify asks the worker to send for one product ("" = all). Best
// effort: the scheduled scan sends anything this misses.
func enqueueNotify(ctx context.Context, q jobs.Queue, log logger.Logger, productID string) {
	payload := map[string]interface{}{}
	if productID != "" {
		payload["product_id"] = productID
	}
	job, err := jobs.NewJob(id.New(), NotifyJobType, payload)
	if err == nil {
		err = q.Enqueue(ctx, job)
	}
	if err != nil {
		log.Warn("back_in_stock.enqueue_notify_failed", map[string]interface{}{"product_id": productID, "error": err.Error()})
	}
}

// EnqueueScan queues one notify run over every product (scheduler).
func EnqueueScan(ctx context.Context, q jobs.Queue, log logger.Logger) {
	enqueueNotify(ctx, q, log, "")
}
