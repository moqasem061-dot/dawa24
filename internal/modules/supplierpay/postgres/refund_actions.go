package postgres

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"strconv"
)

func (r *JobsRepository) RefundAction(ctx context.Context, in supplierpay.RefundRequest) (*supplierpay.InvoiceWork, error) {
	if _, err := uuid.Parse(in.PublicID); err != nil || in.ActorUserID <= 0 {
		return nil, apperr.NotFound("refund")
	}
	if in.Action != "refunded" && in.Action != "disputed" {
		return nil, apperr.NotFound("refund")
	}
	if in.Action == "refunded" && in.SupplierOrgID <= 0 || in.Action == "disputed" && in.BuyerOrgID <= 0 {
		return nil, apperr.NotFound("refund")
	}
	var changed *supplierpay.InvoiceWork
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		work, err := scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+`WHERE i.public_id=$1
   AND (($2='refunded' AND i.supplier_org_id=$3)OR($2='disputed' AND i.buyer_org_id=$4 AND ($5::bigint IS NULL OR i.buyer_branch_id=$5)))`, in.PublicID, in.Action, in.SupplierOrgID, in.BuyerOrgID, in.BoundBranchID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("refund")
		}
		if err != nil {
			return err
		}
		if r.lockPayment != nil {
			if err := r.lockPayment(ctx, tx, work.Invoice); err != nil {
				return err
			}
		}
		work, err = scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+`WHERE i.id=$1 AND i.supplier_org_id=$2 FOR UPDATE OF i`, work.ID, work.SupplierOrgID))
		if err != nil {
			return err
		}
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM supplierpay.refunds WHERE invoice_id=$1 FOR UPDATE`, work.ID).Scan(&status); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("refund")
			}
			return err
		}
		source := supplierpay.SourceSupplier
		next := supplierpay.StatusRefunded
		if in.Action == "refunded" {
			if status == "refunded" && work.Status == supplierpay.StatusRefunded {
				return nil
			}
			if work.Status != supplierpay.StatusRefundDue || (status != "due" && status != "disputed") {
				return refundConflict()
			}
			if _, err := tx.Exec(ctx, `UPDATE supplierpay.refunds SET status='refunded',marked_at=now(),marked_by=$2,reference=NULLIF($3,'') WHERE invoice_id=$1`, work.ID, in.ActorUserID, in.Reference); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET status='refunded' WHERE id=$1 AND supplier_org_id=$2`, work.ID, work.SupplierOrgID); err != nil {
				return err
			}
		} else {
			if status == "disputed" {
				return nil
			}
			if status != "refunded" || work.Status != supplierpay.StatusRefunded {
				return refundConflict()
			}
			source = supplierpay.SourceBuyer
			if _, err := tx.Exec(ctx, `UPDATE supplierpay.refunds SET status='disputed',buyer_reported_at=now() WHERE invoice_id=$1`, work.ID); err != nil {
				return err
			}
		}
		if err := invoiceTransition(ctx, tx, invoiceChange{Changed: r.changed, ID: work.ID, OrgID: work.SupplierOrgID, ActorID: in.ActorUserID, From: string(work.Status), To: string(next), Source: source, Note: map[string]string{"refund_status": in.Action}}); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: work.SupplierOrgID, ActorUserID: in.ActorUserID, Action: "supplierpay.refund." + in.Action, EntityType: "supplierpay_refund", EntityID: strconv.FormatInt(work.ID, 10), Before: map[string]any{"status": status}, After: map[string]any{"status": in.Action, "reference": in.Reference}}); err != nil {
			return err
		}
		work.Status = next
		changed = work
		if r.syncPayment != nil {
			return r.syncPayment(ctx, tx, work.Invoice)
		}
		return nil
	})
	return changed, err
}

func refundConflict() error {
	return apperr.Conflict("supplierpay.refund.state_changed", "تغيرت حالة الاسترداد؛ أعد تحميل الصفحة. Refund state changed; reload the page.")
}
