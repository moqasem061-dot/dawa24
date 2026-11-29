package postgres

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func acceptanceService(t *testing.T, l *lifecycle) *supplierpay.InvoiceService {
	t.Helper()
	q, err := queue.NewInsertOnly(l.db, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	return supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Repo: l.repo, Queue: q, Box: l.box, Enabled: func(context.Context) bool { return true }})
}

func acceptedShipment(l *lifecycle) supplierpay.ShipmentInfo {
	return supplierpay.ShipmentInfo{ShipmentID: l.fx.ShipmentID, ShipmentNumber: l.fx.ShipmentNumber,
		OrderID: l.fx.OrderID, SupplierOrgID: l.fx.SupplierOrg, BuyerOrgID: l.fx.BuyerOrg,
		BuyerBranchID: l.fx.BuyerBranch, TotalAmount: money.FromMinor(12510), PaymentMethod: "stryve"}
}

func connectForAcceptance(t *testing.T, l *lifecycle) {
	t.Helper()
	if _, err := l.svc.Submit(l.ctx(), l.actor, l.input(canaryID, canarySecret, canaryKey)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM public.river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, l.fx.SupplierOrg)
			return err
		})
	})
}

func TestAcceptConcurrentTransactionsCreateOneInvoiceAndJob(t *testing.T) {
	l := newLifecycle(t)
	connectForAcceptance(t, l)
	svc := acceptanceService(t, l)
	shipment := acceptedShipment(l)
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			<-start
			errs <- l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
				return svc.OnShipmentAccepted(ctx, tx, shipment)
			})
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND status<>'cancelled'`, shipment.ShipmentID); n != 1 {
		t.Fatalf("invoices=%d", n)
	}
	if n := l.scalar(t, `SELECT count(*) FROM public.river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, l.fx.SupplierOrg); n != 1 {
		t.Fatalf("jobs=%d", n)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND amount=125.10 AND status='preparing' AND credentials_version=1`, shipment.ShipmentID); n != 1 {
		t.Fatal("acceptance did not snapshot shipment total and version")
	}
	if got := len(l.srv.Requests()); got != 2 {
		t.Fatalf("acceptance contacted Stryve: calls=%d, want only 2 connection-probe calls", got)
	}
	assertEncryptedJobToken(t, l)
}

func TestAcceptInvoiceAndJobRollBackTogether(t *testing.T) {
	l := newLifecycle(t)
	connectForAcceptance(t, l)
	svc := acceptanceService(t, l)
	rollback := errors.New("rollback acceptance")
	err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		if err := svc.OnShipmentAccepted(ctx, tx, acceptedShipment(l)); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1`, l.fx.ShipmentID); n != 0 {
		t.Fatal("invoice survived rollback")
	}
	if n := l.scalar(t, `SELECT count(*) FROM public.river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, l.fx.SupplierOrg); n != 0 {
		t.Fatal("job survived rollback")
	}
}

func TestAcceptAfterConnectionChanged(t *testing.T) {
	for _, status := range []string{"off", "suspended", "disconnected"} {
		t.Run(status, func(t *testing.T) {
			l := newLifecycle(t)
			connectForAcceptance(t, l)
			err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
				if status == "suspended" {
					_, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET admin_suspended_at=now(), admin_suspension_reason='{"ar":"مراجعة","en":"Review"}' WHERE organization_id=$1`, l.fx.SupplierOrg)
					return err
				}
				_, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET status=$2 WHERE organization_id=$1`, l.fx.SupplierOrg, status)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			svc := acceptanceService(t, l)
			if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
				return svc.OnShipmentAccepted(ctx, tx, acceptedShipment(l))
			}); err != nil {
				t.Fatal(err)
			}
			want := "preparing"
			jobs := 1
			if status == "disconnected" {
				want = "needs_connection"
				jobs = 0
			}
			if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND status=$2`, l.fx.ShipmentID, want); n != 1 {
				t.Fatalf("missing %s invoice", want)
			}
			if n := l.scalar(t, `SELECT count(*) FROM public.river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, l.fx.SupplierOrg); n != jobs {
				t.Fatalf("jobs=%d, want %d", n, jobs)
			}
		})
	}
}

func TestAcceptedShipmentResumesOnlyAfterReconnectHold(t *testing.T) {
	l := newLifecycle(t)
	connectForAcceptance(t, l)
	if _, err := l.svc.Disconnect(l.ctx(), l.actor, supplierpay.DisconnectInput{StepUp: supplierpay.StepUp{CurrentPassword: "x"}}); err != nil {
		t.Fatal(err)
	}
	svc := acceptanceService(t, l)
	err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE commerce.order_shipments SET status='confirmed' WHERE id=$1`, l.fx.ShipmentID); err != nil {
			return err
		}
		return svc.OnShipmentAccepted(ctx, tx, acceptedShipment(l))
	})
	if err != nil {
		t.Fatal(err)
	}
	l.jobs.WithInvoiceResumer(svc.OnConnectionPromoted)
	if _, err := l.svc.Submit(l.ctx(), l.actor, l.input(canaryID, canarySecret, canaryKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.jobs.PromoteDue(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND status='needs_connection' AND credentials_version IS NULL`, l.fx.ShipmentID); n != 1 {
		t.Fatal("invoice resumed before hold ended")
	}
	if _, err := l.jobs.PromoteDue(context.Background(), time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE shipment_id=$1 AND status='preparing' AND credentials_version=2`, l.fx.ShipmentID); n != 1 {
		t.Fatal("invoice not resumed on held credentials")
	}
	assertEncryptedJobToken(t, l)
}

func assertEncryptedJobToken(t *testing.T, l *lifecycle) {
	t.Helper()
	var raw, hash []byte
	err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT j.args,i.return_token_hash FROM public.river_job j
			JOIN supplierpay.invoices i ON i.id=(j.args->>'invoice_id')::bigint
			WHERE j.kind='supplierpay.create_invoice' AND i.shipment_id=$1 AND i.supplier_org_id=$2`, l.fx.ShipmentID, l.fx.SupplierOrg).Scan(&raw, &hash)
	})
	if err != nil {
		t.Fatal(err)
	}
	var args queue.SupplierPayCreateInvoiceArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	token, err := l.box.Decrypt(args.ReturnTokenKeyID, args.ReturnTokenEnc, supplierpay.ReturnTokenAAD(args.SupplierOrgID, args.InvoiceID))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, token) {
		t.Fatal("plaintext return token stored in job")
	}
	if !bytes.Equal(hash, supplierpay.HashReturnToken(string(token))) {
		t.Fatal("job token does not match invoice hash")
	}
	if _, err := l.box.Decrypt(args.ReturnTokenKeyID, args.ReturnTokenEnc, supplierpay.ReturnTokenAAD(args.SupplierOrgID+1, args.InvoiceID)); err == nil {
		t.Fatal("job token opened for foreign supplier")
	}
}
