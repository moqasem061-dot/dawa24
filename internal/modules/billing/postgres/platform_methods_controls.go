package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

func (r *Repository) TogglePlatformPaymentMethod(ctx context.Context, id string, active bool) error {
	return r.changePlatformMethodSwitch(ctx, platformMethodSwitch{ID: id, Column: "is_active", Enabled: active, Action: "active_changed"})
}
func (r *Repository) TogglePlatformPaymentMethodCheckout(ctx context.Context, id string, enabled bool) error {
	return r.changePlatformMethodSwitch(ctx, platformMethodSwitch{ID: id, Column: "is_checkout_enabled", Enabled: enabled, Action: "checkout_changed"})
}

type platformMethodSwitch struct {
	ID, Column, Action string
	Enabled            bool
}

func (r *Repository) changePlatformMethodSwitch(ctx context.Context, in platformMethodSwitch) error {
	return r.db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		before, err := lockedPlatformMethod(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if before.ArchivedAt != nil {
			return archivedMethod()
		}
		// Column is chosen only by the two public methods above, never by form data.
		query := `UPDATE billing.platform_payment_methods SET is_active=$2,updated_at=now() WHERE id=$1`
		if in.Column == "is_checkout_enabled" {
			query = `UPDATE billing.platform_payment_methods SET is_checkout_enabled=$2,updated_at=now() WHERE id=$1`
		}
		if _, err := tx.Exec(ctx, query, in.ID, in.Enabled); err != nil {
			return err
		}
		after, err := lockedPlatformMethod(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		return recordPlatformMethodAudit(ctx, tx, platformMethodChange{ID: in.ID, Action: in.Action, Before: before, After: after})
	})
}

func (r *Repository) DeletePlatformPaymentMethod(ctx context.Context, id string) error {
	return r.db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		before, err := lockedPlatformMethod(ctx, tx, id)
		if err != nil {
			return err
		}
		if before.Integrated() {
			return apperr.Conflict("payment_method.integrated", "لا يمكن حذف وسيلة دفع مدمجة. Integrated payment methods cannot be deleted.")
		}
		if before.ArchivedAt != nil {
			return nil
		}
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM commerce.orders WHERE payment_method=$1)
   OR EXISTS(SELECT 1 FROM commerce.order_shipments WHERE payment_method_override=$1)
   OR EXISTS(SELECT 1 FROM billing.payments WHERE method=$1)
   OR EXISTS(SELECT 1 FROM billing.wallet_deposits WHERE platform_method_id=$1 OR payment_method=$1)`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			if _, err := tx.Exec(ctx, `UPDATE billing.platform_payment_methods SET archived_at=now(),is_active=false,is_checkout_enabled=false,is_deposit_enabled=false,updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			after, err := lockedPlatformMethod(ctx, tx, id)
			if err != nil {
				return err
			}
			return recordPlatformMethodAudit(ctx, tx, platformMethodChange{ID: id, Action: "archived", Before: before, After: after})
		}
		if _, err := tx.Exec(ctx, `DELETE FROM billing.platform_payment_methods WHERE id=$1`, id); err != nil {
			return err
		}
		return recordPlatformMethodAudit(ctx, tx, platformMethodChange{ID: id, Action: "deleted", Before: before})
	})
}
