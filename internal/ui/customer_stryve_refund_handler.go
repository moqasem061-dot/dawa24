package ui

import (
	"fmt"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"net/http"
)

func (h *UIHandler) CustomerStryveRefundNotReceived(w http.ResponseWriter, r *http.Request) {
	invoice, actor, ok := h.buyerStryveInvoice(w, r)
	if !ok {
		return
	}
	if h.supplierInvoices.Refunds == nil {
		http.NotFound(w, r)
		return
	}
	err := h.supplierInvoices.Refunds.ReportNotReceived(database.WithTenant(r.Context(), invoice.BuyerOrgID), supplierpay.RefundRequest{PublicID: invoice.PublicID, BuyerOrgID: invoice.BuyerOrgID, ActorUserID: actor.UserID, BoundBranchID: actor.BoundBranchID})
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/orders/%d", invoice.OrderID), http.StatusSeeOther)
}
