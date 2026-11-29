package jobs

import (
	"context"
	"log/slog"

	"github.com/riverqueue/river"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
)

// PurgeCredentialsWorker destroys credentials nobody needs any more: retired
// versions, and every version of a disconnected connection, once no unpaid
// invoice depends on them.
type PurgeCredentialsWorker struct {
	river.WorkerDefaults[queue.SupplierPayPurgeCredentialsArgs]
	svc *supplierpay.ConnectionService
	log *slog.Logger
}

// NewPurgeCredentialsWorker builds the worker.
func NewPurgeCredentialsWorker(svc *supplierpay.ConnectionService, log *slog.Logger) *PurgeCredentialsWorker {
	return &PurgeCredentialsWorker{svc: svc, log: log}
}

func (w *PurgeCredentialsWorker) Work(ctx context.Context, _ *river.Job[queue.SupplierPayPurgeCredentialsArgs]) error {
	res, err := w.svc.PurgeCredentials(ctx)
	if err != nil {
		w.log.ErrorContext(ctx, "supplierpay: credential purge failed", "error", err)
		return err
	}
	if res.RetiredVersions+res.Disconnected > 0 {
		w.log.InfoContext(ctx, "supplierpay: credentials destroyed", "retired", res.RetiredVersions, "disconnected", res.Disconnected)
	}
	return nil
}
