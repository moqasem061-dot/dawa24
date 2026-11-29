package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

func (r *AdminRepository) FeedPayments(ctx context.Context, in supplierpay.FeedPaymentQuery) ([]supplierpay.FeedPayment, error) {
	if in.OrganizationID <= 0 || in.Direction != "sales" && in.Direction != "purchase" {
		return nil, errors.New("supplierpay: invalid payment feed scope")
	}
	if len(in.IDs) == 0 {
		return nil, nil
	}
	var payments []supplierpay.FeedPayment
	err := r.paymentReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT s.order_id,s.id,s.shipment_number,COALESCE(i.status,'not_open'),
   COALESCE(i.amount,s.total_amount),COALESCE(i.supplier_reference,''),i.paid_at,rf.amount,COALESCE(rf.status,'')
   FROM commerce.order_shipments s JOIN commerce.orders o ON o.id=s.order_id
   LEFT JOIN LATERAL(SELECT x.id,x.status,x.amount,x.supplier_reference,x.paid_at FROM supplierpay.invoices x
    WHERE x.shipment_id=s.id AND x.supplier_org_id=s.organization_id AND x.buyer_org_id=o.organization_id
    ORDER BY(x.status<>'cancelled')DESC,x.id DESC LIMIT 1)i ON true
   LEFT JOIN supplierpay.refunds rf ON rf.invoice_id=i.id
   WHERE COALESCE(s.payment_method_override,o.payment_method)='stryve'
    AND (($2='sales' AND s.organization_id=$1 AND s.id=ANY($3)) OR ($2='purchase' AND o.organization_id=$1 AND o.id=ANY($3)))
   ORDER BY s.order_id,s.id`, in.OrganizationID, in.Direction, in.IDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var payment supplierpay.FeedPayment
			if err := rows.Scan(&payment.OrderID, &payment.ShipmentID, &payment.ShipmentNumber, &payment.Status, &payment.Amount, &payment.InvoiceRef, &payment.PaidAt, &payment.RefundAmount, &payment.RefundStatus); err != nil {
				return err
			}
			payments = append(payments, payment)
		}
		return rows.Err()
	})
	return payments, err
}
