package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"testing"
	"time"
)

func TestCancellationWaitsForInflightCreateAndClosesLateInvoice(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	svc.CancelRepo = l.jobs
	var work *supplierpay.InvoiceWork
	if err := l.db.InTx(database.AsSystem(l.ctx()), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET create_attempts=1,next_check_at=NULL WHERE id=$1`, args.InvoiceID); err != nil {
			return err
		}
		var err error
		work, err = scanInvoiceWork(tx.QueryRow(ctx, `SELECT `+workColumns+workFrom+`WHERE i.id=$1`, args.InvoiceID))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	request := supplierpay.CancelRequest{InvoiceID: args.InvoiceID, SupplierOrgID: l.fx.SupplierOrg, ActorUserID: l.fx.SupplierUser, Source: supplierpay.SourceSupplier, Reason: "cancelled"}
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		_, err := l.jobs.RequestCancellation(ctx, tx, supplierpay.ShipmentCancellation{ShipmentID: l.fx.ShipmentID, OrderID: l.fx.OrderID, SupplierOrgID: l.fx.SupplierOrg, ActorUserID: l.fx.SupplierUser, Source: supplierpay.SourceSupplier, Reason: "cancelled"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var retry *supplierpay.InvoiceRetry
	if err := svc.CancelInvoice(l.ctx(), request); !errors.As(err, &retry) {
		t.Fatalf("uncertain in-flight create was not deferred: %v", err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='preparing'`, args.InvoiceID); n != 1 {
		t.Fatal("late create could become orphaned")
	}
	cred, err := svc.Vault.Open(l.ctx(), work.ConnectionID, l.fx.SupplierOrg, *work.CredentialsVer)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := svc.Client.CreateInvoice(l.ctx(), cred, stryve.CreateInvoiceRequest{SupplierReference: work.SupplierReference, Amount: work.Amount, ReturnURL: "https://dawa24.example/return"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.jobs.InvoiceCreated(l.ctx(), supplierpay.CreatedInvoice{Invoice: work.Invoice, Remote: remote, At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET next_check_at=now() WHERE id=$1`, args.InvoiceID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CancelInvoice(l.ctx(), request); err != nil {
		t.Fatal(err)
	}
	if remoteInvoice, ok := l.srv.Invoice(remote.InvoiceID); !ok || remoteInvoice.Status != "cancelled" {
		t.Fatal("late remote invoice not cancelled")
	}
}

func TestDisconnectCancelUnpaidEnqueuesDurableCancellation(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	svc.CancelRepo = l.jobs
	l.repo.WithConnectionCancellation(svc.OnConnectionCancelled)
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	result, err := l.svc.Disconnect(l.ctx(), l.actor, supplierpay.DisconnectInput{StepUp: supplierpay.StepUp{CurrentPassword: "x"}, CancelUnpaid: true})
	if err != nil || result.CancelRequested != 1 {
		t.Fatalf("disconnect=%+v err=%v", result, err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM public.river_job WHERE kind='supplierpay.cancel_invoice' AND (args->>'invoice_id')::bigint=$1`, args.InvoiceID); n != 1 {
		t.Fatal("cancel job missing")
	}
	if err := svc.CancelInvoice(l.ctx(), supplierpay.CancelRequest{InvoiceID: args.InvoiceID, SupplierOrgID: l.fx.SupplierOrg, Source: supplierpay.SourceSupplier, Reason: "cancelled", ActorUserID: l.fx.SupplierUser}); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='cancelled'`, args.InvoiceID); n != 1 {
		t.Fatal("disconnect invoice not cancelled")
	}
}
