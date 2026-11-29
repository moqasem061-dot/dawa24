package main

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"log/slog"
)

func supplierPayShipmentChanges(cfg *config.Config, db *database.DB, log *slog.Logger) func(context.Context, pgx.Tx, commerce.ShipmentTransition) error {
	if !cfg.Stryve.Enabled {
		return nil
	}
	repo := supplierpaypg.NewJobsRepository(db).WithInvoiceChanged(supplierpayports.InvoiceChanged(db))
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{CancelRepo: repo, Queue: queue.NewLazyEnqueuer(db, log)})
	return func(ctx context.Context, tx pgx.Tx, change commerce.ShipmentTransition) error {
		switch change.Status {
		case commerce.StatusCancelled, commerce.StatusFailed, commerce.StatusReturned, commerce.StatusRefunded:
		default:
			return nil
		}
		in := supplierpay.ShipmentCancellation{ShipmentID: change.ShipmentID, OrderID: change.OrderID, ActorUserID: change.ActorUserID, Source: supplierpay.SourceERP, Reason: "cancelled"}
		var buyerOrgID int64
		err := tx.QueryRow(ctx, `SELECT s.organization_id,COALESCE(o.organization_id,0) FROM commerce.order_shipments s JOIN commerce.orders o ON o.id=s.order_id
   WHERE s.id=$1 AND s.order_id=$2 AND (s.status=$3 OR o.status=$3) AND COALESCE(s.payment_method_override,o.payment_method)='stryve'`, change.ShipmentID, change.OrderID, string(change.Status)).Scan(&in.SupplierOrgID, &buyerOrgID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if actor, ok := authctx.From(ctx); ok {
			in.Source = supplierpay.SourceSupplier
			if actor.IsStaff {
				in.Source = supplierpay.SourceAdmin
			} else if actor.OrganizationID == buyerOrgID {
				in.Source = supplierpay.SourceBuyer
			}
		}
		if change.Status == commerce.StatusReturned || change.Status == commerce.StatusRefunded {
			in.Reason = "returned"
		}
		return svc.OnShipmentCancelled(ctx, tx, in)
	}
}
