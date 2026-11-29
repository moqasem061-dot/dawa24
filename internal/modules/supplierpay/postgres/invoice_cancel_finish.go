package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"time"
)

func (r *JobsRepository) ApplyCancellation(ctx context.Context, in supplierpay.CancellationAnswer) (supplierpay.CancellationResult, error) {
	var result supplierpay.CancellationResult
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if r.lockPayment != nil {
			if err := r.lockPayment(ctx, tx, in.Work.Invoice); err != nil {
				return err
			}
		}
		work, err := scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+`WHERE i.id=$1 AND i.supplier_org_id=$2 FOR UPDATE OF i`, in.Work.ID, in.Work.SupplierOrgID))
		if err != nil {
			return err
		}
		result.Work = *work
		var amountReview bool
		if err := tx.QueryRow(ctx, `SELECT amount_review FROM supplierpay.invoices WHERE id=$1`, work.ID).Scan(&amountReview); err != nil {
			return err
		}
		if in.Paid && amountReview {
			return &supplierpay.InvoiceRetry{After: time.Minute}
		}
		if work.Status.IsFinal() || work.Status == supplierpay.StatusRefundDue {
			return nil
		}
		transition := func(to supplierpay.InvoiceStatus) error {
			from := work.Status
			_, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET status=$3,next_check_at=NULL,last_error_code=NULL,last_error_at=NULL,
    stryve_invoice_id=COALESCE(stryve_invoice_id,NULLIF($4,'')),
    paid_at=CASE WHEN $3='paid' THEN COALESCE(paid_at,$5) ELSE paid_at END,
    cancelled_at=CASE WHEN $3='cancelled' THEN $5 ELSE cancelled_at END WHERE id=$1 AND supplier_org_id=$2`, work.ID, work.SupplierOrgID, string(to), in.RemoteID, in.At)
			if err != nil {
				return err
			}
			if err := invoiceTransition(ctx, tx, invoiceChange{Changed: r.changed, ID: work.ID, OrgID: work.SupplierOrgID, ActorID: in.Request.ActorUserID, From: string(from), To: string(to), Source: in.Request.Source}); err != nil {
				return err
			}
			work.Status = to
			return nil
		}
		if in.Paid && work.Status == supplierpay.StatusPreparing {
			if err := transition(supplierpay.StatusAwaitingPayment); err != nil {
				return err
			}
		}
		if in.Paid && work.Status == supplierpay.StatusAwaitingPayment {
			if err := transition(supplierpay.StatusPaid); err != nil {
				return err
			}
			result.Paid = true
		}
		if work.Status == supplierpay.StatusPaid {
			reason := in.Request.Reason
			if reason != "returned" && reason != "rejected" {
				reason = "cancelled"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO supplierpay.refunds(invoice_id,amount,reason)VALUES($1,$2,$3)ON CONFLICT(invoice_id)DO NOTHING`, work.ID, work.Amount, reason); err != nil {
				return err
			}
			if err := transition(supplierpay.StatusRefundDue); err != nil {
				return err
			}
		} else {
			if err := transition(supplierpay.StatusCancelled); err != nil {
				return err
			}
		}
		result.Work = *work
		result.Changed = true
		if r.syncPayment != nil {
			return r.syncPayment(ctx, tx, work.Invoice)
		}
		return nil
	})
	return result, err
}
