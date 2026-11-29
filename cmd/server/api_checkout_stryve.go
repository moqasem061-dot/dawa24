package main

import (
	"context"
	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	supplierpaypg "github.com/moqasem061-dot/dawa24/internal/modules/supplierpay/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/platform/stryvegate"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

func (q *apiQuoteResolver) checkStryveChoice(ctx context.Context, requested commerce.CheckoutInput) error {
	if requested.PaymentMethod != "stryve" {
		return nil
	}
	if q.stryveEligibility != nil {
		ids := make([]int64, 0, len(requested.Items))
		for _, item := range requested.Items {
			ids = append(ids, item.VendorOrgID)
		}
		eligibility, err := q.stryveEligibility(ctx, ids)
		if err != nil {
			return err
		}
		if eligibility.Allowed {
			return nil
		}
	}
	return apperr.Validation("supplierpay.not_available", i18n.T(i18n.EN, "supplierpay.checkout.unavailable"), nil)
}

func supplierPayCheckoutEligibility(db *database.DB) func(context.Context, []int64) (supplierpay.Eligibility, error) {
	svc := supplierpay.NewInvoiceService(supplierpay.InvoiceDeps{Enabled: stryvegate.Enabled, Availability: supplierpaypg.NewAdminRepository(db)})
	return svc.CheckoutEligibility
}
