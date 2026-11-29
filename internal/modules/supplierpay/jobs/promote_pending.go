// Package jobs holds the River workers of the supplierpay module.
package jobs

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
)

// PromotePendingWorker applies replacement credentials whose hold has ended and
// alerts the supplier's managers (every minute, from cmd/worker).
type PromotePendingWorker struct {
	river.WorkerDefaults[queue.SupplierPayPromotePendingArgs]
	svc *supplierpay.ConnectionService
	log *slog.Logger
}

// NewPromotePendingWorker builds the worker.
func NewPromotePendingWorker(svc *supplierpay.ConnectionService, log *slog.Logger) *PromotePendingWorker {
	return &PromotePendingWorker{svc: svc, log: log}
}

func (w *PromotePendingWorker) Work(ctx context.Context, _ *river.Job[queue.SupplierPayPromotePendingArgs]) error {
	n, err := w.svc.PromoteDue(ctx)
	if err != nil {
		w.log.ErrorContext(ctx, "supplierpay: promote pending failed", "error", err)
		return err
	}
	if n > 0 {
		w.log.InfoContext(ctx, "supplierpay: pending credentials applied", "count", n)
	}
	return nil
}
