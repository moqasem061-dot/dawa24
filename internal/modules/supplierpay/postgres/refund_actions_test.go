package postgres

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"strings"
	"testing"
)

func TestRefundRecordedDisputedAndAuditedWithoutForeignAccess(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	svc.CancelRepo = l.jobs
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	var publicID string
	var cancelRequest supplierpay.CancelRequest
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `UPDATE supplierpay.invoices SET status='paid',paid_at=now() WHERE id=$1 RETURNING public_id::text`, args.InvoiceID).Scan(&publicID); err != nil {
			return err
		}
		requests, err := l.jobs.RequestCancellation(ctx, tx, supplierpay.ShipmentCancellation{ShipmentID: l.fx.ShipmentID, SupplierOrgID: l.fx.SupplierOrg, OrderID: l.fx.OrderID, Reason: "returned", Source: supplierpay.SourceSupplier, ActorUserID: l.fx.SupplierUser})
		if err == nil && len(requests) == 1 {
			cancelRequest = requests[0]
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.CancelInvoice(l.ctx(), cancelRequest); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.refunds WHERE invoice_id=$1 AND amount=125.10 AND reason='returned' AND status='due'`, args.InvoiceID); n != 1 {
		t.Fatal("exact refund due missing")
	}
	service := supplierpay.RefundService{Invoices: svc, Repo: l.jobs}
	mark := supplierpay.RefundRequest{PublicID: publicID, SupplierOrgID: l.fx.SupplierOrg, ActorUserID: l.fx.SupplierUser, Reference: "refund-bank-123"}
	forged := mark
	forged.SupplierOrgID = l.fx.BuyerOrg
	if err := service.MarkRefunded(database.WithTenant(context.Background(), l.fx.BuyerOrg), forged); err == nil {
		t.Fatal("foreign supplier marked refunded")
	}
	long := mark
	long.Reference = strings.Repeat("ع", 101)
	if err := service.MarkRefunded(l.ctx(), long); err == nil {
		t.Fatal("long reference accepted")
	}
	if err := service.MarkRefunded(l.ctx(), mark); err != nil {
		t.Fatal(err)
	}
	if err := service.MarkRefunded(l.ctx(), mark); err != nil {
		t.Fatal("repeat mark was not idempotent")
	}
	buyerCtx := database.WithTenant(context.Background(), l.fx.BuyerOrg)
	dispute := supplierpay.RefundRequest{PublicID: publicID, BuyerOrgID: l.fx.BuyerOrg, ActorUserID: l.fx.BuyerUser}
	if err := service.ReportNotReceived(buyerCtx, dispute); err != nil {
		t.Fatal(err)
	}
	if err := service.ReportNotReceived(buyerCtx, dispute); err != nil {
		t.Fatal("repeat dispute was not idempotent")
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.refunds WHERE invoice_id=$1 AND status='disputed' AND buyer_reported_at IS NOT NULL`, args.InvoiceID); n != 1 {
		t.Fatal("dispute missing")
	}
	if n := l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE entity_id=$1 AND action='supplierpay.refund.disputed'`, fmt.Sprint(args.InvoiceID)); n != 1 {
		t.Fatal("dispute audit not unique")
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoice_events WHERE invoice_id=$1 AND note->>'refund_status'='disputed'`, args.InvoiceID); n != 1 {
		t.Fatal("dispute event not unique")
	}
}
