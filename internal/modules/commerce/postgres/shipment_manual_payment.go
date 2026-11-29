package postgres

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

type ManualShipmentSettlement struct {
	OrderID, SupplierOrgID, BuyerOrgID, ActorUserID int64
	InvoiceTotal, Paid                              money.Amount
}

// Manual settlement must cover exactly this issuer's replacement shipments.
// A whole-order invoice or another supplier's receipt cannot pay them by accident.
func (r *Repository) SettleManualShipments(ctx context.Context, tx pgx.Tx, in ManualShipmentSettlement) error {
	var total money.Amount
	if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(s.total_amount),0) FROM commerce.order_shipments s
  JOIN commerce.orders o ON o.id=s.order_id WHERE o.id=$1 AND o.organization_id=$2 AND o.payment_method='stryve'
  AND s.organization_id=$3 AND s.payment_method_override NOT IN ('wallet','cod','cash','cash_on_delivery')
  AND s.status NOT IN ('cancelled','failed','returned','refunded')`, in.OrderID, in.BuyerOrgID, in.SupplierOrgID).Scan(&total); err != nil {
		return err
	}
	if !total.IsPositive() || total != in.InvoiceTotal || in.Paid.Minor() < total.Minor() {
		return nil
	}
	rows, err := tx.Query(ctx, `UPDATE commerce.order_shipments SET manual_paid_at=now(),updated_at=now()
  WHERE order_id=$1 AND organization_id=$2 AND payment_method_override NOT IN ('wallet','cod','cash','cash_on_delivery')
  AND status NOT IN ('cancelled','failed','returned','refunded') AND manual_paid_at IS NULL RETURNING id`, in.OrderID, in.SupplierOrgID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := database.WriteAudit(ctx, tx, database.AuditEntry{OrganizationID: &in.SupplierOrgID, ActorUserID: in.ActorUserID,
			Action: "commerce.shipment.manual_payment_recorded", EntityType: "order_shipment", EntityID: strconv.FormatInt(id, 10), After: map[string]any{"order_id": in.OrderID}}); err != nil {
			return err
		}
	}
	return nil
}
