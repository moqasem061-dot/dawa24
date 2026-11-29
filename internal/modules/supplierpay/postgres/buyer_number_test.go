package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"sync"
	"testing"
	"time"
)

func TestBuyerNumberLimitsSerializePerBranch(t *testing.T) {
	l := newLifecycle(t)
	target := supplierpay.NumberTarget{BuyerOrgID: l.fx.BuyerOrg, BuyerBranchID: l.fx.BuyerBranch, ActorUserID: l.fx.BuyerUser}
	ctx := database.WithTenant(context.Background(), l.fx.BuyerOrg)
	for _, tc := range []struct {
		kind  string
		limit int
	}{{"auto", 10}, {"typed", 3}} {
		t.Run(tc.kind, func(t *testing.T) {
			var wg sync.WaitGroup
			errs := make(chan error, 20)
			for range 20 {
				wg.Go(func() {
					errs <- l.repo.ReserveNumberLookup(ctx, supplierpay.NumberLookup{Target: target, Suffix: "678", Kind: tc.kind, At: time.Now()})
				})
			}
			wg.Wait()
			close(errs)
			allowed := 0
			for err := range errs {
				if err == nil {
					allowed++
				}
			}
			if allowed != tc.limit {
				t.Fatalf("allowed=%d want=%d", allowed, tc.limit)
			}
		})
	}
	foreign := target
	foreign.BuyerOrgID = l.fx.SupplierOrg
	if err := l.repo.ReserveNumberLookup(database.WithTenant(context.Background(), foreign.BuyerOrgID), supplierpay.NumberLookup{Target: foreign, Suffix: "678", Kind: "typed", At: time.Now()}); err == nil {
		t.Fatal("foreign branch lookup allowed")
	}
}

func TestBuyerNumberUsesSupplierCredentialsAndStoresOnlyBuyerNumber(t *testing.T) {
	l, invoiceSvc, args := prepareCreate(t, "125.10")
	if err := invoiceSvc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	buyerCtx := database.WithTenant(context.Background(), l.fx.BuyerOrg)
	var publicID string
	if err := l.db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE commerce.orders SET branch_id=$2 WHERE id=$1`, l.fx.OrderID, l.fx.BuyerBranch); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE org.branches SET phone='01012345678' WHERE id=$1`, l.fx.BuyerBranch); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT public_id::text FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&publicID)
	}); err != nil {
		t.Fatal(err)
	}
	invoice, err := l.repo.BuyerInvoice(buyerCtx, l.fx.BuyerOrg, publicID)
	if err != nil {
		t.Fatal(err)
	}
	numbers := &supplierpay.BuyerNumberService{Repo: l.repo, Client: l.svc.Client, Vault: l.svc.Vault(), Clock: invoiceSvc.Clock, PayHosts: []string{"signup.stryve.example"}}
	if len(l.srv.RequestsTo("/payments/check-number")) != 0 {
		t.Fatal("lookup at acceptance/create")
	}
	l.srv.SetStryveUser("01012345678", true)
	answer, err := numbers.Resolve(buyerCtx, invoice.Invoice, l.fx.BuyerUser)
	if err != nil || !answer.Found {
		t.Fatalf("resolve=%+v err=%v", answer, err)
	}
	if confirmed, err := numbers.Confirmed(buyerCtx, invoice.Invoice); err != nil || !confirmed {
		t.Fatalf("number not remembered err=%v", err)
	}
	if confirmed, err := numbers.Confirmed(l.ctx(), invoice.Invoice); err != nil || confirmed {
		t.Fatalf("supplier can read buyer confirmation: %v", err)
	}
	if _, err := l.repo.NumberCandidates(l.ctx(), supplierpay.NumberTargetFor(invoice.Invoice, l.fx.SupplierUser)); err == nil {
		t.Fatal("supplier can read buyer lookup candidates")
	}
	if err := numbers.Change(buyerCtx, supplierpay.NumberTargetFor(invoice.Invoice, l.fx.BuyerUser), "+20 111 234 5678"); err != nil {
		t.Fatal(err)
	}
	if confirmed, _ := numbers.Confirmed(buyerCtx, invoice.Invoice); confirmed {
		t.Fatal("changing number kept old confirmation")
	}
	before := len(l.srv.RequestsTo("/payments/check-number"))
	if _, err := numbers.Confirm(buyerCtx, invoice.Invoice, l.fx.BuyerUser, "invalid"); err == nil {
		t.Fatal("invalid format accepted")
	}
	if len(l.srv.RequestsTo("/payments/check-number")) != before {
		t.Fatal("invalid format sent")
	}
	answer, err = numbers.Confirm(buyerCtx, invoice.Invoice, l.fx.BuyerUser, "01112345678")
	if err != nil || answer.Found || answer.SignupURL == "" {
		t.Fatalf("signup=%+v err=%v", answer, err)
	}
	numbers.PayHosts = []string{"pay.stryve.example"}
	if _, err := numbers.Confirm(buyerCtx, invoice.Invoice, l.fx.BuyerUser, "01112345678"); err == nil {
		t.Fatal("unallowlisted signup host accepted")
	}
	if err := l.db.InReadTx(buyerCtx, func(ctx context.Context, tx pgx.Tx) error {
		var suffix string
		if err := tx.QueryRow(ctx, `SELECT number_suffix FROM supplierpay.lookup_attempts WHERE buyer_org_id=$1 ORDER BY id LIMIT 1`, l.fx.BuyerOrg).Scan(&suffix); err != nil {
			return err
		}
		if suffix != "678" {
			t.Fatalf("unexpected number receipt %q", suffix)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
