package commerce

import (
	"context"
	"strconv"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// VendorOrderLimits is a supplier's minimum and maximum value for one order
// (org.organizations.min_order_price / max_order_price). A zero maximum means
// the supplier set none (migration 278).
type VendorOrderLimits struct {
	Min money.Amount
	Max money.Amount
}

// VendorLimitsReader is implemented by a repository that can read suppliers'
// order limits. It is optional so test doubles need not grow a method; the
// postgres repository implements it, so production always enforces.
type VendorLimitsReader interface {
	VendorOrderLimits(ctx context.Context, vendorOrgIDs []int64) (map[int64]VendorOrderLimits, error)
}

// loadVendorLimits reads the limits for every supplier in the order. A
// repository without the reader returns no limits; a failed read fails the
// checkout, because an order that cannot be checked must not be placed.
func (s *Service) loadVendorLimits(ctx context.Context, vendorOrgIDs []int64) (map[int64]VendorOrderLimits, error) {
	reader, ok := s.repo.(VendorLimitsReader)
	if !ok || len(vendorOrgIDs) == 0 {
		return nil, nil
	}
	limits, err := reader.VendorOrderLimits(ctx, vendorOrgIDs)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	return limits, nil
}

// checkVendorLimits refuses a supplier's part of the order when its net value
// (after line discounts, before delivery) is outside that supplier's limits —
// the same figure the cart compares against.
func checkVendorLimits(vendorOrgID int64, net money.Amount, l VendorOrderLimits) error {
	if l.Min.IsPositive() && net.Minor() < l.Min.Minor() {
		return apperr.Validation("checkout.vendor_min_not_met",
			"This supplier's minimum order value is "+l.Min.String()+" EGP; this order with them is "+net.String()+" EGP.",
			map[string]string{
				"vendor_org_id":   strconv.FormatInt(vendorOrgID, 10),
				"order_total":     net.String(),
				"min_order_total": l.Min.String(),
			})
	}
	if l.Max.IsPositive() && net.Minor() > l.Max.Minor() {
		return apperr.Validation("checkout.vendor_max_exceeded",
			"This supplier's maximum order value is "+l.Max.String()+" EGP; this order with them is "+net.String()+" EGP.",
			map[string]string{
				"vendor_org_id":   strconv.FormatInt(vendorOrgID, 10),
				"order_total":     net.String(),
				"max_order_total": l.Max.String(),
			})
	}
	return nil
}
