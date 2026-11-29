package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

func (r *JobsRepository) ClaimCheck(ctx context.Context, request supplierpay.CheckRequest, now time.Time) (*supplierpay.InvoiceWork, error) {
	var work *supplierpay.InvoiceWork
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		w, err := scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+` WHERE i.id=$1 AND i.supplier_org_id=$2 FOR UPDATE OF i`, request.InvoiceID, request.SupplierOrgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if w.Status != supplierpay.StatusAwaitingPayment || w.StryveInvoiceID == "" || w.CancelRequestedAt != nil {
			return nil
		}
		if w.LastCheckedAt != nil && w.LastCheckedAt.After(now.Add(-time.Minute)) {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET last_checked_at=$3,next_check_at=$4 WHERE id=$1 AND supplier_org_id=$2`, w.ID, w.SupplierOrgID, now, now.Add(time.Minute)); err != nil {
			return err
		}
		work = w
		return nil
	})
	return work, err
}

func (r *JobsRepository) ApplyCheck(ctx context.Context, answer supplierpay.CheckAnswer) (bool, error) {
	changed := false
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if answer.Paid {
			if r.lockPayment != nil {
				if err := r.lockPayment(ctx, tx, answer.Invoice); err != nil {
					return err
				}
			}
			tag, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET status='paid',paid_at=$3,next_check_at=NULL,
				last_error_code=NULL,last_error_at=NULL WHERE id=$1 AND supplier_org_id=$2 AND status='awaiting_payment'
				AND stryve_invoice_id=$4 AND NOT amount_review`, answer.Invoice.ID, answer.Invoice.SupplierOrgID, answer.At, answer.Invoice.StryveInvoiceID)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if err := invoiceTransition(ctx, tx, invoiceChange{Changed: r.changed, ID: answer.Invoice.ID, OrgID: answer.Invoice.SupplierOrgID, ActorID: answer.Request.ActorUserID, From: "awaiting_payment", To: "paid", Source: answer.Request.Source}); err != nil {
				return err
			}
			if r.syncPayment != nil {
				if err := r.syncPayment(ctx, tx, answer.Invoice); err != nil {
					return err
				}
			}
			changed = true
			return nil
		}
		_, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET next_check_at=$3,last_error_code=NULLIF($4,''),
			last_error_at=CASE WHEN $4='' THEN NULL ELSE $5 END WHERE id=$1 AND supplier_org_id=$2 AND status='awaiting_payment'`, answer.Invoice.ID, answer.Invoice.SupplierOrgID, answer.NextCheckAt, answer.Code, answer.At)
		return err
	})
	return changed, err
}

func (r *JobsRepository) OrderInvoiceStatuses(ctx context.Context, tx pgx.Tx, invoice supplierpay.Invoice) (map[int64]supplierpay.InvoiceStatus, error) {
	// The paid-transition transaction aggregates only invoices for this buyer's order.
	rows, err := tx.Query(ctx, `SELECT shipment_id,status FROM supplierpay.invoices WHERE order_id=$1 AND buyer_org_id=$2 AND status<>'cancelled'`, invoice.OrderID, invoice.BuyerOrgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	states := map[int64]supplierpay.InvoiceStatus{}
	for rows.Next() {
		var id int64
		var status supplierpay.InvoiceStatus
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		states[id] = status
	}
	return states, rows.Err()
}

func (r *JobsRepository) DueChecks(ctx context.Context, now time.Time) ([]supplierpay.CheckRequest, error) {
	var requests []supplierpay.CheckRequest
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (
			SELECT id FROM supplierpay.invoices WHERE status='awaiting_payment' AND cancel_requested_at IS NULL AND next_check_at<=$1
			ORDER BY next_check_at FOR UPDATE SKIP LOCKED LIMIT 100)
			UPDATE supplierpay.invoices i SET next_check_at=$2 FROM due WHERE i.id=due.id RETURNING i.id,i.supplier_org_id`, now, now.Add(time.Minute))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var request supplierpay.CheckRequest
			if err := rows.Scan(&request.InvoiceID, &request.SupplierOrgID); err != nil {
				return err
			}
			requests = append(requests, request)
		}
		return rows.Err()
	})
	return requests, err
}
