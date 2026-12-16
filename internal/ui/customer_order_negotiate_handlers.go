package ui

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/modules/catalog"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/org"
	"github.com/moqasem061-dot/dawa24/internal/platform/authctx"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// negotiationVariantOK reports whether v is an active variant the supplier has
// opened to price negotiation.
func negotiationVariantOK(v *catalog.ProductVariant) bool {
	return v != nil && v.ID > 0 && v.OrganizationID > 0 && v.ProductID > 0 &&
		v.IsNegotiable && v.Status == catalog.StatusActive && v.DeletedAt == nil
}

// branchBelongsToOrg reports whether b is a live branch of the organization.
func branchBelongsToOrg(b *org.Branch, orgID int64) bool {
	return b != nil && orgID > 0 && b.OrganizationID == orgID &&
		b.Status != "inactive" && b.Status != "suspended"
}

func (h *UIHandler) CustomerNegotiateOrderSubmit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor, ok := authctx.From(ctx)
	if !ok {
		http.Redirect(w, r, "/auth/login?redirect=/catalog", http.StatusSeeOther)
		return
	}

	if err := r.ParseForm(); err != nil {
		h.redirectWithNotice(w, r, "/catalog", "error", i18n.T(langOf(r), "common.form_invalid"))
		return
	}

	variantID, _ := strconv.ParseInt(r.PostFormValue("variant_id"), 10, 64)
	qty, _ := strconv.Atoi(r.PostFormValue("qty"))
	if qty <= 0 {
		qty = 1
	}

	proposedPriceStr := r.PostFormValue("proposed_price")
	proposedPrice, err := money.Parse(proposedPriceStr)
	if err != nil || proposedPrice.IsZero() || proposedPrice.IsNegative() {
		h.redirectWithNotice(w, r, "/catalog", "error", i18n.T(langOf(r), "customer.order.negotiate_invalid_price"))
		return
	}

	notes := strings.TrimSpace(r.PostFormValue("notes"))
	if notes == "" {
		notes = fmt.Sprintf(i18n.T(langOf(r), "customer.order.negotiate_notes_default"), proposedPrice.String(), qty)
	}

	var branchID *int64
	if bStr := r.PostFormValue("branch_id"); bStr != "" {
		if bID, err := strconv.ParseInt(bStr, 10, 64); err == nil && bID > 0 {
			branchID = &bID
		}
	}
	if branchID == nil {
		if buying, ok := authctx.BuyingBranchFrom(ctx); ok && buying.Active != nil && *buying.Active > 0 {
			branchID = buying.Active
		} else if actor.BranchID != nil && *actor.BranchID > 0 {
			branchID = actor.BranchID
		}
	}

	// The product, the supplier and the delivery branch are all checked here
	// (audit M9). Nothing downstream re-derives them for a negotiation: the
	// supplier is taken from the variant, never from the form, and the branch
	// must be one of the buyer's own.
	if h.catSvc == nil || h.orgSvc == nil || h.commSvc == nil {
		h.redirectWithNotice(w, r, "/catalog", "error", i18n.T(langOf(r), "customer.order.negotiate_service_unavailable"))
		return
	}
	var variant *catalog.ProductVariant
	if variantID > 0 {
		if v, err := h.catSvc.GetVariant(database.AsSystem(ctx), variantID); err == nil {
			variant = v
		}
	}
	if !negotiationVariantOK(variant) {
		h.redirectWithNotice(w, r, "/catalog", "error", i18n.T(langOf(r), "customer.order.negotiate_variant_invalid"))
		return
	}
	if branchID != nil {
		b, err := h.orgSvc.GetBranch(ctx, *branchID)
		if err != nil || !branchBelongsToOrg(b, actor.OrganizationID) {
			h.redirectWithNotice(w, r, "/catalog", "error", i18n.T(langOf(r), "customer.order.negotiate_branch_invalid"))
			return
		}
	}
	productID := variant.ProductID
	vendorOrgID := variant.OrganizationID // the form's vendor_org_id is ignored
	prodName := i18n.Text{"ar": i18n.TDefault("w4_ui.s_68_68"), "en": "Negotiated Medicine"}
	if len(variant.Name) > 0 {
		prodName = variant.Name
	}

	paymentMethod := r.PostFormValue("payment_method")
	if paymentMethod == "" {
		paymentMethod = commerce.DefaultPaymentMethod
	}

	pIDPtr := &productID
	vIDPtr := &variantID

	input := commerce.CheckoutInput{
		CustomerID:       actor.UserID,
		CustomerOrgID:    actor.OrganizationID,
		CustomerOrgType:  actor.OrgType,
		BranchID:         branchID,
		PaymentMethod:    paymentMethod,
		Notes:            notes,
		IsNegotiation:    true,
		NegotiationNotes: notes,
		Items: []commerce.CheckoutLineItem{
			{
				ProductVariantID:  vIDPtr,
				ProductID:         pIDPtr,
				VendorOrgID:       vendorOrgID,
				ProductName:       prodName,
				Quantity:          qty,
				UnitPrice:         proposedPrice,
				ProposedUnitPrice: proposedPrice,
				IsNegotiated:      true,
			},
		},
	}

	order, err := h.commSvc.Checkout(ctx, input)
	if err != nil {
		h.log.ErrorContext(ctx, "failed to submit negotiation order", "error", err, "variant_id", variantID)
		h.redirectWithNotice(w, r, "/catalog", "error", fmt.Sprintf(i18n.T(langOf(r), "customer.order.negotiate_error"), h.safeMessage(err, langOf(r))))
		return
	}

	if order != nil {
		custOrgName := ""
		if actor.OrganizationID > 0 {
			custOrgName = h.resolveOrgName(ctx, actor.OrganizationID)
		}
		h.safeGo("notify-negotiation-offer", func() {
			h.notifyNegotiationOffer(context.Background(), vendorOrgID, custOrgName, order.OrderNumber, proposedPrice)
		})
	}

	h.redirectWithNotice(w, r, fmt.Sprintf("/orders/%d", order.ID), "success", i18n.T(langOf(r), "customer.order.negotiate_success"))
}

// enrichOrderPricing populates retail list prices, discount percentages, and offer links
// for display on order detail views when historical snapshots were omitted.
