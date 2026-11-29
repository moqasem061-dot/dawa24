package ui

import (
	"fmt"
	"net/http"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

func (h *UIHandler) CustomerStryveMethod(w http.ResponseWriter, r *http.Request) {
	invoice, actor, ok := h.buyerStryveInvoice(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "طلب غير صالح. Invalid request.", http.StatusBadRequest)
		return
	}
	ctx := database.WithTenant(r.Context(), invoice.BuyerOrgID)
	walletUserID, _ := resolveTenantUserIDs(ctx, h, actor.UserID, invoice.BuyerOrgID)
	err := h.supplierInvoices.SwitchPayment(ctx, supplierpay.SwitchPaymentRequest{PublicID: invoice.PublicID,
		BuyerOrgID: invoice.BuyerOrgID, BoundBranchID: actor.BoundBranchID, ActorUserID: actor.UserID, WalletUserID: walletUserID, Method: r.FormValue("payment_method")})
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/orders/%d", invoice.OrderID), http.StatusSeeOther)
}
