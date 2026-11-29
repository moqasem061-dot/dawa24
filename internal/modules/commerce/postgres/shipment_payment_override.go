package postgres

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

type ShipmentPaymentChange struct {
	OrderID, BuyerOrgID, ShipmentID, SupplierOrgID, ActorUserID, WalletUserID int64
	Method                                                                    string
}

func (r *Repository) ChangeShipmentPayment(ctx context.Context, tx pgx.Tx, in ShipmentPaymentChange) error {
	order, err := lockAPICancellationOrder(ctx, tx, in.OrderID)
	if err != nil {
		return err
	}
	shipment := findOrderShipment(order, in.ShipmentID)
	if order.OrganizationID == nil || *order.OrganizationID != in.BuyerOrgID || order.PaymentMethod != "stryve" || shipment == nil || shipment.OrganizationID != in.SupplierOrgID || shipment.Status != commerce.StatusConfirmed || shipment.PaymentMethodOverride != nil {
		return apperr.Conflict("payment.shipment_unavailable", "تعذر تغيير طريقة الدفع. Payment method cannot be changed.")
	}
	if _, err := tx.Exec(ctx, `UPDATE commerce.order_shipments SET payment_method_override=$2,updated_at=now() WHERE id=$1 AND organization_id=$3 AND order_id=$4`, in.ShipmentID, in.Method, in.SupplierOrgID, in.OrderID); err != nil {
		return err
	}
	shipment.PaymentMethodOverride = &in.Method
	if err := r.chargeShipment(ctx, tx, order, shipment, in.WalletUserID, in.ActorUserID); err != nil {
		return err
	}
	buyer := in.BuyerOrgID
	return database.WriteAudit(ctx, tx, database.AuditEntry{OrganizationID: &buyer, ActorKind: "user", ActorUserID: in.ActorUserID,
		Action: "commerce.shipment.payment_method_changed", EntityType: "order_shipment", EntityID: strconv.FormatInt(in.ShipmentID, 10),
		Before: map[string]any{"payment_method": "stryve"}, After: map[string]any{"payment_method": in.Method}})
}

// AlternativePaymentStatuses returns exact settlement evidence, including
// cancelled wallet shipments whose credits must remain in the order aggregate.
func (r *Repository) AlternativePaymentStatuses(ctx context.Context, tx pgx.Tx, orderID, buyerOrgID int64) (map[int64]commerce.PaymentStatus, error) {
	rows, err := tx.Query(ctx, `SELECT s.id,CASE
  WHEN s.status='refunded' AND (s.manual_paid_at IS NOT NULL OR s.payment_method_override IN ('cod','cash','cash_on_delivery') AND s.delivered_by_courier_at IS NOT NULL AND s.collected_amount_minor>=s.total_amount*100) THEN 'refunded'
  WHEN s.status IN ('cancelled','returned') AND (s.manual_paid_at IS NOT NULL OR s.payment_method_override IN ('cod','cash','cash_on_delivery') AND s.delivered_by_courier_at IS NOT NULL AND s.collected_amount_minor>=s.total_amount*100) THEN 'partially_refunded'
  WHEN s.wallet_paid_at IS NOT NULL AND s.wallet_refunded_amount>0 AND s.wallet_refunded_amount>=s.wallet_paid_amount THEN 'refunded'
  WHEN s.wallet_paid_at IS NOT NULL AND s.wallet_refunded_amount>0 THEN 'partially_refunded'
  WHEN s.wallet_paid_at IS NOT NULL OR s.manual_paid_at IS NOT NULL THEN 'paid'
  WHEN s.payment_method_override IN ('cod','cash','cash_on_delivery') AND s.delivered_by_courier_at IS NOT NULL
   AND s.collected_amount_minor>=s.total_amount*100 THEN 'paid'
  ELSE 'unpaid' END
  FROM commerce.order_shipments s JOIN commerce.orders o ON o.id=s.order_id
  WHERE o.id=$1 AND o.organization_id=$2 AND o.payment_method='stryve' AND s.payment_method_override IS NOT NULL`, orderID, buyerOrgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	statuses := make(map[int64]commerce.PaymentStatus)
	for rows.Next() {
		var id int64
		var status commerce.PaymentStatus
		if err := rows.Scan(&id, &status); err != nil {
			return nil, err
		}
		statuses[id] = status
	}
	return statuses, rows.Err()
}
