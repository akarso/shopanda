package runtime

import (
	"context"
	"time"

	"github.com/akarso/shopanda/internal/application/backinstock"
	"github.com/akarso/shopanda/internal/domain/jobs"
	"github.com/akarso/shopanda/internal/domain/scheduler"
	"github.com/akarso/shopanda/internal/platform/logger"
)

// RegisterBackInStock registers the back-in-stock scan (PR-1984). It sends
// alerts for products whose stock came back without a stock event (CSV
// stock import, ERP sync).
func RegisterBackInStock(jobQueue jobs.Queue, log logger.Logger, sched scheduler.Scheduler) {
	sched.Register("inventory.back_in_stock", "*/15 * * * *", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		backinstock.EnqueueScan(ctx, jobQueue, log)
	})
}
