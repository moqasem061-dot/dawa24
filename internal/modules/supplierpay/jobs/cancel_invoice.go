package jobs

import (
	"context"
	"errors"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/riverqueue/river"
)

type CancelInvoiceWorker struct {
	river.WorkerDefaults[queue.SupplierPayCancelInvoiceArgs]
	svc *supplierpay.InvoiceService
}

func NewCancelInvoiceWorker(svc *supplierpay.InvoiceService) *CancelInvoiceWorker {
	return &CancelInvoiceWorker{svc: svc}
}
func (w *CancelInvoiceWorker) Work(ctx context.Context, job *river.Job[queue.SupplierPayCancelInvoiceArgs]) error {
	args := job.Args
	if args.InvoiceID <= 0 || args.SupplierOrgID <= 0 {
		return river.JobCancel(errors.New("supplierpay: invalid cancel target"))
	}
	err := w.svc.CancelInvoice(database.WithTenant(ctx, args.SupplierOrgID), supplierpay.CancelRequest{InvoiceID: args.InvoiceID, SupplierOrgID: args.SupplierOrgID, ActorUserID: args.ActorUserID, Reason: args.Reason, Source: args.Source})
	var retry *supplierpay.InvoiceRetry
	if errors.As(err, &retry) {
		return river.JobSnooze(retry.After)
	}
	return err
}
