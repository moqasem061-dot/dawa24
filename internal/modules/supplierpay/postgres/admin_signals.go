package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"strconv"
)

func readAdminSignals(ctx context.Context, tx pgx.Tx, orgID int64) ([]supplierpay.AdminSignal, []supplierpay.AdminAmountReview, error) {
	rows, err := tx.Query(ctx, `SELECT COALESCE(r.organization_id,0),COALESCE(o.name,'{}'::jsonb),r.kind,r.outcome,r.created_at
  FROM supplierpay.callback_receipts r LEFT JOIN org.organizations o ON o.id=r.organization_id
  WHERE r.outcome<>'checked' AND ($1::bigint=0 OR r.organization_id=$1) ORDER BY r.created_at DESC LIMIT 100`, orgID)
	if err != nil {
		return nil, nil, err
	}
	var signals []supplierpay.AdminSignal
	for rows.Next() {
		var signal supplierpay.AdminSignal
		if err := rows.Scan(&signal.OrganizationID, &signal.SupplierName, &signal.Kind, &signal.Outcome, &signal.At); err != nil {
			rows.Close()
			return nil, nil, err
		}
		signals = append(signals, signal)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = tx.Query(ctx, `SELECT i.id,o.name,c.order_number,s.shipment_number,i.amount::text FROM supplierpay.invoices i
 JOIN org.organizations o ON o.id=i.supplier_org_id JOIN commerce.orders c ON c.id=i.order_id
 JOIN commerce.order_shipments s ON s.id=i.shipment_id WHERE i.amount_review AND ($1::bigint=0 OR i.supplier_org_id=$1) ORDER BY i.id DESC LIMIT 100`, orgID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var reviews []supplierpay.AdminAmountReview
	for rows.Next() {
		var review supplierpay.AdminAmountReview
		if err := rows.Scan(&review.ID, &review.SupplierName, &review.OrderNumber, &review.ShipmentNumber, &review.Amount); err != nil {
			return nil, nil, err
		}
		reviews = append(reviews, review)
	}
	return signals, reviews, rows.Err()
}
func (r *AdminRepository) ClearAmountReview(ctx context.Context, invoiceID, actorID int64, reason string) error {
	return r.adminWriteTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var orgID int64
		var before bool
		if err := tx.QueryRow(ctx, `SELECT supplier_org_id,amount_review FROM supplierpay.invoices WHERE id=$1 FOR UPDATE`, invoiceID).Scan(&orgID, &before); err != nil {
			return err
		}
		if !before {
			return apperr.Conflict("supplierpay.amount_review.cleared", "تمت مراجعة الفاتورة بالفعل. Invoice already reviewed.")
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET amount_review=false,next_check_at=CASE WHEN status='awaiting_payment' THEN now() ELSE next_check_at END WHERE id=$1`, invoiceID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: orgID, ActorUserID: actorID, Action: "supplierpay.admin.amount_review_cleared", EntityType: "supplierpay_invoice", EntityID: strconv.FormatInt(invoiceID, 10), Before: map[string]any{"amount_review": true}, After: map[string]any{"amount_review": false, "reason": reason}})
	})
}
