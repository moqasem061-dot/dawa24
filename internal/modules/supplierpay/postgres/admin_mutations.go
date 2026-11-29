package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"strconv"
)

func (r *AdminRepository) Suspend(ctx context.Context, in supplierpay.AdminSuspension) error {
	return r.adminWriteTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		previous, err := scanConnection(tx.QueryRow(ctx, `SELECT `+connectionColumns+` FROM supplierpay.connections c WHERE c.organization_id=$1 FOR UPDATE`, in.SupplierOrgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("connection")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET admin_suspended_at=COALESCE(admin_suspended_at,now()),admin_suspension_reason=$2 WHERE organization_id=$1`, in.SupplierOrgID, in.Reason); err != nil {
			return err
		}
		return writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: in.SupplierOrgID, ActorUserID: in.ActorUserID, Action: "supplierpay.admin.suspended", EntityType: "supplierpay_connection", EntityID: strconv.FormatInt(in.SupplierOrgID, 10), Before: map[string]any{"suspended": previous.Suspended(), "reason": previous.SuspensionReason}, After: map[string]any{"suspended": true, "reason": in.Reason}})
	})
}

func (r *AdminRepository) Unsuspend(ctx context.Context, supplierOrgID, actorID int64) error {
	return r.adminWriteTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		previous, err := scanConnection(tx.QueryRow(ctx, `SELECT `+connectionColumns+` FROM supplierpay.connections c WHERE c.organization_id=$1 FOR UPDATE`, supplierOrgID))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("connection")
		}
		if err != nil {
			return err
		}
		if previous.AdminSuspendedAt == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET admin_suspended_at=NULL,admin_suspension_reason=NULL WHERE organization_id=$1`, supplierOrgID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: supplierOrgID, ActorUserID: actorID, Action: "supplierpay.admin.unsuspended", EntityType: "supplierpay_connection", EntityID: strconv.FormatInt(supplierOrgID, 10), Before: map[string]any{"suspended": true, "reason": previous.SuspensionReason}, After: map[string]any{"suspended": false}})
	})
}

func (r *AdminRepository) AdminCheckTarget(ctx context.Context, invoiceID, actorID int64) (*supplierpay.Invoice, error) {
	var invoice *supplierpay.Invoice
	err := r.adminWriteTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		found := &supplierpay.Invoice{}
		err := tx.QueryRow(ctx, `SELECT id,supplier_org_id FROM supplierpay.invoices WHERE id=$1`, invoiceID).Scan(&found.ID, &found.SupplierOrgID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		invoice = found
		return writeAudit(ctx, tx, supplierpay.Audit{OrganizationID: found.SupplierOrgID, ActorUserID: actorID, Action: "supplierpay.admin.check_requested", EntityType: "supplierpay_invoice", EntityID: strconv.FormatInt(found.ID, 10), After: map[string]any{"requested": true}})
	})
	return invoice, err
}
