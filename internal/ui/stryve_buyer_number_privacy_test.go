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

func TestStryveNumberLookupOnlyAfterPayAndGoCannotBypass(t *testing.T) {
	h, _, _, router := buyerStryveHarness()
	numbers := &buyerNumbersStub{}
	h.supplierInvoices.Numbers = numbers
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.OrgID, actor.OrganizationID = 10, 10
	for _, path := range []string{stryveGoPath(invoicePublicID), stryveNumberPath(invoicePublicID)} {
		req := httptest.NewRequest("GET", path, nil).WithContext(authctx.WithActor(context.Background(), actor))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if strings.Contains(w.Body.String(), "https://pay.example") {
			t.Fatal("unconfirmed buyer bypassed number gate")
		}
	}
	if numbers.resolveCalls != 0 {
		t.Fatal("lookup before Pay")
	}
	req := httptest.NewRequest("POST", "/customer/orders/"+invoicePublicID+"/stryve/pay", nil).WithContext(authctx.WithActor(context.Background(), actor))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if numbers.resolveCalls != 1 || w.Code != 303 || w.Header().Get("Location") != stryveNumberPath(invoicePublicID) {
		t.Fatalf("missing number gate status=%d", w.Code)
	}
}
