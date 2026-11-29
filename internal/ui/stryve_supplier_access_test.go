package ui

import (
	"context"
	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"net/http"
	"net/http/httptest"
	"testing"
)

type supplierInvoicesStub struct{}

func (supplierInvoicesStub) NeedsConnection(context.Context, int64, int64) (bool, error) {
	return false, nil
}
func (supplierInvoicesStub) SupplierInvoices(_ context.Context, orgID int64, ids []int64) ([]supplierpay.Invoice, error) {
	if orgID == 20 && len(ids) == 1 && ids[0] == 55 {
		return []supplierpay.Invoice{{ID: 5, SupplierOrgID: 20, ShipmentID: 55}}, nil
	}
	return nil, nil
}

func TestStryveSupplierCheckAccessMatrix(t *testing.T) {
	owner := authctxtest.ActorForRole("org_owner", rbac.ScopeVendor)
	owner.OrganizationID, owner.OrgID = 20, 20
	foreign := owner
	foreign.OrganizationID, foreign.OrgID = 21, 21
	buyer := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	buyer.OrganizationID, buyer.OrgID = 10, 10
	admin := authctxtest.ActorForRole("super_admin", rbac.ScopeAdmin)
	noPermission := authctxtest.SyntheticActor(3, false)
	noPermission.OrganizationID, noPermission.OrgID, noPermission.Scope = 20, 20, rbac.ScopeVendor
	for _, tc := range []struct {
		name    string
		actor   *authctx.Actor
		allowed bool
	}{{"owner", &owner, true}, {"foreign", &foreign, false}, {"buyer", &buyer, false}, {"admin", &admin, false}, {"no permission", &noPermission, false}, {"anonymous", nil, false}} {
		for _, action := range []string{"check", "refunded"} {
			t.Run(tc.name+"/"+action, func(t *testing.T) {
				h, _, checks, _ := buyerStryveHarness()
				h.supplierPay = &supplierpay.ConnectionService{}
				h.supplierInvoices.SupplierRead = supplierInvoicesStub{}
				refunds := &buyerInvoices{}
				h.supplierInvoices.Refunds = &supplierpay.RefundService{Invoices: h.supplierInvoices, Repo: refunds}
				router := chi.NewRouter()
				h.registerVendorStryveRoutes(router)
				req := httptest.NewRequest("POST", "/vendor/orders/55/stryve/"+action, nil)
				if tc.actor != nil {
					req = req.WithContext(authctx.WithActor(context.Background(), *tc.actor))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if tc.allowed {
					if w.Code != 303 || action == "check" && checks.calls != 1 || action == "refunded" && refunds.refundAction == nil {
						t.Fatalf("status=%d checks=%d", w.Code, checks.calls)
					}
				} else if w.Code == 200 || checks.calls != 0 || refunds.refundAction != nil {
					t.Fatalf("unauthorized check status=%d checks=%d", w.Code, checks.calls)
				}
				blocked := httptest.NewRecorder()
				httpx.CSRF(true)(router).ServeHTTP(blocked, req)
				if blocked.Code != http.StatusForbidden {
					t.Fatal("supplier check accepted missing CSRF")
				}
			})
		}
	}
}
