package postgres

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
)

const buyerInvoiceColumns = `i.id,i.public_id::text,i.supplier_org_id,i.buyer_org_id,i.buyer_branch_id,
 i.order_id,i.shipment_id,i.connection_id,i.credentials_version,i.supplier_reference,
 COALESCE(i.stryve_invoice_id,''),i.amount,i.currency,i.status,i.create_attempts,
 i.create_timed_out_at,i.next_check_at,i.last_checked_at,i.paid_at,i.cancelled_at,
 i.cancel_requested_at,i.cancel_attempts,COALESCE(i.last_error_code,''),i.created_at,i.updated_at,
 COALESCE(i.redirect_url,''),i.return_token_hash`

const workColumns = buyerInvoiceColumns + `,o.order_number,s.shipment_number,o.customer_id`

const workFrom = ` FROM supplierpay.invoices i JOIN commerce.orders o ON o.id=i.order_id
 JOIN commerce.order_shipments s ON s.id=i.shipment_id `

func scanInvoiceWork(row pgx.Row) (*supplierpay.InvoiceWork, error) {
	var w supplierpay.InvoiceWork
	fields := append(invoiceFields(&w), &w.OrderNumber, &w.ShipmentNumber, &w.BuyerUserID)
	err := row.Scan(fields...)
	return &w, err
}

func invoiceFields(w *supplierpay.InvoiceWork) []any {
	return []any{&w.ID, &w.PublicID, &w.SupplierOrgID, &w.BuyerOrgID, &w.BuyerBranchID, &w.OrderID, &w.ShipmentID,
		&w.ConnectionID, &w.CredentialsVer, &w.SupplierReference, &w.StryveInvoiceID, &w.Amount, &w.Currency, &w.Status,
		&w.CreateAttempts, &w.CreateTimedOutAt, &w.NextCheckAt, &w.LastCheckedAt, &w.PaidAt, &w.CancelledAt,
		&w.CancelRequestedAt, &w.CancelAttempts, &w.LastErrorCode, &w.CreatedAt, &w.UpdatedAt, &w.RedirectURL,
		&w.ReturnTokenHash}
}

func scanBuyerInvoice(row pgx.Row) (*supplierpay.InvoiceWork, error) {
	var w supplierpay.InvoiceWork
	err := row.Scan(invoiceFields(&w)...)
	return &w, err
}

func (r *JobsRepository) ClaimCreate(ctx context.Context, args queue.SupplierPayCreateInvoiceArgs, now time.Time) (*supplierpay.InvoiceWork, error) {
	var work *supplierpay.InvoiceWork
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		w, err := scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+` WHERE i.id=$1 AND i.supplier_org_id=$2 FOR UPDATE OF i`, args.InvoiceID, args.SupplierOrgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if w.Status != supplierpay.StatusPreparing || w.CancelRequestedAt != nil {
			return nil
		}
		if w.NextCheckAt != nil && w.NextCheckAt.After(now) {
			return &supplierpay.InvoiceRetry{After: w.NextCheckAt.Sub(now)}
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET create_attempts=create_attempts+1,next_check_at=$3
			WHERE id=$1 AND supplier_org_id=$2`, w.ID, w.SupplierOrgID, now.Add(time.Minute)); err != nil {
			return err
		}
		w.CreateAttempts++
		work = w
		return nil
	})
	return work, err
}

func (r *JobsRepository) CreateFailed(ctx context.Context, f supplierpay.CreateFailure) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET last_error_code=$3,last_error_at=$4,next_check_at=$5,
			create_timed_out_at=CASE WHEN $6 THEN COALESCE(create_timed_out_at,$4) ELSE create_timed_out_at END
			WHERE id=$1 AND supplier_org_id=$2 AND status='preparing' AND create_attempts=$7`, f.Invoice.ID, f.Invoice.SupplierOrgID, f.Code, f.At, f.NextAttempt, f.TimedOut, f.Invoice.CreateAttempts); err != nil {
			return err
		}
		if f.Code == "signature_rejected" {
			_, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET last_error_code=$2,last_error_at=$3 WHERE organization_id=$1`, f.Invoice.SupplierOrgID, f.Code, f.At)
			return err
		}
		return nil
	})
}

func (r *JobsRepository) InvoiceCreated(ctx context.Context, c supplierpay.CreatedInvoice) (bool, error) {
	changed := false
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET stryve_invoice_id=$3,redirect_url=$4,status='awaiting_payment',
			next_check_at=$5,last_error_code=NULL,last_error_at=NULL WHERE id=$1 AND supplier_org_id=$2 AND status='preparing' AND create_attempts=$6`,
			c.Invoice.ID, c.Invoice.SupplierOrgID, c.Remote.InvoiceID, c.Remote.RedirectURL, c.At.Add(5*time.Minute), c.Invoice.CreateAttempts)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		if err := invoiceTransition(ctx, tx, invoiceChange{Changed: r.changed, ID: c.Invoice.ID, OrgID: c.Invoice.SupplierOrgID, From: "preparing", To: "awaiting_payment", Source: "job"}); err != nil {
			return err
		}
		changed = true
		return nil
	})
	return changed, err
}

type invoiceChange struct {
	ID, OrgID, ActorID int64
	From, To, Source   string
	Changed            func(context.Context, pgx.Tx, int64, int64) error
	Action             string
	Note               map[string]string
}

func invoiceTransition(ctx context.Context, tx pgx.Tx, c invoiceChange) error {
	if _, err := tx.Exec(ctx, `INSERT INTO supplierpay.invoice_events (invoice_id,from_status,to_status,source,actor_user_id,note)
		VALUES ($1,$2,$3,$4,NULLIF($5::bigint,0),$6)`, c.ID, c.From, c.To, c.Source, c.ActorID, c.Note); err != nil {
		return err
	}
	action := c.Action
	if action == "" {
		action = "supplierpay.invoice." + c.To
	}
	if err := writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: c.OrgID, ActorUserID: c.ActorID, Action: action,
		EntityType: "supplierpay_invoice", EntityID: strconv.FormatInt(c.ID, 10), Before: map[string]any{"status": c.From}, After: map[string]any{"status": c.To}}); err != nil {
		return err
	}
	if c.Changed != nil {
		return c.Changed(ctx, tx, c.ID, c.OrgID)
	}
	return nil
}
