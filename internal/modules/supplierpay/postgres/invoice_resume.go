package postgres

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
)

func (r *Repository) ResumeInvoices(ctx context.Context, tx pgx.Tx, p supplierpay.Promotion) ([]supplierpay.PreparedInvoice, error) {
	rows, err := tx.Query(ctx, `UPDATE supplierpay.invoices i SET status='preparing',credentials_version=$3
		WHERE i.connection_id=$1 AND i.supplier_org_id=$2 AND i.status='needs_connection'
		AND i.cancel_requested_at IS NULL
		AND EXISTS (SELECT 1 FROM commerce.order_shipments s WHERE s.id=i.shipment_id
		  AND s.organization_id=$2 AND s.status NOT IN ('cancelled','failed','returned','refunded'))
		RETURNING i.id`, p.ConnectionID, p.OrganizationID, p.Version)
	if err != nil {
		return nil, err
	}
	var invoices []supplierpay.PreparedInvoice
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		invoices = append(invoices, supplierpay.PreparedInvoice{ID: id, Status: supplierpay.StatusPreparing})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, invoice := range invoices {
		if _, err := tx.Exec(ctx, `INSERT INTO supplierpay.invoice_events (invoice_id,from_status,to_status,source)
			VALUES ($1,'needs_connection','preparing','job')`, invoice.ID); err != nil {
			return nil, err
		}
		if err := writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: p.OrganizationID, ActorKind: "system", Action: "supplierpay.invoice.connection_restored", EntityType: "supplierpay_invoice", EntityID: strconv.FormatInt(invoice.ID, 10), Before: map[string]any{"status": "needs_connection"}, After: map[string]any{"status": "preparing", "credentials_version": p.Version}}); err != nil {
			return nil, err
		}
		if r.changed != nil {
			if err := r.changed(ctx, tx, invoice.ID, p.OrganizationID); err != nil {
				return nil, err
			}
		}
	}
	return invoices, nil
}

func (r *Repository) SetReturnTokenHash(ctx context.Context, tx pgx.Tx, args queue.SupplierPayCreateInvoiceArgs, hash []byte) error {
	tag, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET return_token_hash=$3
		WHERE id=$1 AND supplier_org_id=$2 AND status='preparing'`, args.InvoiceID, args.SupplierOrgID, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return supplierpay.ErrConnectionChanged
	}
	return nil
}
