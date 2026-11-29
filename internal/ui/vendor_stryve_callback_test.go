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
	"strings"
	"testing"
)

type callbackSettingsStub struct {
	stubPay
	changed int
}

func (s *callbackSettingsStub) ChangeCallback(context.Context, supplierpay.Actor, supplierpay.StepUp, bool) (string, error) {
	s.changed++
	return "https://example.test/webhooks/stryve/SECRET-callback", nil
}
func (s *callbackSettingsStub) CallbackConfigured(context.Context, int64) (bool, error) {
	return true, nil
}
func TestStryveCallbackSettingsAccessAndOneTimeFlash(t *testing.T) {
	owner := authctxtest.ActorForRole("org_owner", rbac.ScopeVendor)
	owner.OrganizationID, owner.OrgID = 20, 20
	buyer := authctxtest.ActorForRole("org_owner", rbac.ScopePharmacy)
	buyer.OrganizationID, buyer.OrgID = 10, 10
	for _, tc := range []struct {
		name    string
		actor   *authctx.Actor
		allowed bool
	}{{"owner", &owner, true}, {"buyer", &buyer, false}, {"anonymous", nil, false}} {
		t.Run(tc.name, func(t *testing.T) {
			settings := &callbackSettingsStub{}
			h := &UIHandler{supplierPay: settings, supplierCallbackFlash: &callbackFlashStore{}}
			router := chi.NewRouter()
			h.registerVendorStryveRoutes(router)
			req := httptest.NewRequest("POST", stryvePath+"/callback", strings.NewReader("current_password=test"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tc.actor != nil {
				req = req.WithContext(authctx.WithActor(context.Background(), *tc.actor))
			}
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if tc.allowed {
				if w.Code != 303 || settings.changed != 1 || strings.Contains(w.Header().Get("Location"), "SECRET") {
					t.Fatalf("status=%d changes=%d", w.Code, settings.changed)
				}
				var flash *http.Cookie
				for _, cookie := range w.Result().Cookies() {
					if cookie.Name == callbackFlashCookie {
						flash = cookie
					}
				}
				if flash == nil || !flash.HttpOnly {
					t.Fatal("missing opaque flash cookie")
				}
				get := httptest.NewRequest("GET", stryvePath, nil)
				get.AddCookie(flash)
				who := supplierpay.Actor{UserID: owner.UserID, OrganizationID: 20}
				if got := h.takeCallbackFlash(httptest.NewRecorder(), get, who); !strings.Contains(got, "SECRET-callback") {
					t.Fatal("URL not shown once")
				}
				if got := h.takeCallbackFlash(httptest.NewRecorder(), get, who); got != "" {
					t.Fatal("URL shown twice")
				}
			} else if settings.changed != 0 || w.Code == 200 {
				t.Fatal("unauthorized callback change")
			}
			denied := httptest.NewRecorder()
			httpx.CSRF(true)(router).ServeHTTP(denied, req)
			if denied.Code != 403 {
				t.Fatal("settings bypassed CSRF")
			}
		})
	}
}
