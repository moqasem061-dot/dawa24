package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestSignalAmountReviewBlocksPaidAndQueuesOnce(t *testing.T) {
	l, svc, args := prepareCreate(t, "1234.55")
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	repo := NewWebhookRepository(l.db, svc.Queue)
	target, err := repo.ReturnConnection(l.ctx(), args.InvoiceID, args.SupplierOrgID)
	if err != nil || target == nil {
		t.Fatalf("target: %v", err)
	}
	var ref, remote string
	if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT supplier_reference,stryve_invoice_id FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&ref, &remote)
	}); err != nil {
		t.Fatal(err)
	}
	// A documented server callback (no signed invoice id) whose EGP amount
	// differs from the invoice's 1234.55 by one piastre.
	values := url.Values{"amount": {"1234.56"}, "paid": {"1"}, "supplier_reference": {ref}, "transaction_time": {"20261121120500"}, "signed_field_names": {stryve.CallbackSignedFields}}
	var parts []string
	for _, f := range strings.Split(values.Get("signed_field_names"), ",") {
		parts = append(parts, f+"="+values.Get(f))
	}
	mac := hmac.New(sha256.New, []byte(canaryKey))
	mac.Write([]byte(strings.Join(parts, ",")))
	values.Set("signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	signals := &supplierpay.SignalService{Repo: repo, Clock: svc.Clock, Keys: svc.Vault.SignalKeys, Invoices: svc}
	for i := 0; i < 20; i++ {
		if ok, err := signals.Receive(l.ctx(), *target, nil, "callback", values, nil); err != nil || !ok {
			t.Fatalf("receive: %v %v", ok, err)
		}
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND amount_review`, args.InvoiceID); n != 1 {
		t.Fatal("missing review flag")
	}
	if n := l.scalar(t, `SELECT count(*) FROM public.river_job WHERE kind='supplierpay.check_invoice' AND (args->>'invoice_id')::bigint=$1`, args.InvoiceID); n != 1 {
		t.Fatalf("jobs=%d", n)
	}
	l.srv.SetStatus(remote, "paid")
	if err := svc.Check(l.ctx(), supplierpay.CheckRequest{InvoiceID: args.InvoiceID, SupplierOrgID: args.SupplierOrgID, Source: supplierpay.SourceBuyer}); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='awaiting_payment'`, args.InvoiceID); n != 1 {
		t.Fatal("review did not block paid")
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.callback_receipts WHERE invoice_id=$1 AND outcome='amount_mismatch' AND signature_ok`, args.InvoiceID); n != 20 {
		t.Fatalf("receipts=%d", n)
	}
	admin := supplierpay.NewAdminService(supplierpay.AdminDeps{Repo: NewAdminRepository(l.db), Invoices: svc})
	if err := admin.ClearAmountReview(l.ctx(), args.InvoiceID, l.actor.UserID, ""); err == nil {
		t.Fatal("empty clear reason accepted")
	}
	if err := admin.ClearAmountReview(l.ctx(), args.InvoiceID, l.actor.UserID, "Verified invoice amount with supplier"); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE entity_id=$1 AND action='supplierpay.admin.amount_review_cleared'`, strconv.FormatInt(args.InvoiceID, 10)); n != 1 {
		t.Fatal("clear audit missing")
	}
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE supplierpay.invoices SET last_checked_at=now()-interval '61 seconds' WHERE id=$1`, args.InvoiceID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Check(l.ctx(), supplierpay.CheckRequest{InvoiceID: args.InvoiceID, SupplierOrgID: args.SupplierOrgID, Source: supplierpay.SourceBuyer}); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='paid'`, args.InvoiceID); n != 1 {
		t.Fatal("reviewed invoice did not settle")
	}

}
