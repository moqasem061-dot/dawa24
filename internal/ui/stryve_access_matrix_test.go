package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

func TestStryveBuyerRouteAccessMatrix(t *testing.T) {
	owner := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	owner.OrganizationID, owner.OrgID = 10, 10
	foreign := owner
	foreign.OrganizationID, foreign.OrgID = 11, 11
	supplier := authctxtest.ActorForRole("org_owner", rbac.ScopeVendor)
	supplier.OrganizationID, supplier.OrgID = 20, 20
	buyingSupplier := supplier
	buyingSupplier.OrganizationID, buyingSupplier.OrgID = 10, 10
	// Synthetic actor deliberately exercises the permission gate itself.
	noPermission := authctxtest.SyntheticActor(3, false)
	noPermission.OrganizationID, noPermission.OrgID, noPermission.Scope = 10, 10, rbac.ScopePharmacy
	admin := authctxtest.ActorForRole("super_admin", rbac.ScopeAdmin)
	for _, tc := range []struct {
		name    string
		actor   *authctx.Actor
		allowed bool
	}{
		{"owner", &owner, true}, {"supplier buying", &buyingSupplier, true}, {"other buyer", &foreign, false},
		{"other supplier", &supplier, false}, {"without permission", &noPermission, false}, {"admin", &admin, false}, {"anonymous", nil, false},
	} {
		for _, route := range []struct{ method, action string }{{"POST", "pay"}, {"GET", "go"}, {"POST", "check"}, {"POST", "method"}, {"GET", "number"}, {"POST", "number"}, {"POST", "refund-not-received"}} {
			t.Run(tc.name+"/"+route.action, func(t *testing.T) {
				_, repo, checks, router := buyerStryveHarness()
				path := "/customer/orders/" + invoicePublicID + "/stryve/" + route.action
				if route.action == "number" {
					path = stryveNumberPath(invoicePublicID)
				}
				req := httptest.NewRequest(route.method, path, nil)
				if tc.actor != nil {
					req = req.WithContext(authctx.WithActor(context.Background(), *tc.actor))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if tc.allowed {
					want := 303
					if route.action == "go" || route.action == "number" && route.method == "GET" {
						want = 200
					}
					if w.Code != want {
						t.Fatalf("allowed request status=%d want %d", w.Code, want)
					}
				} else {
					if w.Code == 200 || strings.Contains(w.Body.String(), "https://pay.example") {
						t.Fatal("unauthorized actor saw payment data")
					}
					if checks.calls != 0 || repo.consumed || repo.switched != nil || repo.refundAction != nil {
						t.Fatal("unauthorized request changed state")
					}
				}
			})
		}
	}
}

func TestStryveBuyerPostsRequireCSRF(t *testing.T) {
	_, repo, checks, router := buyerStryveHarness()
	protected := httpx.CSRF(true)(router)
	actor := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	actor.OrganizationID, actor.OrgID = 10, 10
	for _, action := range []string{"pay", "check", "method", "number", "refund-not-received"} {
		path := "/customer/orders/" + invoicePublicID + "/stryve/" + action
		if action == "number" {
			path = stryveNumberPath(invoicePublicID)
		}
		req := httptest.NewRequest("POST", path, nil).WithContext(authctx.WithActor(context.Background(), actor))
		w := httptest.NewRecorder()
		protected.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden || repo.consumed || checks.calls != 0 || repo.switched != nil {
			t.Fatalf("missing CSRF accepted: %s status=%d", action, w.Code)
		}
	}
}
