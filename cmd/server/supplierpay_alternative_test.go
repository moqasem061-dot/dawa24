package main

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	billingpg "github.com/moqasem061-dot/dawa24/internal/modules/billing/postgres"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func assertShipmentAlternatives(t *testing.T, f stryvePaymentFixture) {
	t.Helper()
	ctx := database.AsSystem(context.Background())
	bill := billingpg.NewRepository(f.db).WithShipmentSettlement(supplierpayports.ManualShipmentSettlement(f.db))
	orders := supplierpayports.NewOrders(f.db)
	jobs := supplierpaypg.NewJobsRepository(f.db)
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Work: jobs, Orders: orders, AlternativeRepo: jobs, Alternatives: supplierpayports.Alternatives{Orders: orders, Billing: bill}})
	jobs.WithOrderPaymentSync(svc.LockPaymentOrder, svc.SyncOrderPayment)
	manual := fmt.Sprintf("stryve-fallback-%d", f.order)
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO billing.platform_payment_methods(id,name_ar,name_en,provider_type,is_active,is_checkout_enabled)VALUES($1,'حوالة','Transfer','bank',true,true)`, manual)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM billing.payments WHERE order_id=$1`, f.order); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM billing.invoices WHERE order_id=$1`, f.order); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE commerce.order_shipments SET payment_method_override=NULL,manual_paid_at=NULL WHERE order_id=$1`, f.order); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM billing.platform_payment_methods WHERE id=$1`, manual)
			return err
		})
	})
	reset := func() {
		t.Helper()
		if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE commerce.order_shipments SET status='confirmed',subtotal=1234.55,shipping_fee=0,total_amount=1234.55,payment_method_override=NULL,manual_paid_at=NULL,wallet_paid_at=NULL,wallet_paid_amount=0,wallet_refunded_amount=0 WHERE id=$1`, f.shipment); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET status='needs_connection',credentials_version=NULL,stryve_invoice_id=NULL,paid_at=NULL WHERE shipment_id=$1`, f.shipment)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	var publicID string
	if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT public_id::text FROM supplierpay.invoices WHERE shipment_id=$1`, f.shipment).Scan(&publicID)
	}); err != nil {
		t.Fatal(err)
	}
	request := supplierpay.SwitchPaymentRequest{PublicID: publicID, BuyerOrgID: f.buyer, ActorUserID: f.user, WalletUserID: f.user}
	switchTo := func(method string) error {
		in := request
		in.Method = method
		return svc.SwitchPayment(database.WithTenant(context.Background(), f.buyer), in)
	}
	assertStatus := func(want string) {
		t.Helper()
		var status string
		if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT payment_status FROM commerce.orders WHERE id=$1 AND payment_method='stryve'`, f.order).Scan(&status)
		}); err != nil || status != want {
			t.Fatalf("payment=%s want=%s err=%v", status, want, err)
		}
	}
	reset()
	if err := switchTo("disabled-forged-method"); err == nil {
		t.Fatal("forged method accepted")
	}
	in := request
	in.Method = manual
	in.BuyerOrgID = f.supplier
	if err := svc.SwitchPayment(database.WithTenant(context.Background(), f.supplier), in); err == nil {
		t.Fatal("supplier switched buyer payment")
	}
	if err := switchTo(manual); err != nil {
		t.Fatal(err)
	}
	assertStatus("partially_paid")
	if err := switchTo("cod"); err == nil {
		t.Fatal("second method change accepted")
	}
	var invoiceID int64
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO billing.invoices(invoice_number,organization_id,customer_org_id,order_id,total_amount,due_date)VALUES($1,$2,$3,$4,1234.55,CURRENT_DATE)RETURNING id`, manual, f.supplier, f.buyer, f.order).Scan(&invoiceID)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bill.RecordInvoicePayment(ctx, billing.RecordInvoicePaymentRequest{InvoiceID: invoiceID, OrganizationID: f.supplier, UserID: f.user, Amount: money.MustParse("34.55"), Method: manual}); err != nil {
		t.Fatal(err)
	}
	assertStatus("partially_paid")
	if _, err := bill.RecordInvoicePayment(ctx, billing.RecordInvoicePaymentRequest{InvoiceID: invoiceID, OrganizationID: f.supplier, UserID: f.user, Amount: money.MustParse("1200.00"), Method: manual}); err != nil {
		t.Fatal(err)
	}
	assertStatus("paid")
	reset()
	if err := switchTo("cod"); err != nil {
		t.Fatal(err)
	}
	orders.Commerce.WithIntegratedPaymentSync(supplierpayports.OrderPaymentSync(f.db))
	if _, err := orders.Commerce.ConfirmDeliveryOverride(ctx, f.shipment, f.user, "test delivery"); err != nil {
		t.Fatal(err)
	}
	assertStatus("paid")
	reset()
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE billing.platform_payment_methods SET is_checkout_enabled=true WHERE id='wallet'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE billing.platform_payment_methods SET is_checkout_enabled=false WHERE id='wallet'`)
			return err
		})
	})
	if err := switchTo("wallet"); err == nil {
		t.Fatal("unfunded wallet accepted")
	}
	if err := switchTo(manual); err != nil {
		t.Fatalf("failed wallet choice was not rolled back: %v", err)
	}
	reset()
	wallet, err := bill.GetOrCreateWallet(ctx, f.user, "EGP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bill.RecordTransaction(ctx, wallet.ID, billing.TxDeposit, money.MustParse("2000.00"), "test", nil, "fund fallback"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() { errs <- switchTo("wallet") })
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else {
			t.Logf("concurrent choice: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent successes=%d", successes)
	}
	got, err := bill.GetWallet(ctx, wallet.ID)
	if err != nil || got.Balance.String() != "765.45" {
		t.Fatalf("wallet balance=%v err=%v", got, err)
	}
	assertStatus("paid")
	// Cancel only the replacement: its exact debit is credited, and the other
	// supplier payment remains in the partially-refunded order aggregate.
	orders.Commerce.WithIntegratedPaymentSync(supplierpayports.OrderPaymentSync(f.db))
	from := "confirmed"
	if err := orders.Commerce.UpdateShipmentStatusWithWallet(ctx, f.shipment, commerce.StatusConfirmed, commerce.StatusCancelled, commerce.OrderStatusHistory{OrderID: f.order, ShipmentID: &f.shipment, FromStatus: &from, ToStatus: "cancelled", ChangedByUserID: &f.user}, 0, nil); err != nil {
		t.Fatal(err)
	}
	got, err = bill.GetWallet(ctx, wallet.ID)
	if err != nil || got.Balance.String() != "2000.00" {
		t.Fatalf("refunded balance=%v err=%v", got, err)
	}
	assertStatus("partially_refunded")
	var otherOverrides int
	if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM commerce.order_shipments WHERE order_id=$1 AND id<>$2 AND payment_method_override IS NOT NULL`, f.order, f.shipment).Scan(&otherOverrides)
	}); err != nil || otherOverrides != 0 {
		t.Fatalf("other overrides=%d err=%v", otherOverrides, err)
	}
}
