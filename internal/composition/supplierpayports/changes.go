package supplierpayports

import (
	"context"

	"github.com/jackc/pgx/v5"

	erppg "github.com/moqasem061-dot/dawa24/internal/modules/erp/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

func InvoiceChanged(db *database.DB) func(context.Context, pgx.Tx, int64, int64) error {
	erp := erppg.New(db)
	return func(ctx context.Context, tx pgx.Tx, invoiceID, supplierOrgID int64) error {
		var target erppg.PaymentChange
		err := tx.QueryRow(ctx, `SELECT order_id,shipment_id,supplier_org_id,buyer_org_id FROM supplierpay.invoices WHERE id=$1 AND supplier_org_id=$2`, invoiceID, supplierOrgID).Scan(&target.OrderID, &target.ShipmentID, &target.SupplierOrgID, &target.BuyerOrgID)
		if err != nil {
			return err
		}
		return erp.MarkPaymentChanged(ctx, tx, target)
	}
}
