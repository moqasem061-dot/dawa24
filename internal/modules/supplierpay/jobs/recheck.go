package jobs

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/riverqueue/river"
)

type RecheckWorker struct {
	river.WorkerDefaults[queue.SupplierPayRecheckArgs]
	svc *supplierpay.InvoiceService
}

func NewRecheckWorker(svc *supplierpay.InvoiceService) *RecheckWorker {
	return &RecheckWorker{svc: svc}
}
func (w *RecheckWorker) Work(ctx context.Context, _ *river.Job[queue.SupplierPayRecheckArgs]) error {
	return w.svc.RecheckDue(ctx)
}
