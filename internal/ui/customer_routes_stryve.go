package ui

import (
	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/rbac"
)

// Existing invoices remain payable while the runtime switch blocks new checkouts.
func (h *UIHandler) registerCustomerStryveRoutes(g chi.Router) {
	if h.supplierInvoices == nil {
		return
	}
	g.Group(func(b chi.Router) {
		b.Use(authctx.RequireCapability(rbac.BuyOrderCreate))
		b.Post("/customer/orders/{shipment}/stryve/pay", h.CustomerStryvePay)
		b.Post("/customer/orders/{shipment}/stryve/method", h.CustomerStryveMethod)
		b.Get("/customer/orders/{shipment}/stryve/go", h.CustomerStryveGo)
		b.Get("/customer/payments/stryve/number", h.CustomerStryveNumber)
		b.Post("/customer/payments/stryve/number", h.CustomerStryveNumber)
	})
	g.With(authctx.RequireCapability(rbac.BuyOrderView)).Post("/customer/orders/{shipment}/stryve/check", h.CustomerStryveCheck)
	g.With(authctx.RequireCapability(rbac.BuyOrderView)).Post("/customer/orders/{shipment}/stryve/refund-not-received", h.CustomerStryveRefundNotReceived)
}
