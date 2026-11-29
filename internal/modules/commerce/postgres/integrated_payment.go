package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
)

func (r *Repository) LockIntegratedPaymentOrder(ctx context.Context, tx pgx.Tx, orderID, buyerOrgID int64) error {
	var id int64
	return tx.QueryRow(ctx, `SELECT id FROM commerce.orders WHERE id=$1 AND organization_id=$2 AND payment_method='stryve' FOR UPDATE`, orderID, buyerOrgID).Scan(&id)
}

func (r *Repository) ActivePaymentShipmentIDs(ctx context.Context, tx pgx.Tx, orderID, buyerOrgID int64) ([]int64, error) {
	rows, err := tx.Query(ctx, `SELECT s.id FROM commerce.order_shipments s JOIN commerce.orders o ON o.id=s.order_id
		WHERE o.id=$1 AND o.organization_id=$2 AND o.payment_method='stryve' AND s.status<>'cancelled' ORDER BY s.id`, orderID, buyerOrgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

type IntegratedPaymentStatus struct {
	OrderID, BuyerOrgID int64
	Status              commerce.PaymentStatus
}

func (r *Repository) SetIntegratedPaymentStatus(ctx context.Context, tx pgx.Tx, in IntegratedPaymentStatus) error {
	_, err := tx.Exec(ctx, `UPDATE commerce.orders SET payment_status=$3,updated_at=now()
		WHERE id=$1 AND organization_id=$2 AND payment_method='stryve' AND payment_status IS DISTINCT FROM $3`, in.OrderID, in.BuyerOrgID, string(in.Status))
	return err
}
