package main

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	erppg "github.com/moqasem061-dot/dawa24/internal/modules/erp/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"testing"
	"time"
)

func assertPaymentChangedMarker(t *testing.T, f stryvePaymentFixture) {
	t.Helper()
	ctx := database.AsSystem(context.Background())
	var supplierIntegration, buyerIntegration, invoiceID int64
	var orderStatus, shipmentStatus, number string
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO erp.integrations(organization_id,provider)VALUES($1,'orgasoft')RETURNING id`, f.supplier).Scan(&supplierIntegration); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO erp.integrations(organization_id,provider)VALUES($1,'orgasoft')RETURNING id`, f.buyer).Scan(&buyerIntegration); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT o.status,s.status,o.order_number FROM commerce.orders o JOIN commerce.order_shipments s ON s.order_id=o.id WHERE s.id=$1`, f.shipment).Scan(&orderStatus, &shipmentStatus, &number); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO supplierpay.invoices(supplier_org_id,buyer_org_id,buyer_branch_id,order_id,shipment_id,connection_id,credentials_version,supplier_reference,amount,status,stryve_invoice_id,return_token_hash)
   SELECT supplier_org_id,buyer_org_id,buyer_branch_id,order_id,shipment_id,connection_id,1,regexp_replace(supplier_reference,'^D24-','D24-marker-'),amount,'awaiting_payment','marker-remote',gen_random_bytes(32) FROM supplierpay.invoices WHERE shipment_id=$1 ORDER BY id DESC LIMIT 1 RETURNING id`, f.shipment).Scan(&invoiceID)
	}); err != nil {
		t.Fatal(err)
	}
	repo := erppg.New(f.db)
	sales := erp.OrderImport{OrganizationID: f.supplier, IntegrationID: supplierIntegration, Direction: "sales", OrderID: f.order, ShipmentID: &f.shipment, OrderNumber: number, ErpReference: "sales-marker", AckedStatus: shipmentStatus}
	purchases := erp.OrderImport{OrganizationID: f.buyer, IntegrationID: buyerIntegration, Direction: "purchase", OrderID: f.order, OrderNumber: number, ErpReference: "purchase-marker", AckedStatus: orderStatus}
	ack := func() {
		t.Helper()
		for _, in := range []erp.OrderImport{sales, purchases} {
			if _, err := repo.UpsertOrderImport(ctx, in, erp.AuditRecord{Action: "erp.test.payment_ack", EntityType: "order", EntityID: number, ActorKind: "system"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	assertChanged := func(want int) {
		t.Helper()
		rows, err := repo.ListSalesShipmentsAsSystem(ctx, f.supplier, supplierIntegration, erp.OrderFilter{State: "changed", Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, row := range rows {
			if row.ShipmentID == f.shipment {
				found++
			}
		}
		if found != want {
			t.Fatalf("sales changed=%d want=%d", found, want)
		}
		purchase, err := repo.ListPurchaseOrders(ctx, f.buyer, buyerIntegration, erp.OrderFilter{State: "changed", Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		if len(purchase) != want {
			t.Fatalf("purchase changed=%d want=%d", len(purchase), want)
		}
	}
	ack()
	assertChanged(0)
	jobs := supplierpaypg.NewJobsRepository(f.db).WithInvoiceChanged(supplierpayports.InvoiceChanged(f.db))
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Work: jobs, Orders: supplierpayports.NewOrders(f.db)})
	jobs.WithOrderPaymentSync(svc.LockPaymentOrder, svc.SyncOrderPayment)
	if _, err := jobs.ApplyCheck(ctx, supplierpay.CheckAnswer{Invoice: supplierpay.Invoice{ID: invoiceID, OrderID: f.order, ShipmentID: f.shipment, SupplierOrgID: f.supplier, BuyerOrgID: f.buyer, StryveInvoiceID: "marker-remote"}, Paid: true, At: time.Now(), Request: supplierpay.CheckRequest{Source: supplierpay.SourceJob}}); err != nil {
		t.Fatal(err)
	}
	assertChanged(1)
	ack()
	assertChanged(0)
}
