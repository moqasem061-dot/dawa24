package ui

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

func (h *UIHandler) CustomerStryveReturn(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	actor, ok := authctx.From(r.Context())
	if !ok || actor.UserID <= 0 {
		http.NotFound(w, r)
		return
	}
	lang, dir := resolveLocale(r)
	neutral := func() {
		h.renderPage(r.Context(), w, "render neutral Stryve return", pages.CustomerStryveNeutral(lang, dir))
	}
	orgID := erpActorOrg(actor)
	token := chi.URLParam(r, "token")
	if h.supplierInvoices == nil || actor.IsStaff || orgID <= 0 || len(token) != 22 {
		neutral()
		return
	}
	ctx := database.WithTenant(r.Context(), orgID)
	invoice, err := h.supplierInvoices.Read.ConsumeReturn(ctx, supplierpay.ReturnLookup{BuyerOrgID: orgID, BoundBranchID: actor.BoundBranchID, Hash: supplierpay.HashReturnToken(token)})
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	if invoice == nil {
		neutral()
		return
	}
	if signals := h.supplierInvoices.Signals; signals != nil {
		target, signalErr := signals.Repo.ReturnConnection(ctx, invoice.ID, invoice.SupplierOrgID)
		if signalErr == nil && target != nil {
			_, signalErr = signals.Receive(ctx, *target, invoice, "return", r.URL.Query(), nil)
		}
		// Persisting an amount-review flag must succeed before a paid transition.
		if signalErr != nil {
			h.renderError(w, r, signalErr)
			return
		}
	}
	if err := h.supplierInvoices.Check(ctx, supplierpay.CheckRequest{InvoiceID: invoice.ID, SupplierOrgID: invoice.SupplierOrgID, ActorUserID: actor.UserID, Source: supplierpay.SourceReturn}); err != nil {
		h.supplierInvoices.Log.WarnContext(ctx, "supplierpay: return check failed", "invoice_id", invoice.ID, "error", err)
	}
	http.Redirect(w, r, fmt.Sprintf("/orders/%d", invoice.OrderID), http.StatusSeeOther)
}
