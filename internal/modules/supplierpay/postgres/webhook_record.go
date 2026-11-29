package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/riverqueue/river"
	"strconv"
	"time"
)

func (r *WebhookRepository) RecordSignal(ctx context.Context, in supplierpay.SignalRecord) (bool, error) {
	if in.Connection.ID == 0 {
		return false, r.recordUnknown(ctx, in)
	}
	flagged := false
	err := r.db.InTx(database.WithTenant(ctx, in.Connection.OrganizationID), func(ctx context.Context, tx pgx.Tx) error {
		var invoiceID *int64
		if in.Invoice != nil {
			invoiceID = &in.Invoice.ID
			var previous bool
			if err := tx.QueryRow(ctx, `SELECT amount_review FROM supplierpay.invoices WHERE id=$1 AND connection_id=$2 AND supplier_org_id=$3 FOR UPDATE`, in.Invoice.ID, in.Connection.ID, in.Connection.OrganizationID).Scan(&previous); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET last_signal_at=now(),amount_review=amount_review OR $2 WHERE id=$1`, in.Invoice.ID, in.Outcome == "amount_mismatch"); err != nil {
				return err
			}
			flagged = in.Outcome == "amount_mismatch" && !previous
			if flagged {
				if err := writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: in.Connection.OrganizationID, Action: "supplierpay.invoice.amount_review", EntityType: "supplierpay_invoice", EntityID: strconv.FormatInt(in.Invoice.ID, 10), Before: map[string]any{"amount_review": false}, After: map[string]any{"amount_review": true}}); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO supplierpay.callback_receipts(connection_id,organization_id,kind,signature_ok,invoice_id,outcome,source_ip_hash)
   VALUES($1,$2,$3,$4,$5,$6,$7)`, in.Connection.ID, in.Connection.OrganizationID, in.Kind, in.SignatureOK, invoiceID, in.Outcome, in.IPHash); err != nil {
			return err
		}
		if in.Enqueue && in.Invoice != nil {
			args := queue.SupplierPayCheckInvoiceArgs{InvoiceID: in.Invoice.ID, SupplierOrgID: in.Connection.OrganizationID}
			_, err := r.queue.EnqueueTx(ctx, tx, args, &river.InsertOpts{Queue: "maintenance", MaxAttempts: 5, UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Minute}})
			return err
		}
		return nil
	})
	return flagged, err
}
