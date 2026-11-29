package supplierpayports

import (
	"context"

	"github.com/jackc/pgx/v5"

	billingpg "github.com/moqasem061-dot/dawa24/internal/modules/billing/postgres"
	commercepg "github.com/moqasem061-dot/dawa24/internal/modules/commerce/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// OrderPaymentSync has no provider dependency: local wallet/manual settlement
// must remain correct even while new Stryve checkouts are switched off.
func OrderPaymentSync(db *database.DB) func(context.Context, pgx.Tx, int64, int64) error {
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Work: supplierpaypg.NewJobsRepository(db), Orders: NewOrders(db)})
	return func(ctx context.Context, tx pgx.Tx, orderID, buyerOrgID int64) error {
		invoice := supplierpay.Invoice{OrderID: orderID, BuyerOrgID: buyerOrgID}
		if err := svc.LockPaymentOrder(ctx, tx, invoice); err != nil {
			return err
		}
		return svc.SyncOrderPayment(ctx, tx, invoice)
	}
}

func ManualShipmentSettlement(db *database.DB) func(context.Context, pgx.Tx, billingpg.ShipmentSettlement) error {
	commerce := NewOrders(db).Commerce
	sync := OrderPaymentSync(db)
	return func(ctx context.Context, tx pgx.Tx, in billingpg.ShipmentSettlement) error {
		if err := commerce.SettleManualShipments(ctx, tx, commercepg.ManualShipmentSettlement{OrderID: in.OrderID, SupplierOrgID: in.IssuerOrgID,
			BuyerOrgID: in.BuyerOrgID, ActorUserID: in.ActorUserID, InvoiceTotal: in.InvoiceTotal, Paid: in.Paid}); err != nil {
			return err
		}
		return sync(ctx, tx, in.OrderID, in.BuyerOrgID)
	}
}
