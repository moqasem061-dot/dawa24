package postgres

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

func TestAlternativePaymentRejectsForeignBuyerAndOpenedInvoice(t *testing.T) {
	l, _, args := prepareCreate(t, "123.45")
	var publicID string
	if err := l.db.InTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT public_id::text FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&publicID)
	}); err != nil {
		t.Fatal(err)
	}
	for _, buyer := range []int64{l.fx.BuyerOrg, l.fx.BuyerOrg + 10000000} {
		err := l.jobs.SwitchPayment(database.WithTenant(context.Background(), buyer), supplierpay.SwitchPaymentRequest{PublicID: publicID, BuyerOrgID: buyer, ActorUserID: l.fx.SupplierUser, Method: "cod"}, nil)
		if err == nil {
			t.Fatal("non-needs_connection or foreign invoice accepted")
		}
	}
}
