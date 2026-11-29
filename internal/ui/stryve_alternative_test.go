package ui

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStryveMethodUsesOwnedInvoiceAndServerWallet(t *testing.T) {
	_, repo, _, router := buyerStryveHarness()
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.OrganizationID, actor.OrgID = 10, 10
	req := httptest.NewRequest("POST", "/customer/orders/"+invoicePublicID+"/stryve/method", strings.NewReader("payment_method=wallet&wallet_user_id=99999&buyer_org_id=99999&amount=0.01"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(authctx.WithActor(context.Background(), actor))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != 303 || repo.switched == nil {
		t.Fatalf("status=%d missing switch", w.Code)
	}
	if repo.switched.WalletUserID != actor.UserID || repo.switched.BuyerOrgID != 10 || repo.switched.PublicID != invoicePublicID {
		t.Fatalf("trusted submitted ownership: %+v", repo.switched)
	}
}
