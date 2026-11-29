package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type PaymentChange struct{ OrderID, ShipmentID, SupplierOrgID, BuyerOrgID int64 }

// MarkPaymentChanged preserves acknowledgement history. A later acknowledgement
// moves acked_at beyond this marker; status strings retain their original meaning.
func (r *Repository) MarkPaymentChanged(ctx context.Context, tx pgx.Tx, in PaymentChange) error {
	_, err := tx.Exec(ctx, `UPDATE erp.order_imports SET payment_changed_at=clock_timestamp()
  WHERE order_id=$1 AND ((organization_id=$2 AND direction='sales' AND shipment_id=$3)
   OR (organization_id=$4 AND direction='purchase'))`, in.OrderID, in.SupplierOrgID, in.ShipmentID, in.BuyerOrgID)
	return err
}
