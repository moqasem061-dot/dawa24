package ui

import (
	"context"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

func (h *UIHandler) buyerStryveInvoice(w http.ResponseWriter, r *http.Request) (*supplierpay.InvoiceWork, authctx.Actor, bool) {
	return h.buyerStryveInvoiceID(w, r, chi.URLParam(r, "shipment"))
}

func (h *UIHandler) buyerStryveInvoiceID(w http.ResponseWriter, r *http.Request, publicID string) (*supplierpay.InvoiceWork, authctx.Actor, bool) {
	noStore(w)
	actor, ok := authctx.From(r.Context())
	orgID := erpActorOrg(actor)
	if !ok || actor.UserID <= 0 || actor.IsStaff || !actor.IsBuyer() || orgID <= 0 || h.supplierInvoices == nil {
		http.NotFound(w, r)
		return nil, actor, false
	}
	if _, err := uuid.Parse(publicID); err != nil {
		http.NotFound(w, r)
		return nil, actor, false
	}
	invoice, err := h.supplierInvoices.Read.BuyerInvoice(database.WithTenant(r.Context(), orgID), orgID, publicID)
	if err != nil {
		h.renderError(w, r, err)
		return nil, actor, false
	}
	if invoice == nil || (actor.BoundBranchID != nil && invoice.BuyerBranchID != *actor.BoundBranchID) {
		http.NotFound(w, r)
		return nil, actor, false
	}
	return invoice, actor, true
}

func stryveGoPath(publicID string) string { return "/customer/orders/" + publicID + "/stryve/go" }

func (h *UIHandler) CustomerStryvePay(w http.ResponseWriter, r *http.Request) {
	invoice, actor, ok := h.buyerStryveInvoice(w, r)
	if !ok {
		return
	}
	if _, err := h.supplierInvoices.PayLink(*invoice); err != nil {
		http.NotFound(w, r)
		return
	}
	if h.supplierInvoices.Numbers == nil {
		http.NotFound(w, r)
		return
	}
	answer, err := h.supplierInvoices.Numbers.Resolve(database.WithTenant(r.Context(), invoice.BuyerOrgID), invoice.Invoice, actor.UserID)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	if !answer.Found {
		http.Redirect(w, r, stryveNumberPath(invoice.PublicID), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, stryveGoPath(invoice.PublicID), http.StatusSeeOther)
}

func (h *UIHandler) CustomerStryveGo(w http.ResponseWriter, r *http.Request) {
	invoice, _, ok := h.buyerStryveInvoice(w, r)
	if !ok {
		return
	}
	link, err := h.supplierInvoices.PayLink(*invoice)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if h.supplierInvoices.Numbers == nil {
		http.NotFound(w, r)
		return
	}
	confirmed, err := h.supplierInvoices.Numbers.Confirmed(database.WithTenant(r.Context(), invoice.BuyerOrgID), invoice.Invoice)
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	if !confirmed {
		http.Redirect(w, r, stryveNumberPath(invoice.PublicID), http.StatusSeeOther)
		return
	}
	lang, dir := resolveLocale(r)
	h.renderPage(r.Context(), w, "render Stryve payment hop", pages.CustomerStryveGo(link, invoice.OrderID, lang, dir))
}

func (h *UIHandler) CustomerStryveCheck(w http.ResponseWriter, r *http.Request) {
	invoice, actor, ok := h.buyerStryveInvoice(w, r)
	if !ok {
		return
	}
	ctx := database.WithTenant(r.Context(), erpActorOrg(actor))
	if err := h.supplierInvoices.Check(ctx, supplierpay.CheckRequest{InvoiceID: invoice.ID, SupplierOrgID: invoice.SupplierOrgID, ActorUserID: actor.UserID, Source: supplierpay.SourceBuyer}); err != nil {
		h.supplierInvoices.Log.WarnContext(ctx, "supplierpay: buyer check failed", "invoice_id", invoice.ID, "error", err)
	}
	http.Redirect(w, r, fmt.Sprintf("/orders/%d", invoice.OrderID), http.StatusSeeOther)
}

// The private page context carries only buyer-safe status, amounts and public IDs.
func (h *UIHandler) buyerStryveOrderContext(ctx context.Context, orgID, orderID int64) context.Context {
	if h.supplierInvoices == nil || orgID <= 0 {
		return ctx
	}
	invoices, err := h.supplierInvoices.Read.BuyerOrderInvoices(database.WithTenant(ctx, orgID), orgID, orderID)
	if err != nil {
		h.supplierInvoices.Log.WarnContext(ctx, "supplierpay: order payment status unavailable", "order_id", orderID, "error", err)
		return ctx
	}
	if h.billSvc != nil {
		methods, err := h.billSvc.ListPlatformPaymentMethods(ctx, true)
		if err != nil {
			h.logLoadErr(ctx, "Stryve payment alternatives", err)
		} else {
			ctx = pages.WithStryveAlternatives(ctx, methods)
		}
	}
	return pages.WithStryveInvoices(ctx, invoices)
}
