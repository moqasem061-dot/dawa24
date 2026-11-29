package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

func (r *JobsRepository) SwitchPayment(ctx context.Context, in supplierpay.SwitchPaymentRequest, change func(context.Context, pgx.Tx, supplierpay.Invoice) error) error {
	if _, err := uuid.Parse(in.PublicID); err != nil || in.BuyerOrgID <= 0 || in.ActorUserID <= 0 {
		return apperr.NotFound("invoice")
	}
	return r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// Discover only the owned target before taking the parent lock. All mutating
		// paths lock parent before invoice, including a concurrent status check.
		invoice, err := scanBuyerInvoice(tx.QueryRow(ctx, `SELECT `+buyerInvoiceColumns+` FROM supplierpay.invoices i
   WHERE i.public_id=$1 AND i.buyer_org_id=$2 AND ($3::bigint IS NULL OR i.buyer_branch_id=$3)`, in.PublicID, in.BuyerOrgID, in.BoundBranchID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("invoice")
		}
		if err != nil {
			return err
		}
		if invoice.Status != supplierpay.StatusNeedsConnection {
			return alternativeConflict()
		}
		if r.lockPayment == nil || change == nil {
			return alternativeConflict()
		}
		if err := r.lockPayment(ctx, tx, invoice.Invoice); err != nil {
			return err
		}
		invoice, err = scanBuyerInvoice(tx.QueryRow(ctx, `SELECT `+buyerInvoiceColumns+` FROM supplierpay.invoices i
   WHERE i.id=$1 AND i.buyer_org_id=$2 FOR UPDATE`, invoice.ID, in.BuyerOrgID))
		if err != nil {
			return err
		}
		if invoice.Status != supplierpay.StatusNeedsConnection || invoice.StryveInvoiceID != "" || invoice.CancelRequestedAt != nil {
			return alternativeConflict()
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET status='cancelled',next_check_at=NULL,updated_at=now() WHERE id=$1 AND buyer_org_id=$2`, invoice.ID, in.BuyerOrgID); err != nil {
			return err
		}
		if err := change(ctx, tx, invoice.Invoice); err != nil {
			return err
		}
		return invoiceTransition(ctx, tx, invoiceChange{Changed: r.changed, ID: invoice.ID, OrgID: invoice.SupplierOrgID, ActorID: in.ActorUserID, From: string(supplierpay.StatusNeedsConnection), To: string(supplierpay.StatusCancelled), Source: supplierpay.SourceBuyer})
	})
}

func alternativeConflict() error {
	return apperr.Conflict("supplierpay.alternative_unavailable", "لا يمكن تغيير طريقة سداد هذه الشحنة الآن. This shipment's payment method cannot be changed now.")
}
