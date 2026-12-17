package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/commerce"
	"github.com/moqasem061-dot/dawa24/internal/shared/money"
)

// VendorOrderLimits reads each supplier's minimum and maximum order value.
// org.organizations carries no row-level security (the cart already joins it
// under the buyer's tenant), so this reads in the caller's transaction scope.
func (r *Repository) VendorOrderLimits(ctx context.Context, vendorOrgIDs []int64) (map[int64]commerce.VendorOrderLimits, error) {
	out := make(map[int64]commerce.VendorOrderLimits, len(vendorOrgIDs))
	err := r.db.InReadTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(txCtx, `
			SELECT id, COALESCE(min_order_price, 0), COALESCE(max_order_price, 0)
			FROM org.organizations
			WHERE id = ANY($1);`, vendorOrgIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var lo, hi money.Amount
			if err := rows.Scan(&id, &lo, &hi); err != nil {
				return err
			}
			out[id] = commerce.VendorOrderLimits{Min: lo, Max: hi}
		}
		return rows.Err()
	})
	return out, err
}

var _ commerce.VendorLimitsReader = (*Repository)(nil)
