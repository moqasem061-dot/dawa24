package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

func (r *AdminRepository) AdminOverview(ctx context.Context, filter supplierpay.AdminInvoiceFilter) (supplierpay.AdminOverview, error) {
	var overview supplierpay.AdminOverview
	err := r.adminReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		overview.Signals, overview.AmountReviews, err = readAdminSignals(ctx, tx, filter.SupplierOrgID)
		if err != nil {
			return err
		}
		connections, err := readAdminConnections(ctx, tx, filter.SupplierOrgID)
		if err != nil {
			return err
		}
		overview.Connections = connections
		invoices, err := readAdminInvoices(ctx, tx, filter)
		if err != nil {
			return err
		}
		if len(invoices) > 100 {
			overview.NextAfter = invoices[99].ID
			invoices = invoices[:100]
		}
		overview.Invoices = invoices
		refunds := filter
		refunds.RefundOnly = true
		refunds.After = 0
		if overview.Refunds, err = readAdminInvoices(ctx, tx, refunds); err != nil {
			return err
		}
		failures := filter
		failures.FailuresOnly = true
		failures.After = 0
		if overview.Failures, err = readAdminInvoices(ctx, tx, failures); err != nil {
			return err
		}
		overview.Changes, err = readAdminChanges(ctx, tx, filter.SupplierOrgID)
		return err
	})
	return overview, err
}

func readAdminConnections(ctx context.Context, tx pgx.Tx, supplierOrgID int64) ([]supplierpay.AdminConnection, error) {
	rows, err := tx.Query(ctx, `SELECT c.organization_id,o.name,c.status,c.admin_suspended_at,COALESCE(c.admin_suspension_reason,'{}'::jsonb),
  c.pending_version,c.pending_effective_at,c.client_id_hint,COALESCE(c.last_error_code,''),c.last_error_at
  FROM supplierpay.connections c JOIN org.organizations o ON o.id=c.organization_id
  WHERE ($1::bigint=0 OR c.organization_id=$1) ORDER BY c.updated_at DESC LIMIT 1000`, supplierOrgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var connections []supplierpay.AdminConnection
	for rows.Next() {
		var c supplierpay.AdminConnection
		if err := rows.Scan(&c.OrganizationID, &c.SupplierName, &c.Status, &c.SuspendedAt, &c.SuspensionReason, &c.PendingVersion, &c.PendingEffectiveAt, &c.ClientIDHint, &c.LastErrorCode, &c.LastErrorAt); err != nil {
			return nil, err
		}
		connections = append(connections, c)
	}
	return connections, rows.Err()
}

func readAdminInvoices(ctx context.Context, tx pgx.Tx, in supplierpay.AdminInvoiceFilter) ([]supplierpay.AdminInvoice, error) {
	rows, err := tx.Query(ctx, `SELECT i.id,i.public_id::text,i.supplier_org_id,i.buyer_org_id,i.order_id,i.shipment_id,i.amount,i.status,
  i.supplier_reference,i.paid_at,i.cancel_requested_at,COALESCE(i.last_error_code,''),i.created_at,i.updated_at,
  supplier.name,buyer.name,o.order_number,s.shipment_number,COALESCE(rf.status,''),rf.amount,COALESCE(rf.reference,''),rf.marked_at,i.last_error_at
  FROM supplierpay.invoices i JOIN commerce.orders o ON o.id=i.order_id JOIN commerce.order_shipments s ON s.id=i.shipment_id
  JOIN org.organizations supplier ON supplier.id=i.supplier_org_id JOIN org.organizations buyer ON buyer.id=i.buyer_org_id
  LEFT JOIN supplierpay.refunds rf ON rf.invoice_id=i.id
  WHERE ($1::bigint=0 OR i.supplier_org_id=$1) AND ($2='' OR buyer.name::text ILIKE '%'||$2||'%')
   AND ($3='' OR i.status=$3) AND ($4='' OR o.order_number ILIKE '%'||$4||'%')
   AND ($5::timestamptz IS NULL OR i.created_at>=$5) AND ($6::timestamptz IS NULL OR i.created_at<$6)
   AND (NOT $7::boolean OR rf.status IN ('due','disputed')) AND (NOT $8::boolean OR NULLIF(i.last_error_code,'') IS NOT NULL)
   AND ($9='' OR rf.status=$9) AND ($10::bigint=0 OR i.id<$10)
  ORDER BY CASE WHEN $8 THEN i.last_error_at END DESC NULLS LAST,i.id DESC LIMIT 101`, in.SupplierOrgID, in.BuyerName, in.Status, in.OrderNumber, in.From, in.To, in.RefundOnly, in.FailuresOnly, in.RefundStatus, in.After)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var invoices []supplierpay.AdminInvoice
	for rows.Next() {
		var invoice supplierpay.AdminInvoice
		if err := rows.Scan(&invoice.ID, &invoice.PublicID, &invoice.SupplierOrgID, &invoice.BuyerOrgID, &invoice.OrderID, &invoice.ShipmentID, &invoice.Amount, &invoice.Status,
			&invoice.SupplierReference, &invoice.PaidAt, &invoice.CancelRequestedAt, &invoice.LastErrorCode, &invoice.CreatedAt, &invoice.UpdatedAt,
			&invoice.SupplierName, &invoice.BuyerName, &invoice.OrderNumber, &invoice.ShipmentNumber, &invoice.RefundStatus, &invoice.RefundAmount, &invoice.RefundReference, &invoice.RefundMarkedAt, &invoice.FailureAt); err != nil {
			return nil, err
		}
		invoices = append(invoices, invoice)
	}
	return invoices, rows.Err()
}

func readAdminChanges(ctx context.Context, tx pgx.Tx, supplierOrgID int64) ([]supplierpay.AdminChange, error) {
	rows, err := tx.Query(ctx, `SELECT a.action,COALESCE(o.name,'{}'::jsonb),a.created_at
  FROM platform.audit_log a LEFT JOIN org.organizations o ON o.id=a.organization_id
  WHERE (a.action LIKE 'supplierpay.connection.%' OR a.action IN ('supplierpay.admin.suspended','supplierpay.admin.unsuspended'))
  AND ($1::bigint=0 OR a.organization_id=$1) ORDER BY a.id DESC LIMIT 50`, supplierOrgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var changes []supplierpay.AdminChange
	for rows.Next() {
		var change supplierpay.AdminChange
		if err := rows.Scan(&change.Action, &change.SupplierName, &change.At); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}
