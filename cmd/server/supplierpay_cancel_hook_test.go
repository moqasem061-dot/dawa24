package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/composition/supplierpayports"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"testing"
)

func assertStryveCancellationHooks(t *testing.T, f stryvePaymentFixture, hook func(context.Context, pgx.Tx, commerce.ShipmentTransition) error) {
	t.Helper()
	ctx := database.AsSystem(context.Background())
	var order, first, second int64
	if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO commerce.orders(order_number,customer_id,organization_id,branch_id,payment_method,status,total_amount)
   SELECT order_number||'-hooks',customer_id,organization_id,branch_id,'stryve','confirmed',2.00 FROM commerce.orders WHERE id=$1 RETURNING id`, f.order).Scan(&order); err != nil {
			return err
		}
		for i, target := range []*int64{&first, &second} {
			if err := tx.QueryRow(ctx, `INSERT INTO commerce.order_shipments(order_id,organization_id,shipment_number,status,total_amount)VALUES($1,$2,$3,'confirmed',1.00)RETURNING id`, order, f.supplier, fmt.Sprintf("%d-hook-%d", order, i)).Scan(target); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM river_job WHERE kind='supplierpay.cancel_invoice' AND (args->>'invoice_id')::bigint IN(SELECT id FROM supplierpay.invoices WHERE order_id=$1)`, order); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM supplierpay.invoices WHERE order_id=$1`, order); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM commerce.orders WHERE id=$1`, order)
			return err
		})
	})
	seedInvoice := func(shipment int64, status string) {
		t.Helper()
		reference, err := supplierpay.NewSupplierReference(fmt.Sprint(shipment))
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO supplierpay.invoices(supplier_org_id,buyer_org_id,buyer_branch_id,order_id,shipment_id,connection_id,credentials_version,supplier_reference,amount,status,stryve_invoice_id,return_token_hash,paid_at)
   SELECT $1,$2,o.branch_id,o.id,$3,c.id,1,$4,1.00,$5,'hook-remote-'||($3::bigint)::text,gen_random_bytes(32),CASE WHEN $5='paid' THEN now() ELSE NULL END
   FROM commerce.orders o CROSS JOIN supplierpay.connections c WHERE o.id=$6 AND c.organization_id=$1`, f.supplier, f.buyer, shipment, reference, status, order)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	seedInvoice(first, "awaiting_payment")
	repo := supplierpayports.NewOrders(f.db).Commerce
	forced := errors.New("rollback after cancellation queue")
	repo.WithShipmentChangedHook(func(ctx context.Context, tx pgx.Tx, in commerce.ShipmentTransition) error {
		if err := hook(ctx, tx, in); err != nil {
			return err
		}
		return forced
	})
	request := commerce.APIVendorCancelRequest{OrderID: order, ShipmentID: first, VendorOrgID: f.supplier, UserID: f.user}
	if err := repo.CancelAPIVendorShipment(ctx, request); !errors.Is(err, forced) {
		t.Fatalf("expected rollback: %v", err)
	}
	assertQueued := func(want int) {
		t.Helper()
		var flags, jobs int
		if err := f.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM supplierpay.invoices WHERE order_id=$1 AND cancel_requested_at IS NOT NULL`, order).Scan(&flags); err != nil {
				return err
			}
			return tx.QueryRow(ctx, `SELECT count(*) FROM river_job WHERE kind='supplierpay.cancel_invoice' AND (args->>'invoice_id')::bigint IN(SELECT id FROM supplierpay.invoices WHERE order_id=$1)`, order).Scan(&jobs)
		}); err != nil || flags != want || jobs != want {
			t.Fatalf("flags=%d jobs=%d want=%d err=%v", flags, jobs, want, err)
		}
	}
	assertQueued(0)
	repo.WithShipmentChangedHook(hook)
	if err := repo.CancelAPIVendorShipment(ctx, request); err != nil {
		t.Fatal(err)
	}
	assertQueued(1)
	seedInvoice(second, "paid")
	if err := repo.CancelAPIOrder(ctx, commerce.APICancelRequest{OrderID: order, UserID: f.user, OrganizationID: f.buyer}); err != nil {
		t.Fatal(err)
	}
	assertQueued(2)
}
