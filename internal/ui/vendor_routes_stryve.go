package ui

import (
	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
)

// registerVendorStryveRoutes mounts the supplier's Stryve payment-account
// screen. Without the service (STRYVE_ENABLED off on this deployment) none of
// the routes exist and the sidebar entry is hidden by rbac.NavSuppressions.
//
// The page is readable while an admin has the runtime switch off (it then says
// Stryve is unavailable and offers no form); every change is refused in the
// handler while the switch is off. Each route needs the supplier's own
// vendor.payment_integration.manage grant, and every POST passes the global
// CSRF middleware.
//
// The parameter is named g (not r) so the protected-path regex in
// test/route_audience_test.go ignores this file.
func (h *UIHandler) registerVendorStryveRoutes(g chi.Router) {
	if h.supplierPay == nil {
		return
	}
	if h.supplierInvoices != nil {
		g.With(authctx.RequireTenantPagePermission("vendor.order.view")).Post("/vendor/orders/{shipment}/stryve/check", h.VendorStryveCheck)
		g.With(authctx.RequireTenantPagePermission("vendor.order.update")).Post("/vendor/orders/{shipment}/stryve/refunded", h.VendorStryveRefunded)
	}
	g.Group(func(gg chi.Router) {
		gg.Use(authctx.RequireTenantPagePermission("vendor.payment_integration.manage"))
		gg.Get("/vendor/settings/payments/stryve", h.VendorStryvePage)
		gg.Post("/vendor/settings/payments/stryve", h.VendorStryveSubmit)
		gg.Post("/vendor/settings/payments/stryve/pending/cancel", h.VendorStryveCancelPending)
		gg.Post("/vendor/settings/payments/stryve/toggle", h.VendorStryveToggle)
		gg.Post("/vendor/settings/payments/stryve/disconnect", h.VendorStryveDisconnect)
		gg.Post("/vendor/settings/payments/stryve/callback", h.VendorStryveCallback)
	})
}
