package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/features"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryve/fake"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

func TestAdminSwitchSuspensionAndSafeOverview(t *testing.T) {
	l, svc, args := prepareCreate(t, "125.10")
	if err := svc.CreateInvoice(l.ctx(), args); err != nil {
		t.Fatal(err)
	}
	restore := features.SetGlobal(nil)
	t.Cleanup(restore)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if _, err := features.Init(ctx, l.db, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	svc.Enabled = func(ctx context.Context) bool { return features.Enabled(ctx, features.KeyStryveEnabled) }
	admin := supplierpay.NewAdminService(supplierpay.AdminDeps{Repo: NewAdminRepository(l.db), Invoices: svc})
	l.srv.AddAccount(fake.Account{ClientID: "replacement-admin-test", ClientSecret: "replacement-secret", SigningKey: "replacement-signing"})
	if _, err := l.svc.Submit(l.ctx(), l.actor, l.input("replacement-admin-test", "replacement-secret", "replacement-signing")); err != nil {
		t.Fatal(err)
	}
	if err := admin.Switch(ctx, l.fx.SupplierUser, false); err != nil {
		t.Fatal(err)
	}
	eligibility, err := svc.CheckoutEligibility(ctx, []int64{l.fx.SupplierOrg})
	if err != nil || eligibility.Allowed {
		t.Fatal("runtime off allowed new checkout")
	}
	if err := admin.Suspend(ctx, supplierpay.AdminSuspension{SupplierOrgID: l.fx.SupplierOrg, ActorUserID: l.fx.SupplierUser, Reason: i18n.Text{"ar": "مراجعة", "en": "Review"}}); err != nil {
		t.Fatal(err)
	}
	ready, err := NewAdminRepository(l.db).ConnectionsReady(ctx, []int64{l.fx.SupplierOrg})
	if err != nil || ready[l.fx.SupplierOrg] {
		t.Fatal("suspended connection offered")
	}
	bad := supplierpay.AdminSuspension{SupplierOrgID: l.fx.SupplierOrg, ActorUserID: l.fx.SupplierUser, Reason: i18n.Text{"en": "missing Arabic"}}
	if err := admin.Suspend(ctx, bad); err == nil {
		t.Fatal("monolingual suspension reason accepted")
	}
	var remote string
	if err := l.db.InReadTx(l.ctx(), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT stryve_invoice_id FROM supplierpay.invoices WHERE id=$1`, args.InvoiceID).Scan(&remote)
	}); err != nil {
		t.Fatal(err)
	}
	l.srv.SetStatus(remote, "paid")
	if err := admin.Check(ctx, args.InvoiceID, l.fx.SupplierUser); err != nil {
		t.Fatal(err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.invoices WHERE id=$1 AND status='paid'`, args.InvoiceID); n != 1 {
		t.Fatal("existing invoice check stopped by switch/suspension")
	}
	if err := admin.Unsuspend(ctx, l.fx.SupplierOrg, l.fx.SupplierUser); err != nil {
		t.Fatal(err)
	}
	overview, err := admin.Overview(ctx, supplierpay.AdminInvoiceFilter{SupplierOrgID: l.fx.SupplierOrg})
	if err != nil || len(overview.Invoices) == 0 {
		t.Fatalf("overview missing invoice: %v", err)
	}
	if len(overview.Connections) != 1 || overview.Connections[0].PendingVersion == nil || overview.Connections[0].PendingEffectiveAt == nil {
		t.Fatal("pending credential replacement not visible to admin")
	}
	raw, _ := json.Marshal(overview)
	for _, secret := range []string{canaryID, canarySecret, canaryKey, "redirect_url", "return_token", "mobile_number"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("admin projection contains %q", secret)
		}
	}
	if n := l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE action IN ('supplierpay.admin.suspended','supplierpay.admin.unsuspended') AND entity_id=$1`, fmt.Sprint(l.fx.SupplierOrg)); n != 2 {
		t.Fatal("admin audit missing")
	}
	if n := l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE action='supplierpay.admin.check_requested' AND entity_id=$1`, fmt.Sprint(args.InvoiceID)); n != 1 {
		t.Fatal("admin recheck audit missing")
	}
	if filtered, err := admin.Overview(ctx, supplierpay.AdminInvoiceFilter{SupplierOrgID: l.fx.SupplierOrg, OrderNumber: "no-such-order"}); err != nil || len(filtered.Invoices) != 0 {
		t.Fatal("order-number filter ignored")
	}

}
