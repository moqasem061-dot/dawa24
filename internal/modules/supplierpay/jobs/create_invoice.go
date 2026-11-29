package jobs

import (
	"context"
	"errors"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/riverqueue/river"
)

type CreateInvoiceWorker struct {
	river.WorkerDefaults[queue.SupplierPayCreateInvoiceArgs]
	svc *supplierpay.InvoiceService
}

func NewCreateInvoiceWorker(svc *supplierpay.InvoiceService) *CreateInvoiceWorker {
	return &CreateInvoiceWorker{svc: svc}
}

func (w *CreateInvoiceWorker) Work(ctx context.Context, job *river.Job[queue.SupplierPayCreateInvoiceArgs]) error {
	if job.Args.SupplierOrgID <= 0 || job.Args.InvoiceID <= 0 {
		return river.JobCancel(errors.New("supplierpay: invalid create job identifiers"))
	}
	err := w.svc.CreateInvoice(database.WithTenant(ctx, job.Args.SupplierOrgID), job.Args)
	var retry *supplierpay.InvoiceRetry
	if errors.As(err, &retry) {
		return river.JobSnooze(retry.After)
	}
	return err
}
