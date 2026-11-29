package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"time"
)

func (r *JobsRepository) ConnectionCancellations(ctx context.Context, tx pgx.Tx, connectionID, actorID int64) ([]supplierpay.CancelRequest, error) {
	rows, err := tx.Query(ctx, `SELECT shipment_id,supplier_org_id,order_id FROM supplierpay.invoices
  WHERE connection_id=$1 AND status IN ('needs_connection','preparing','awaiting_payment') ORDER BY id`, connectionID)
	if err != nil {
		return nil, err
	}
	var targets []supplierpay.ShipmentCancellation
	for rows.Next() {
		target := supplierpay.ShipmentCancellation{ActorUserID: actorID, Source: supplierpay.SourceSupplier, Reason: "cancelled"}
		if err := rows.Scan(&target.ShipmentID, &target.SupplierOrgID, &target.OrderID); err != nil {
			rows.Close()
			return nil, err
		}
		targets = append(targets, target)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var requests []supplierpay.CancelRequest
	for _, target := range targets {
		next, err := r.RequestCancellation(ctx, tx, target)
		if err != nil {
			return nil, err
		}
		requests = append(requests, next...)
	}
	return requests, nil
}

func (r *JobsRepository) RequestCancellation(ctx context.Context, tx pgx.Tx, in supplierpay.ShipmentCancellation) ([]supplierpay.CancelRequest, error) {
	rows, err := tx.Query(ctx, `WITH targets AS(SELECT id,cancel_requested_at,status FROM supplierpay.invoices
  WHERE shipment_id=$1 AND supplier_org_id=$2 AND order_id=$3 AND status IN ('needs_connection','preparing','awaiting_payment','paid') FOR UPDATE)
  UPDATE supplierpay.invoices i SET cancel_requested_at=COALESCE(i.cancel_requested_at,now()),
   next_check_at=CASE WHEN t.cancel_requested_at IS NULL AND i.status='preparing' AND i.create_attempts>0 THEN GREATEST(now(),i.next_check_at)
    WHEN t.cancel_requested_at IS NULL THEN now() ELSE i.next_check_at END
  FROM targets t WHERE i.id=t.id RETURNING i.id,t.status,t.cancel_requested_at`, in.ShipmentID, in.SupplierOrgID, in.OrderID)
	if err != nil {
		return nil, err
	}
	type flagged struct {
		id     int64
		status string
		before *time.Time
	}
	var flags []flagged
	for rows.Next() {
		var flag flagged
		if err := rows.Scan(&flag.id, &flag.status, &flag.before); err != nil {
			rows.Close()
			return nil, err
		}
		flags = append(flags, flag)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	requests := make([]supplierpay.CancelRequest, 0, len(flags))
	for _, flag := range flags {
		if flag.before == nil {
			if err := invoiceTransition(ctx, tx, invoiceChange{Changed: r.changed, ID: flag.id, OrgID: in.SupplierOrgID, ActorID: in.ActorUserID, From: flag.status, To: flag.status, Source: in.Source, Action: "supplierpay.invoice.cancellation_requested"}); err != nil {
				return nil, err
			}
		}
		requests = append(requests, supplierpay.CancelRequest{InvoiceID: flag.id, SupplierOrgID: in.SupplierOrgID, ActorUserID: in.ActorUserID, Reason: in.Reason, Source: in.Source})
	}
	return requests, nil
}

func (r *JobsRepository) ClaimCancellation(ctx context.Context, in supplierpay.CancelRequest, now time.Time) (*supplierpay.InvoiceWork, error) {
	var work *supplierpay.InvoiceWork
	err := r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		found, err := scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+`WHERE i.id=$1 AND i.supplier_org_id=$2 FOR UPDATE OF i`, in.InvoiceID, in.SupplierOrgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if found.Status.IsFinal() || found.Status == supplierpay.StatusRefundDue || found.CancelRequestedAt == nil {
			return nil
		}
		if found.NextCheckAt != nil && found.NextCheckAt.After(now) {
			return &supplierpay.InvoiceRetry{After: found.NextCheckAt.Sub(now)}
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET cancel_attempts=cancel_attempts+1,next_check_at=$3 WHERE id=$1 AND supplier_org_id=$2`, in.InvoiceID, in.SupplierOrgID, now.Add(time.Minute)); err != nil {
			return err
		}
		found.CancelAttempts++
		work = found
		return nil
	})
	return work, err
}

func (r *JobsRepository) CancellationFailed(ctx context.Context, in supplierpay.CancellationFailure) error {
	return r.invoiceTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET next_check_at=$3,last_error_code=$4,last_error_at=$5
   WHERE id=$1 AND supplier_org_id=$2 AND cancel_attempts=$6 AND status IN ('needs_connection','preparing','awaiting_payment','paid')`, in.Work.ID, in.Work.SupplierOrgID, in.NextAttempt, in.Code, in.At, in.Work.CancelAttempts)
		return err
	})
}
