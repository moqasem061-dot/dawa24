package postgres

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

func TestInvoiceBuyerReadAndOneUseReturnIsolation(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	var publicID string
	if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT public_id::text FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&publicID)
	}); err != nil {
		t.Fatal(err)
	}
	for _, org := range []int64{l.fx.BuyerOrg, l.fx.SupplierOrg, l.fx.OtherOrg} {
		invoice, err := l.repo.BuyerInvoice(database.WithTenant(context.Background(), org), org, publicID)
		if err != nil {
			t.Fatal(err)
		}
		if (invoice != nil) != (org == l.fx.BuyerOrg) {
			t.Fatalf("org=%d buyer=%d read invoice=%v", org, l.fx.BuyerOrg, invoice != nil)
		}
	}
	token, err := l.box.Decrypt(args.ReturnTokenKeyID, args.ReturnTokenEnc, supplierpay.ReturnTokenAAD(args.SupplierOrgID, args.InvoiceID))
	if err != nil {
		t.Fatal(err)
	}
	lookup := supplierpay.ReturnLookup{BuyerOrgID: l.fx.OtherOrg, Hash: supplierpay.HashReturnToken(string(token))}
	if invoice, err := l.repo.ConsumeReturn(database.WithTenant(context.Background(), l.fx.OtherOrg), lookup); err != nil || invoice != nil {
		t.Fatalf("foreign return = %v %v", invoice, err)
	}
	lookup.BuyerOrgID = l.fx.BuyerOrg
	if invoice, err := l.repo.ConsumeReturn(database.WithTenant(context.Background(), l.fx.BuyerOrg), lookup); err != nil || invoice == nil {
		t.Fatalf("own return = %v %v", invoice, err)
	}
	if invoice, err := l.repo.ConsumeReturn(database.WithTenant(context.Background(), l.fx.BuyerOrg), lookup); err != nil || invoice != nil {
		t.Fatalf("replayed return = %v %v", invoice, err)
	}
}
