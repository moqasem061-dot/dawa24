package ui

import (
	"context"
	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx/authctxtest"
	"github.com/moqasem061-dot/dawa24/internal/platform/httpx"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type adminStryveRepo struct{ calls int }

func (r *adminStryveRepo) ClearAmountReview(context.Context, int64, int64, string) error {
	r.calls++
	return nil
}

func (r *adminStryveRepo) AdminOverview(context.Context, supplierpay.AdminInvoiceFilter) (supplierpay.AdminOverview, error) {
	return supplierpay.AdminOverview{Connections: []supplierpay.AdminConnection{{OrganizationID: 20, SupplierName: i18n.Text{"ar": "مورد", "en": "Supplier"}, Status: supplierpay.ConnActive}}}, nil
}
func (r *adminStryveRepo) Suspend(context.Context, supplierpay.AdminSuspension) error {
	r.calls++
	return nil
}
func (r *adminStryveRepo) Unsuspend(context.Context, int64, int64) error { r.calls++; return nil }
func (r *adminStryveRepo) AdminCheckTarget(context.Context, int64, int64) (*supplierpay.Invoice, error) {
	return &supplierpay.Invoice{ID: 5, SupplierOrgID: 20}, nil
}

func TestAdminStryveAccessAndCSRFMatrix(t *testing.T) {
	admin := authctxtest.ActorForRole("super_admin", rbac.ScopeAdmin)
	vendor := authctxtest.ActorForRole("org_owner", rbac.ScopeVendor)
	vendor.OrganizationID, vendor.OrgID = 20, 20
	buyer := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	buyer.OrganizationID, buyer.OrgID = 10, 10
	noPermission := authctxtest.SyntheticActor(9, true)
	for _, tc := range []struct {
		name    string
		actor   *authctx.Actor
		allowed bool
	}{{"admin", &admin, true}, {"supplier", &vendor, false}, {"buyer", &buyer, false}, {"staff without permission", &noPermission, false}, {"anonymous", nil, false}} {
		for _, route := range []struct{ method, path, form string }{{"GET", adminStryvePath, ""}, {"POST", adminStryvePath + "/switch", "enabled=true"}, {"POST", adminStryvePath + "/connections/20/suspend", "reason_ar=review&reason_en=review"}, {"POST", adminStryvePath + "/connections/20/unsuspend", ""}, {"POST", adminStryvePath + "/invoices/5/check", ""}, {"POST", adminStryvePath + "/invoices/5/amount-review/clear", "reason=verified"}} {
			t.Run(tc.name+route.path, func(t *testing.T) {
				h, _, checks, _ := buyerStryveHarness()
				repo := &adminStryveRepo{}
				h.supplierAdmin = supplierpay.NewAdminService(supplierpay.AdminDeps{Repo: repo, Invoices: h.supplierInvoices, SetFlag: func(context.Context, string, bool, int64) error { repo.calls++; return nil }})
				router := chi.NewRouter()
				h.registerAdminStryveRoutes(router)
				req := httptest.NewRequest(route.method, route.path, strings.NewReader(route.form))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				if tc.actor != nil {
					req = req.WithContext(authctx.WithActor(context.Background(), *tc.actor))
				}
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if tc.allowed {
					want := 303
					if route.method == "GET" {
						want = 200
					}
					if w.Code != want {
						t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
					}
				} else if w.Code == 200 || repo.calls != 0 || checks.calls != 0 {
					t.Fatalf("unauthorized admin action status=%d", w.Code)
				}
				if route.method == "POST" {
					denied := httptest.NewRecorder()
					httpx.CSRF(true)(router).ServeHTTP(denied, req)
					if denied.Code != http.StatusForbidden {
						t.Fatal("admin mutation accepted without CSRF")
					}
				}
			})
		}
	}
}
