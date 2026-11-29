package postgres

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// JobsRepository implements supplierpay.JobsRepository for the worker.
//
// It is one of the two places in this module allowed to use database.AsSystem
// (the other is admin_repo.go). A background job has no signed-in tenant: it
// acts across every supplier's connection on a schedule, so it opens its
// transactions as the system. Each use below says why.
type JobsRepository struct {
	db          *database.DB
	resume      func(context.Context, pgx.Tx, supplierpay.Promotion) error
	syncPayment func(context.Context, pgx.Tx, supplierpay.Invoice) error
	lockPayment func(context.Context, pgx.Tx, supplierpay.Invoice) error
	changed     func(context.Context, pgx.Tx, int64, int64) error
}

func (r *JobsRepository) WithInvoiceChanged(changed func(context.Context, pgx.Tx, int64, int64) error) *JobsRepository {
	r.changed = changed
	return r
}

func (r *JobsRepository) WithOrderPaymentSync(lockPayment, syncPayment func(context.Context, pgx.Tx, supplierpay.Invoice) error) *JobsRepository {
	r.lockPayment = lockPayment
	r.syncPayment = syncPayment
	return r
}

func (r *JobsRepository) WithInvoiceResumer(resume func(context.Context, pgx.Tx, supplierpay.Promotion) error) *JobsRepository {
	r.resume = resume
	return r
}

var _ supplierpay.JobsRepository = (*JobsRepository)(nil)

// NewJobsRepository builds the system-wide repository for jobs.
func NewJobsRepository(db *database.DB) *JobsRepository { return &JobsRepository{db: db} }

func (r *JobsRepository) invoiceTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	// AsSystem: invoice workers need order metadata that supplier RLS cannot read.
	// Every worker query still filters by the job's invoice ID and supplier org.
	return r.db.InTx(database.AsSystem(ctx), fn)
}

// PromoteDue makes every pending version whose hold has ended current. A
// suspended connection is skipped: an admin freeze blocks the pending change
// until it is lifted (research R16).
func (r *JobsRepository) PromoteDue(ctx context.Context, now time.Time) ([]supplierpay.Promotion, error) {
	var out []supplierpay.Promotion
	// AsSystem: the promote job spans all suppliers; no tenant is signed in.
	err := r.db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id, organization_id, credentials_version, pending_version, COALESCE(pending_by, 0)
			  FROM supplierpay.connections
			 WHERE pending_version IS NOT NULL AND pending_effective_at <= $1
			   AND admin_suspended_at IS NULL
			 ORDER BY pending_effective_at
			 FOR UPDATE SKIP LOCKED`, now)
		if err != nil {
			return err
		}
		type due struct {
			id, org  int64
			cur, pen int
			by       int64
		}
		var list []due
		for rows.Next() {
			var d due
			if err := rows.Scan(&d.id, &d.org, &d.cur, &d.pen, &d.by); err != nil {
				rows.Close()
				return err
			}
			list = append(list, d)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, d := range list {
			if _, err := tx.Exec(ctx, `
				UPDATE supplierpay.credential_versions SET state = 'retired', retired_at = now()
				 WHERE connection_id = $1 AND state = 'current'`, d.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE supplierpay.credential_versions SET state = 'current'
				 WHERE connection_id = $1 AND version = $2 AND state = 'pending'`, d.id, d.pen); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE supplierpay.connections c
				   SET credentials_version = c.pending_version,
				       status = CASE WHEN c.status = 'disconnected' THEN 'active' ELSE c.status END,
				       client_id_hint = COALESCE((SELECT v.client_id_hint FROM supplierpay.credential_versions v
				                                   WHERE v.connection_id = c.id AND v.version = c.pending_version), ''),
				       pending_version = NULL, pending_effective_at = NULL, pending_by = NULL
				 WHERE c.id = $1`, d.id); err != nil {
				return err
			}
			org := d.org
			if err := database.WriteAudit(ctx, tx, database.AuditEntry{
				OrganizationID: &org, ActorKind: "system", Action: supplierpay.AuditPendingApplied,
				EntityType: "supplierpay_connection", EntityID: strconv.FormatInt(d.org, 10),
				Before: map[string]any{"version": d.cur},
				After:  map[string]any{"version": d.pen, "requested_by": d.by, "outcome": "success"},
			}); err != nil {
				return err
			}
			promotion := supplierpay.Promotion{OrganizationID: d.org, ConnectionID: d.id, Version: d.pen, RequestedBy: d.by}
			if r.resume != nil {
				if err := r.resume(ctx, tx, promotion); err != nil {
					return err
				}
			}
			out = append(out, promotion)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PurgeCredentials destroys credential versions nobody needs any more: retired
// versions no unpaid invoice references, and every version of a disconnected
// connection once none of its invoices still needs Stryve. An invoice needs its
// credentials while it is preparing or awaiting payment (to create, check or
// cancel it); a paid invoice does not.
func (r *JobsRepository) PurgeCredentials(ctx context.Context) (supplierpay.PurgeResult, error) {
	var res supplierpay.PurgeResult
	// AsSystem: the purge job spans all suppliers; no tenant is signed in.
	err := r.db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			DELETE FROM supplierpay.credential_versions v
			 WHERE v.state = 'retired' AND v.retired_at <= now()-interval '24 hours'
			   AND NOT EXISTS (SELECT 1 FROM supplierpay.invoices i
			                    WHERE i.connection_id = v.connection_id AND i.credentials_version = v.version
			                      AND i.status IN ('preparing', 'awaiting_payment'))`)
		if err != nil {
			return err
		}
		res.RetiredVersions = int(tag.RowsAffected())
		tag, err = tx.Exec(ctx, `
			DELETE FROM supplierpay.credential_versions v
			 USING supplierpay.connections c
			 WHERE v.connection_id = c.id AND c.status = 'disconnected' AND v.state <> 'pending'
 AND (v.state<>'retired' OR v.retired_at<=now()-interval '24 hours')
			   AND NOT EXISTS (SELECT 1 FROM supplierpay.invoices i
			                    WHERE i.connection_id = c.id AND i.status IN ('preparing', 'awaiting_payment'))`)
		if err != nil {
			return err
		}
		res.Disconnected = int(tag.RowsAffected())
		if _, err := tx.Exec(ctx, `DELETE FROM supplierpay.callback_receipts WHERE created_at<now()-interval '90 days'`); err != nil {
			return err
		}
		return nil
	})
	return res, err
}
