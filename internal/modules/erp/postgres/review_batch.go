package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// batchReviewScope selects the open review items one product sync flagged: the
// batch's own integration, and an external code that batch marked
// needs_review. review_items.batch_id is not used because it moves to the most
// recent batch that sent the code; the batch's own sync_items rows are the
// record of what that sync asked the supplier to review. Arguments: $1 org,
// $2 batch id. The open-key index (integration_id, external_code) serves the
// semi-join.
const batchReviewScope = `r.organization_id = $1 AND r.state = 'open'
	AND r.integration_id = (SELECT b.integration_id FROM erp.sync_batches b
		WHERE b.organization_id = $1 AND b.id = $2)
	AND r.external_code IN (SELECT s.external_code FROM erp.sync_items s
		WHERE s.organization_id = $1 AND s.batch_id = $2 AND s.state = 'needs_review')`

// ListBatchReview pages the open review items of one product sync,
// oldest-first with the shared keyset page.
func (r *Repository) ListBatchReview(ctx context.Context, orgID, batchID int64, page erp.Page) ([]erp.ReviewItem, error) {
	limit := page.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var out []erp.ReviewItem
	err := r.db.InReadTx(database.WithTenant(ctx, orgID), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+reviewColumns+`
			FROM erp.review_items r
			WHERE `+batchReviewScope+` AND ($3 = 0 OR r.id > $3)
			ORDER BY r.id LIMIT $4`, orgID, batchID, page.After, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanReview(rows)
			if err != nil {
				return err
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("erp: list batch review: %w", err)
	}
	return out, nil
}

// DismissBatchReview closes every open review item of one product sync in one
// statement, with one audit row for the whole action. It returns how many
// items it closed. Only the review queue changes: the sync's items, the links
// and the ERP API responses are untouched.
func (r *Repository) DismissBatchReview(ctx context.Context, orgID, batchID, actorUserID int64, audit erp.AuditRecord) (int64, error) {
	var count int64
	err := r.db.InTx(database.WithTenant(ctx, orgID), func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE erp.review_items r SET state = 'dismissed',
				resolved_by = NULLIF($3,0), resolved_at = now(), updated_at = now()
			WHERE `+batchReviewScope, orgID, batchID, actorUserID)
		if err != nil {
			return fmt.Errorf("erp: dismiss batch review: %w", err)
		}
		count = tag.RowsAffected()
		if count == 0 {
			return nil
		}
		return database.WriteAudit(ctx, tx, database.AuditEntry{
			OrganizationID: &orgID, ActorUserID: actorUserID,
			Action: audit.Action, EntityType: audit.EntityType, EntityID: audit.EntityID,
			After: map[string]any{"batch_id": batchID, "dismissed": count},
		})
	})
	return count, err
}
