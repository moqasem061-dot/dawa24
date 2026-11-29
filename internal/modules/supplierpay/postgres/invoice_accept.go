package postgres

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
)

func (r *Repository) PrepareInvoice(ctx context.Context, tx pgx.Tx, in supplierpay.PrepareInvoice) (supplierpay.PreparedInvoice, error) {
	shipment := in.Shipment
	var connectionID int64
	var status string
	var version int
	err := tx.QueryRow(ctx, `SELECT id,status,credentials_version FROM supplierpay.connections
		WHERE organization_id=$1 FOR SHARE`, shipment.SupplierOrgID).Scan(&connectionID, &status, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return supplierpay.PreparedInvoice{}, supplierpay.ErrNoConnection
	}
	if err != nil {
		return supplierpay.PreparedInvoice{}, err
	}
	prepared := supplierpay.PreparedInvoice{Status: supplierpay.StatusPreparing}
	var credentialsVersion *int = &version
	if status == string(supplierpay.ConnDisconnected) {
		prepared.Status = supplierpay.StatusNeedsConnection
		credentialsVersion = nil
	}
	err = tx.QueryRow(ctx, `INSERT INTO supplierpay.invoices
		(supplier_org_id,buyer_org_id,buyer_branch_id,order_id,shipment_id,connection_id,
		 credentials_version,supplier_reference,amount,status,return_token_hash)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (shipment_id) WHERE status<>'cancelled' DO NOTHING RETURNING id`,
		shipment.SupplierOrgID, shipment.BuyerOrgID, shipment.BuyerBranchID, shipment.OrderID,
		shipment.ShipmentID, connectionID, credentialsVersion, in.SupplierReference, shipment.TotalAmount.String(),
		string(prepared.Status), in.ReturnTokenHash).Scan(&prepared.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return supplierpay.PreparedInvoice{}, nil
	}
	if err != nil {
		return supplierpay.PreparedInvoice{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO supplierpay.invoice_events (invoice_id,to_status,source,actor_user_id)
		VALUES ($1,$2,'accept',NULLIF($3::bigint,0))`, prepared.ID, string(prepared.Status), shipment.ActorUserID); err != nil {
		return supplierpay.PreparedInvoice{}, err
	}
	err = writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: shipment.SupplierOrgID, ActorUserID: shipment.ActorUserID,
		Action: "supplierpay.invoice.accepted", EntityType: "supplierpay_invoice", EntityID: strconv.FormatInt(prepared.ID, 10),
		After: map[string]any{"status": string(prepared.Status), "shipment_id": shipment.ShipmentID, "amount": shipment.TotalAmount.String()}})
	if err == nil && r.changed != nil {
		err = r.changed(ctx, tx, prepared.ID, shipment.SupplierOrgID)
	}
	return prepared, err
}
