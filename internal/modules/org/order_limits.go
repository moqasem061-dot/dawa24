package org

import "github.com/moqasem061-dot/dawa24/internal/shared/money"

// OrderLimitsValid reports whether a supplier's minimum and maximum order value
// fit together. A maximum of zero means "no maximum" (migration 278), so only a
// positive maximum has to reach the minimum. Neither may be negative.
func OrderLimitsValid(minPrice, maxPrice money.Amount) bool {
	if minPrice.IsNegative() || maxPrice.IsNegative() {
		return false
	}
	return maxPrice.IsZero() || maxPrice.Minor() >= minPrice.Minor()
}
