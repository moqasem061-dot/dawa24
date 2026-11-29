package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

type WebhookRepository struct {
	db    *database.DB
	queue supplierpay.InvoiceEnqueuer
}

func NewWebhookRepository(db *database.DB, q supplierpay.InvoiceEnqueuer) *WebhookRepository {
	return &WebhookRepository{db: db, queue: q}
}

func (r *WebhookRepository) webhookRead(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	// AsSystem: callback hashes have no tenant until resolved. Return targets were
	// already authenticated/owned; explicit supplier and invoice IDs bind the lookup.
	return r.db.InReadTx(database.AsSystem(ctx), fn)
}
func (r *WebhookRepository) ResolveCallback(ctx context.Context, hash []byte) (*supplierpay.SignalConnection, error) {
	var connection supplierpay.SignalConnection
	err := r.webhookRead(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id,organization_id FROM supplierpay.connections WHERE callback_token_hash=$1`, hash).Scan(&connection.ID, &connection.OrganizationID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.signalVersions(ctx, connection)
}
func (r *WebhookRepository) ReturnConnection(ctx context.Context, invoiceID, orgID int64) (*supplierpay.SignalConnection, error) {
	var connection supplierpay.SignalConnection
	err := r.webhookRead(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT connection_id,supplier_org_id FROM supplierpay.invoices WHERE id=$1 AND supplier_org_id=$2`, invoiceID, orgID).Scan(&connection.ID, &connection.OrganizationID)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.signalVersions(ctx, connection)
}
func (r *WebhookRepository) signalVersions(ctx context.Context, connection supplierpay.SignalConnection) (*supplierpay.SignalConnection, error) {
	ctx = database.WithTenant(ctx, connection.OrganizationID)
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT version,CASE WHEN state='retired' THEN retired_at+interval '24 hours' END
   FROM supplierpay.credential_versions WHERE connection_id=$1 AND organization_id=$2 AND
   (state='current' OR (state='retired' AND retired_at>now()-interval '24 hours' AND version=(SELECT max(version) FROM supplierpay.credential_versions WHERE connection_id=$1 AND state='retired')))
   ORDER BY version DESC`, connection.ID, connection.OrganizationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var version supplierpay.SignalVersion
			if err := rows.Scan(&version.Version, &version.ValidUntil); err != nil {
				return err
			}
			connection.Versions = append(connection.Versions, version)
		}
		return rows.Err()
	})
	return &connection, err
}
func (r *WebhookRepository) FindSignalInvoice(ctx context.Context, connection supplierpay.SignalConnection, reference, remote string) (*supplierpay.InvoiceWork, error) {
	var work *supplierpay.InvoiceWork
	err := r.db.InReadTx(database.WithTenant(ctx, connection.OrganizationID), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		// Stryve's server callback signs no invoice id (remote == ""): the
		// reference alone identifies the invoice within this connection. A
		// return carries a signed id, which must then match too.
		work, err = scanBuyerInvoice(tx.QueryRow(ctx, `SELECT `+buyerInvoiceColumns+` FROM supplierpay.invoices i WHERE i.connection_id=$1 AND i.supplier_org_id=$2 AND i.supplier_reference=$3 AND ($4='' OR i.stryve_invoice_id=$4)`, connection.ID, connection.OrganizationID, reference, remote))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return work, err
}
func (r *WebhookRepository) recordUnknown(ctx context.Context, in supplierpay.SignalRecord) error {
	// AsSystem: unknown tokens have no tenant; only a sanitized outcome/IP hash is
	// recorded. No supplied reference, token or payload enters this table.
	return r.db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.callback_receipts(kind,signature_ok,outcome,source_ip_hash)VALUES('callback',false,'unknown_token',$1)`, in.IPHash)
		return err
	})
}
