package postgres

import (
	"context"
	"crypto/sha256"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"strings"
	"testing"
)

func TestCallbackSettingsPersistOnlyHashAndReplaceImmediately(t *testing.T) {
	l, svc, _ := prepareCreate(t, "125.10")
	l.svc.Invoices = svc
	l.svc.Callbacks = l.repo
	svc.BaseURL = "https://dawa24.example"
	repo := NewWebhookRepository(l.db, svc.Queue)
	oldURL, err := l.svc.ChangeCallback(l.ctx(), l.actor, supplierpay.StepUp{CurrentPassword: "test"}, false)
	if err != nil {
		t.Fatal(err)
	}
	oldToken := oldURL[strings.LastIndex(oldURL, "/")+1:]
	if len(oldToken) != 43 {
		t.Fatal("callback token strength")
	}
	sum := sha256.Sum256([]byte(oldToken))
	if connection, err := repo.ResolveCallback(context.Background(), sum[:]); err != nil || connection == nil || connection.OrganizationID != l.fx.SupplierOrg {
		t.Fatalf("lookup: %v %v", connection, err)
	}
	if n := l.scalar(t, `SELECT count(*) FROM supplierpay.connections WHERE organization_id=$1 AND octet_length(callback_token_hash)=32`, l.fx.SupplierOrg); n != 1 {
		t.Fatal("hash missing")
	}
	newURL, err := l.svc.ChangeCallback(l.ctx(), l.actor, supplierpay.StepUp{CurrentPassword: "test"}, false)
	if err != nil || oldURL == newURL {
		t.Fatal("callback not replaced")
	}
	if connection, err := repo.ResolveCallback(context.Background(), sum[:]); err != nil || connection != nil {
		t.Fatal("old callback survives replacement")
	}
	if _, err := l.svc.ChangeCallback(l.ctx(), l.actor, supplierpay.StepUp{CurrentPassword: "test"}, true); err != nil {
		t.Fatal(err)
	}
	if configured, err := l.svc.CallbackConfigured(l.ctx(), l.fx.SupplierOrg); err != nil || configured {
		t.Fatal("callback not removed")
	}
	if n := l.scalar(t, `SELECT count(*) FROM platform.audit_log WHERE organization_id=$1 AND action='supplierpay.callback.changed' AND (COALESCE("before"::text,'') LIKE '%'||$2||'%' OR COALESCE("after"::text,'') LIKE '%'||$2||'%')`, l.fx.SupplierOrg, oldToken); n != 0 {
		t.Fatal("callback token in audit")
	}
}
