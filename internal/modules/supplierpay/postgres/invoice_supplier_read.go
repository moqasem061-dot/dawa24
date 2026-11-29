package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

// SupplierInvoices deliberately has no buyer-number, credential, redirect or
// return-token columns. It is shared by supplier pages and their check action.
func (r *Repository) SupplierInvoices(ctx context.Context, supplierOrgID int64, shipmentIDs []int64) ([]supplierpay.Invoice, error) {
	var invoices []supplierpay.Invoice
	if len(shipmentIDs) == 0 {
		return invoices, nil
	}
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT ON(i.shipment_id) i.id,i.public_id::text,i.supplier_org_id,i.buyer_org_id,i.order_id,i.shipment_id,
   i.supplier_reference,COALESCE(i.stryve_invoice_id,''),i.amount,i.status,i.paid_at,i.cancel_requested_at,
   COALESCE(rf.status,''),rf.amount,COALESCE(rf.reference,''),rf.marked_at
   FROM supplierpay.invoices i LEFT JOIN supplierpay.refunds rf ON rf.invoice_id=i.id WHERE i.supplier_org_id=$1 AND i.shipment_id=ANY($2)
   ORDER BY i.shipment_id,(i.status<>'cancelled') DESC,i.id DESC`, supplierOrgID, shipmentIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var invoice supplierpay.Invoice
			if err := rows.Scan(&invoice.ID, &invoice.PublicID, &invoice.SupplierOrgID, &invoice.BuyerOrgID, &invoice.OrderID, &invoice.ShipmentID,
				&invoice.SupplierReference, &invoice.StryveInvoiceID, &invoice.Amount, &invoice.Status, &invoice.PaidAt, &invoice.CancelRequestedAt, &invoice.RefundStatus, &invoice.RefundAmount, &invoice.RefundReference, &invoice.RefundMarkedAt); err != nil {
				return err
			}
			invoices = append(invoices, invoice)
		}
		return rows.Err()
	})
	return invoices, err
}
