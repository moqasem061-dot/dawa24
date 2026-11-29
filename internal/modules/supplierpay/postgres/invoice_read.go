package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

func (r *Repository) NeedsConnection(ctx context.Context, supplierOrgID, shipmentID int64) (bool, error) {
	var waiting bool
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM supplierpay.invoices WHERE supplier_org_id=$1 AND shipment_id=$2 AND status='needs_connection')`, supplierOrgID, shipmentID).Scan(&waiting)
	})
	return waiting, err
}

func (r *Repository) BuyerInvoice(ctx context.Context, buyerOrgID int64, publicID string) (*supplierpay.InvoiceWork, error) {
	if _, err := uuid.Parse(publicID); err != nil {
		return nil, nil
	}
	var work *supplierpay.InvoiceWork
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		w, err := scanBuyerInvoice(tx.QueryRow(ctx, `SELECT `+buyerInvoiceColumns+` FROM supplierpay.invoices i WHERE i.public_id=$1 AND i.buyer_org_id=$2`, publicID, buyerOrgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		work = w
		return err
	})
	return work, err
}

func (r *Repository) ConsumeReturn(ctx context.Context, lookup supplierpay.ReturnLookup) (*supplierpay.InvoiceWork, error) {
	_, replacement, err := supplierpay.NewReturnToken()
	if err != nil {
		return nil, err
	}
	var work *supplierpay.InvoiceWork
	err = r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		w, err := scanBuyerInvoice(tx.QueryRow(ctx, `SELECT `+buyerInvoiceColumns+` FROM supplierpay.invoices i WHERE i.return_token_hash=$1 AND i.buyer_org_id=$2
			AND ($3::bigint IS NULL OR i.buyer_branch_id=$3) FOR UPDATE OF i`, lookup.Hash, lookup.BuyerOrgID, lookup.BoundBranchID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET return_token_hash=$3 WHERE id=$1 AND buyer_org_id=$2`, w.ID, lookup.BuyerOrgID, replacement); err != nil {
			return err
		}
		work = w
		return nil
	})
	return work, err
}

func (r *Repository) BuyerOrderInvoices(ctx context.Context, buyerOrgID, orderID int64) ([]supplierpay.Invoice, error) {
	var invoices []supplierpay.Invoice
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT i.id,i.public_id::text,i.shipment_id,i.amount,i.status,i.paid_at,i.cancel_requested_at,
   COALESCE(rf.status,''),rf.amount,COALESCE(rf.reference,''),rf.marked_at
			FROM supplierpay.invoices i LEFT JOIN supplierpay.refunds rf ON rf.invoice_id=i.id
   WHERE i.order_id=$1 AND i.buyer_org_id=$2 AND i.status<>'cancelled' ORDER BY i.id`, orderID, buyerOrgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var invoice supplierpay.Invoice
			if err := rows.Scan(&invoice.ID, &invoice.PublicID, &invoice.ShipmentID, &invoice.Amount, &invoice.Status, &invoice.PaidAt, &invoice.CancelRequestedAt, &invoice.RefundStatus, &invoice.RefundAmount, &invoice.RefundReference, &invoice.RefundMarkedAt); err != nil {
				return err
			}
			invoices = append(invoices, invoice)
		}
		return rows.Err()
	})
	return invoices, err
}
