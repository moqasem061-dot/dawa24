package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/queue"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

func prepareCreate(t *testing.T, amount string) (*lifecycle, *supplierpay.InvoiceService, queue.SupplierPayCreateInvoiceArgs) {
	t.Helper()
	l := newLifecycle(t)
	connectForAcceptance(t, l)
	svc := acceptanceService(t, l)
	svc.Work = l.jobs
	svc.Vault = l.svc.Vault()
	svc.Client = l.svc.Client
	svc.BaseURL = "https://dawa24.example"
	svc.PayHosts = []string{"pay.stryve.example"}
	svc.Notifier = l.notice
	svc.Dir = people{{UserID: l.fx.SupplierUser}}
	l.srv.PayHost = "pay.stryve.example"
	shipment := acceptedShipment(l)
	shipment.TotalAmount = money.MustParse(amount)
	var raw []byte
	err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		if err := svc.OnShipmentAccepted(ctx, tx, shipment); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT args FROM public.river_job WHERE kind='supplierpay.create_invoice' AND (args->>'supplier_org_id')::bigint=$1`, l.fx.SupplierOrg).Scan(&raw)
	})
	if err != nil {
		t.Fatal(err)
	}
	var args queue.SupplierPayCreateInvoiceArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		t.Fatal(err)
	}
	return l, svc, args
}

func TestInvoiceCreateKeepsExactShipmentAmount(t *testing.T) {
	for _, amount := range []string{"0.10", "1234.55", "99999.99"} {
		t.Run(amount, func(t *testing.T) {
			l, svc, args := prepareCreate(t, amount)
			if err := svc.CreateInvoice(l.ctx(), args); err != nil {
				t.Fatal(err)
			}
			requests := l.srv.RequestsTo("/payments/invoices/create")
			if len(requests) != 1 || requests[0].Fields["amount"] != amount {
				t.Fatalf("wrong amount/create count: %+v", requests)
			}
			if _, sent := requests[0].Fields["mobile_number"]; sent {
				t.Fatal("buyer number sent at acceptance")
			}
			returnURL, err := url.Parse(requests[0].Fields["return_url"])
			if err != nil || returnURL.Host != "dawa24.example" {
				t.Fatal("invalid return URL")
			}
			if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='awaiting_payment' AND next_check_at IS NOT NULL`, args.InvoiceID); n != 1 {
				t.Fatal("invoice not opened")
			}
			if err := svc.CreateInvoice(l.ctx(), args); err != nil {
				t.Fatal(err)
			}
			if len(l.srv.RequestsTo("/payments/invoices/create")) != 1 {
				t.Fatal("completed job created another invoice")
			}
		})
	}
}

func TestInvoiceCreateRetriesStryveDownWithoutLosingAcceptance(t *testing.T) {
	for _, mode := range []fake.Mode{fake.Mode500, fake.ModeSlow} {
		t.Run(string(rune('A'+mode)), func(t *testing.T) {
			l, svc, args := prepareCreate(t, "125.10")
			client, err := stryve.New(stryve.Config{BaseURL: l.srv.URL, Timeout: 100 * time.Millisecond})
			if err != nil {
				t.Fatal(err)
			}
			svc.Client = client
			l.srv.SlowFor = time.Second
			l.srv.SetPathMode("/payments/invoices/create", mode)
			err = svc.CreateInvoice(l.ctx(), args)
			var retry *supplierpay.InvoiceRetry
			if !errors.As(err, &retry) || retry.After != time.Minute {
				t.Fatalf("retry=%v", err)
			}
			if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='preparing' AND create_attempts=1 AND next_check_at>now()`, args.InvoiceID); n != 1 {
				t.Fatal("failed create lost acceptance or retry")
			}
			wantTimeout := 0
			if mode == fake.ModeSlow {
				wantTimeout = 1
			}
			if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND create_timed_out_at IS NOT NULL`, args.InvoiceID); n != wantTimeout {
				t.Fatalf("timeout recorded=%d, want %d", n, wantTimeout)
			}
		})
	}
}

type adoptionClient struct {
	stryve.Client
	answer stryve.StatusResult
}

func (c adoptionClient) CheckStatus(context.Context, stryve.Credentials, stryve.InvoiceRef) (stryve.StatusResult, error) {
	return c.answer, nil
}

func mustCred(t *testing.T, l *lifecycle, svc *supplierpay.InvoiceService, args queue.SupplierPayCreateInvoiceArgs) stryve.Credentials {
	t.Helper()
	var connectionID int64
	var version int
	if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT connection_id,credentials_version FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&connectionID, &version)
	}); err != nil {
		t.Fatal(err)
	}
	cred, err := svc.Vault.Open(l.ctx(), connectionID, args.SupplierOrgID, version)
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

// After an uncertain create, the retry resends the same supplier_reference.
// Stryve (and the fake, per the supplier-integration docs) answers with the
// existing redirect_url and no invoice_id; the client finds the id by our
// reference. Exactly one invoice exists at Stryve.
func TestInvoiceCreateRetryReusesExistingInvoice(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	var reference string
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE supplierpay.invoices SET create_attempts=1,create_timed_out_at=now() WHERE id=$1 RETURNING supplier_reference`, args.InvoiceID).Scan(&reference)
	}); err != nil {
		t.Fatal(err)
	}
	// The first create reached Stryve but its answer was lost.
	first, err := svc.Client.CreateInvoice(l.ctx(), mustCred(t, l, svc, args), stryve.CreateInvoiceRequest{SupplierReference: reference, Amount: money.MustParse("125.10"), ReturnURL: "https://dawa24.example/payments/stryve/return/x"})
	if err != nil || first.InvoiceID == "" {
		t.Fatalf("seed create: %+v %v", first, err)
	}
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	if n := len(l.srv.RequestsTo("/payments/invoices/create")); n != 2 {
		t.Fatalf("create calls = %d, want 2 (seed + retry)", n)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='awaiting_payment' AND stryve_invoice_id=$2`, args.InvoiceID, first.InvoiceID); n != 1 {
		t.Fatal("retry did not adopt the existing Stryve invoice")
	}
	var n int
	if _, err := fmt.Sscanf(first.InvoiceID, "inv-%d", &n); err != nil {
		t.Fatal(err)
	}
	if _, ok := l.srv.Invoice(fmt.Sprintf("inv-%d", n+1)); ok {
		t.Fatal("retry created a second Stryve invoice")
	}
}

func TestInvoiceCreateSignatureFailureFlagsConnection(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	l.srv.SetPathMode("/payments/invoices/create", fake.ModeInvalidSignature)
	if err := svc.CreateInvoice(l.ctx(), args); err == nil {
		t.Fatal("signature failure accepted")
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.connections WHERE organization_id=$1 AND last_error_code='signature_rejected'`, l.fx.SupplierOrg); n != 1 {
		t.Fatal("connection not flagged")
	}
	if len(l.notice.n) < 2 {
		t.Fatal("supplier and admin not alerted")
	}
}
