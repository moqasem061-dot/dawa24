package postgres

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"strconv"
)

func (r *Repository) SetCallbackToken(ctx context.Context, actor supplierpay.Actor, hash []byte) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var id int64
		var before bool
		if err := tx.QueryRow(ctx, `SELECT id,callback_token_hash IS NOT NULL FROM supplierpay.connections WHERE organization_id=$1 FOR UPDATE`, actor.OrganizationID).Scan(&id, &before); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET callback_token_hash=$2,
   callback_token_created_at=CASE WHEN $2::bytea IS NULL THEN NULL ELSE now() END,
   callback_token_created_by=CASE WHEN $2::bytea IS NULL THEN NULL ELSE $3::bigint END WHERE id=$1`, id, hash, actor.UserID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: actor.OrganizationID, ActorUserID: actor.UserID, Action: "supplierpay.callback.changed", EntityType: "supplierpay_connection", EntityID: strconv.FormatInt(id, 10), Before: map[string]any{"configured": before}, After: map[string]any{"configured": len(hash) > 0}})
	})
}
func (r *Repository) HasCallbackToken(ctx context.Context, orgID int64) (bool, error) {
	var configured bool
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM supplierpay.connections WHERE organization_id=$1 AND callback_token_hash IS NOT NULL)`, orgID).Scan(&configured)
	})
	return configured, err
}
