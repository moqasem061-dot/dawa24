package ui

import (
	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
)

func (h *UIHandler) registerAdminStryveRoutes(g chi.Router) {
	if h.supplierAdmin == nil {
		return
	}
	g.Group(func(a chi.Router) {
		a.Use(authctx.RequirePagePermission(supplierpay.PermAdmin))
		a.Get("/admin/payments/stryve", h.AdminStryvePage)
		a.Post("/admin/payments/stryve/switch", h.AdminStryveSwitch)
		a.Post("/admin/payments/stryve/connections/{org}/suspend", h.AdminStryveSuspend)
		a.Post("/admin/payments/stryve/connections/{org}/unsuspend", h.AdminStryveUnsuspend)
		a.Post("/admin/payments/stryve/invoices/{id}/check", h.AdminStryveCheck)
		a.Post("/admin/payments/stryve/invoices/{id}/amount-review/clear", h.AdminStryveClearAmountReview)
	})
}
