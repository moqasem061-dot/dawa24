package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

// RequireCheckoutAlternative locks the current configuration until the caller's
// shipment transaction commits, so disabling a method races safely with choosing it.
func (r *Repository) RequireCheckoutAlternative(ctx context.Context, tx pgx.Tx, method string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM billing.platform_payment_methods WHERE id=$1 AND id<>'stryve'
  AND is_active AND is_checkout_enabled AND archived_at IS NULL FOR SHARE`, method).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Conflict("payment.method_unavailable", "طريقة الدفع غير متاحة. Payment method unavailable.")
	}
	return err
}
