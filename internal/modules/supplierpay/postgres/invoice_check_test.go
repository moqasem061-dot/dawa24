package postgres

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
)

func TestInvoiceManualChecksShareCooldownAndAuditPaid(t *testing.T) {
	l, svc, args := prepareCreate(t, "1234.55")
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	var remoteID string
	if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT stryve_invoice_id FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&remoteID)
	}); err != nil {
		t.Fatal(err)
	}
	l.srv.SetStatus(remoteID, "paid")
	before := len(l.srv.RequestsTo("/payments/invoices/check-status"))
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Go(func() {
			errs <- svc.Check(l.ctx(), supplierpay.CheckRequest{InvoiceID: args.InvoiceID, SupplierOrgID: args.SupplierOrgID, Source: []string{"buyer", "supplier", "admin"}[i%3], ActorUserID: l.actor.UserID})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := len(l.srv.RequestsTo("/payments/invoices/check-status")) - before; got != 1 {
		t.Fatalf("status calls=%d, want 1", got)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='paid' AND paid_at IS NOT NULL`, args.InvoiceID); n != 1 {
		t.Fatal("invoice not paid")
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoice_events WHERE invoice_id=$1 AND to_status='paid'`, args.InvoiceID); n != 1 {
		t.Fatal("paid event missing or duplicated")
	}
	if n := l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE action='supplierpay.invoice.paid' AND entity_id=$1`, fmt.Sprint(args.InvoiceID)); n != 1 {
		t.Fatal("paid audit missing or duplicated")
	}
}

func TestInvoiceCheckRejectsForeignInvoiceAnswer(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	svc.Client = adoptionClient{Client: svc.Client, answer: stryve.StatusResult{InvoiceID: "foreign", Status: stryve.StatusPaid}}
	if err := svc.Check(l.ctx(), supplierpay.CheckRequest{InvoiceID: args.InvoiceID, SupplierOrgID: args.SupplierOrgID, Source: "buyer"}); err == nil {
		t.Fatal("foreign paid answer accepted")
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='awaiting_payment' AND paid_at IS NULL`, args.InvoiceID); n != 1 {
		t.Fatal("foreign answer marked paid")
	}
}
