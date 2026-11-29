package jobs

import (
	"context"
	"errors"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/riverqueue/river"
)

type CheckInvoiceWorker struct {
	river.WorkerDefaults[queue.SupplierPayCheckInvoiceArgs]
	svc *supplierpay.InvoiceService
}

func NewCheckInvoiceWorker(svc *supplierpay.InvoiceService) *CheckInvoiceWorker {
	return &CheckInvoiceWorker{svc: svc}
}
func (w *CheckInvoiceWorker) Work(ctx context.Context, job *river.Job[queue.SupplierPayCheckInvoiceArgs]) error {
	if job.Args.InvoiceID <= 0 || job.Args.SupplierOrgID <= 0 {
		return river.JobCancel(errors.New("supplierpay: invalid check target"))
	}
	return w.svc.Check(ctx, supplierpay.CheckRequest{InvoiceID: job.Args.InvoiceID, SupplierOrgID: job.Args.SupplierOrgID, Source: supplierpay.SourceJob})
}
