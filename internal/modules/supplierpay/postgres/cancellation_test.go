package postgres

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
	"testing"
)

type unconfirmedCancel struct{ stryve.Client }

func (c unconfirmedCancel) CancelInvoice(context.Context, stryve.Credentials, stryve.InvoiceRef) (stryve.CancelResult, error) {
	return stryve.CancelResult{}, nil
}

func TestCancellationRequiresProviderConfirmationAndRecordsHistory(t *testing.T) {
	for _, scenario := range []string{"cancelled", "down", "ack still pending", "undocumented", "paid during cancel"} {
		t.Run(scenario, func(t *testing.T) {
			l, svc, args := prepareCreate(t, "125.10")
			svc.CancelRepo = l.jobs
			if err := svc.CreateInvoice(l.ctx(), args); err != nil {
				t.Fatal(err)
			}
			requests := l.srv.RequestsTo("/payments/invoices/create")
			_ = requests
			var remote string
			if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT stryve_invoice_id FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&remote)
			}); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "down":
				l.srv.SetPathMode("/payments/invoices/cancel", fake.Mode500)
			case "ack still pending":
				svc.Client = unconfirmedCancel{svc.Client}
			case "undocumented":
				l.srv.SetPathMode("/payments/invoices/cancel", fake.ModeSuccessFalse)
			case "paid during cancel":
				l.srv.SetStatus(remote, "paid")
				svc.Client = unconfirmedCancel{svc.Client}
			}
			var request supplierpay.CancelRequest
			if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
				rows, err := l.jobs.RequestCancellation(ctx, tx, supplierpay.ShipmentCancellation{ShipmentID: l.fx.ShipmentID, SupplierOrgID: l.fx.SupplierOrg, OrderID: l.fx.OrderID, Reason: "cancelled", Source: supplierpay.SourceSupplier, ActorUserID: l.fx.SupplierUser})
				if err == nil && len(rows) == 1 {
					request = rows[0]
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if request.InvoiceID == 0 {
				t.Fatal("no cancel work")
			}
			err := svc.CancelInvoice(l.ctx(), request)
			want := "awaiting_payment"
			if scenario == "cancelled" {
				want = "cancelled"
			} else if scenario == "paid during cancel" {
				want = "refund_due"
			} else {
				var retry *supplierpay.InvoiceRetry
				if !errors.As(err, &retry) {
					t.Fatalf("missing retry: %v", err)
				}
			}
			if want != "awaiting_payment" && err != nil {
				t.Fatal(err)
			}
			var status string
			if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT status FROM supplierpay.invoices WHERE id=$1 AND cancel_requested_at IS NOT NULL`, args.InvoiceID).Scan(&status)
			}); err != nil || status != want {
				t.Fatalf("status=%s want=%s err=%v", status, want, err)
			}
			if want != "awaiting_payment" && l.scalar(t, `SELECT count(*) FROM supplierpay.invoice_events WHERE invoice_id=$1 AND to_status=$2`, args.InvoiceID, want) != 1 {
				t.Fatal("missing transition event")
			}
			if want != "awaiting_payment" && l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE entity_id=$1 AND action=$2`, fmt.Sprint(args.InvoiceID), "supplierpay.invoice."+want) != 1 {
				t.Fatal("missing transition audit")
			}
		})
	}
}
