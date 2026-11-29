package ui

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"github.com/moqasem061-dot/dawa24/internal/ui/pages"
)

func (h *UIHandler) stryveCheckoutAllowed(ctx context.Context, items []commerce.CheckoutLineItem) bool {
	if h.supplierInvoices == nil {
		return false
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.VendorOrgID)
	}
	eligibility, err := h.supplierInvoices.CheckoutEligibility(ctx, ids)
	return err == nil && eligibility.Allowed
}

func (h *UIHandler) stryveCheckoutMethods(ctx context.Context, cart *commerce.Cart, methods []*billing.PlatformPaymentMethod, lang string) ([]*billing.PlatformPaymentMethod, pages.CheckoutExtras) {
	var extras pages.CheckoutExtras
	ids := []int64{}
	names := map[int64]string{}
	if cart != nil {
		for _, item := range cart.Items {
			if item != nil {
				ids = append(ids, item.OrganizationID)
				names[item.OrganizationID] = item.SupplierName.Get(i18n.Lang(lang))
			}
		}
	}
	if h.supplierInvoices != nil {
		eligibility, err := h.supplierInvoices.CheckoutEligibility(ctx, ids)
		if err == nil {
			extras.StryveAvailable = eligibility.Allowed
			for _, id := range eligibility.Unavailable {
				extras.StryveReasons = append(extras.StryveReasons, stryveCheckoutReason(lang, names[id]))
			}
		}
	}
	filtered := make([]*billing.PlatformPaymentMethod, 0, len(methods))
	found := false
	for _, method := range methods {
		if method != nil && method.ID == "stryve" {
			found = true
			if !extras.StryveAvailable {
				continue
			}
		}
		filtered = append(filtered, method)
	}
	extras.StryveAvailable = extras.StryveAvailable && found
	if !extras.StryveAvailable && len(extras.StryveReasons) == 0 {
		extras.StryveReasons = []string{i18n.T(lang, "supplierpay.checkout.unavailable")}
	}
	return filtered, extras
}

func stryveCheckoutReason(lang, name string) string {
	tr := i18n.T
	return tr(lang, "supplierpay.checkout.supplier_unavailable", name)
}
