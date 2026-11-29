package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
)

func supplierPayAcceptance(cfg *config.Config, db *database.DB, log *slog.Logger) func(context.Context, pgx.Tx, int64, int64) error {
	if !cfg.Stryve.Enabled {
		return nil
	}
	box, err := secretbox.FromMaterial(cfg.Secrets.Keys(), cfg.Secrets.ActiveKeyID)
	if err != nil {
		panic(err)
	}
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Repo: supplierpaypg.NewRepository(db).WithInvoiceChanged(supplierpayports.InvoiceChanged(db)),
		Queue: queue.NewLazyEnqueuer(db, log), Box: box, Enabled: stryvegate.Enabled})
	return func(ctx context.Context, tx pgx.Tx, shipmentID, actorID int64) error {
		shipment, err := readAcceptedShipment(ctx, tx, shipmentID)
		if err != nil {
			return err
		}
		shipment.ActorUserID = actorID
		return svc.OnShipmentAccepted(ctx, tx, shipment)
	}
}

func readAcceptedShipment(ctx context.Context, tx pgx.Tx, shipmentID int64) (supplierpay.ShipmentInfo, error) {
	var shipment supplierpay.ShipmentInfo
	err := tx.QueryRow(ctx, `SELECT s.id,s.shipment_number,s.order_id,s.organization_id,
		COALESCE(o.organization_id,0),COALESCE(o.branch_id,0),s.total_amount,COALESCE(s.payment_method_override,o.payment_method)
		FROM commerce.order_shipments s JOIN commerce.orders o ON o.id=s.order_id
		WHERE s.id=$1 AND s.status='confirmed'`, shipmentID).Scan(&shipment.ShipmentID, &shipment.ShipmentNumber,
		&shipment.OrderID, &shipment.SupplierOrgID, &shipment.BuyerOrgID, &shipment.BuyerBranchID,
		&shipment.TotalAmount, &shipment.PaymentMethod)
	return shipment, err
}
