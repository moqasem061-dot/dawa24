package ui

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

func (h *UIHandler) vendorStryveContext(ctx context.Context, supplierOrgID int64, shipments []*commerce.OrderShipment) context.Context {
	if h.supplierInvoices == nil || h.supplierInvoices.SupplierRead == nil {
		return ctx
	}
	ids := make([]int64, 0, len(shipments))
	for _, shipment := range shipments {
		if shipment != nil {
			ids = append(ids, shipment.ID)
		}
	}
	invoices, err := h.supplierInvoices.SupplierRead.SupplierInvoices(database.WithTenant(ctx, supplierOrgID), supplierOrgID, ids)
	if err != nil {
		h.logLoadErr(ctx, "supplier Stryve invoice statuses", err)
		return ctx
	}
	return pages.WithVendorStryveInvoices(ctx, invoices)
}

func (h *UIHandler) vendorStryveInvoice(w http.ResponseWriter, r *http.Request) (supplierpay.Invoice, authctx.Actor, bool) {
	noStore(w)
	actor, ok := authctx.From(r.Context())
	if !ok || actor.IsStaff || !actor.IsVendor() || actor.OrganizationID <= 0 || h.supplierInvoices == nil || h.supplierInvoices.SupplierRead == nil {
		http.NotFound(w, r)
		return supplierpay.Invoice{}, actor, false
	}
	shipmentID, err := strconv.ParseInt(chi.URLParam(r, "shipment"), 10, 64)
	if err != nil || shipmentID <= 0 {
		http.NotFound(w, r)
		return supplierpay.Invoice{}, actor, false
	}
	ctx := database.WithTenant(r.Context(), actor.OrganizationID)
	invoices, err := h.supplierInvoices.SupplierRead.SupplierInvoices(ctx, actor.OrganizationID, []int64{shipmentID})
	if err != nil {
		h.renderError(w, r, err)
		return supplierpay.Invoice{}, actor, false
	}
	if len(invoices) != 1 {
		http.NotFound(w, r)
		return supplierpay.Invoice{}, actor, false
	}
	return invoices[0], actor, true
}

func (h *UIHandler) VendorStryveCheck(w http.ResponseWriter, r *http.Request) {
	invoice, actor, ok := h.vendorStryveInvoice(w, r)
	if !ok {
		return
	}
	ctx := database.WithTenant(r.Context(), actor.OrganizationID)
	if err := h.supplierInvoices.Check(ctx, supplierpay.CheckRequest{InvoiceID: invoice.ID, SupplierOrgID: actor.OrganizationID, ActorUserID: actor.UserID, Source: supplierpay.SourceSupplier}); err != nil {
		h.supplierInvoices.Log.WarnContext(ctx, "supplierpay: supplier check failed", "invoice_id", invoice.ID, "error", err)
	}
	http.Redirect(w, r, fmt.Sprintf("/vendor/orders/%d", invoice.ShipmentID), http.StatusSeeOther)
}

func (h *UIHandler) VendorStryveRefunded(w http.ResponseWriter, r *http.Request) {
	invoice, actor, ok := h.vendorStryveInvoice(w, r)
	if !ok {
		return
	}
	if h.supplierInvoices.Refunds == nil {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.NotFound(w, r)
		return
	}
	err := h.supplierInvoices.Refunds.MarkRefunded(database.WithTenant(r.Context(), actor.OrganizationID), supplierpay.RefundRequest{PublicID: invoice.PublicID, SupplierOrgID: actor.OrganizationID, ActorUserID: actor.UserID, Reference: r.FormValue("reference")})
	if err != nil {
		h.renderError(w, r, err)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/vendor/orders/%d", invoice.ShipmentID), http.StatusSeeOther)
}
