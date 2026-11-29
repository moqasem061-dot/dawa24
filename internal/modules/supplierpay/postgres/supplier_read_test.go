package postgres

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"testing"
)

func TestSupplierInvoiceProjectionIsOwnedAndContainsNoBuyerSecret(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	invoices, err := l.repo.SupplierInvoices(l.ctx(), l.fx.SupplierOrg, []int64{l.fx.ShipmentID})
	if err != nil || len(invoices) != 1 || invoices[0].SupplierReference == "" {
		t.Fatalf("supplier projection count=%d err=%v", len(invoices), err)
	}
	invoices, err = l.repo.SupplierInvoices(database.WithTenant(context.Background(), l.fx.BuyerOrg), l.fx.BuyerOrg, []int64{l.fx.ShipmentID})
	if err != nil || len(invoices) != 0 {
		t.Fatalf("foreign invoice count=%d err=%v", len(invoices), err)
	}
}
