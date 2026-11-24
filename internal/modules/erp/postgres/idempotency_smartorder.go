package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// BeginSmartOrder inserts the in_progress row of a smart-order reference, or
// reads the row that exists. Every statement runs under the buyer's tenant.
func (r *Repository) BeginSmartOrder(ctx context.Context, orgID, integrationID int64, ref, requestSHA string) (erp.IdemState, error) {
	return r.beginIdempotency(ctx, smartOrderScope, orgID, integrationID, ref, requestSHA)
}

// FinishSmartOrder stores the answer (the run number goes in order_number) and
// writes the audit row, in one transaction.
func (r *Repository) FinishSmartOrder(ctx context.Context, orgID, integrationID int64, ref, runNumber string, response []byte, audit erp.AuditRecord) error {
	return r.db.InTx(database.WithTenant(ctx, orgID), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE erp.idempotency_records SET state = 'done', order_number = $4, response = $5::jsonb, updated_at = now()
			WHERE integration_id = $1 AND scope = $2 AND external_reference = $3`,
			integrationID, smartOrderScope, ref, runNumber, string(response)); err != nil {
			return err
		}
		if audit.Action == "" {
			return nil
		}
		return writeAudit(ctx, tx, orgID, audit)
	})
}

// DeleteSmartOrder frees a reference after a refusal. A finished row is never
// deleted: its replay is the answer.
func (r *Repository) DeleteSmartOrder(ctx context.Context, orgID, integrationID int64, ref string) error {
	return r.deleteIdempotency(ctx, smartOrderScope, orgID, integrationID, ref)
}
