// Package postgres is the SQL implementation of the supplierpay repositories.
//
// Tenant reads and writes run in db.InTx / db.InReadTx under the caller's own
// tenant, with explicit organization filters in the SQL as well as row-level
// security. database.AsSystem appears only in jobs_repo.go and admin_repo.go,
// each use with a comment saying why.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// Repository implements supplierpay.ConnectionRepository.
type Repository struct {
	db           *database.DB
	changed      func(context.Context, pgx.Tx, int64, int64) error
	cancelUnpaid func(context.Context, pgx.Tx, int64, int64) (int, error)
}

func (r *Repository) WithConnectionCancellation(cancel func(context.Context, pgx.Tx, int64, int64) (int, error)) *Repository {
	r.cancelUnpaid = cancel
	return r
}

func (r *Repository) WithInvoiceChanged(changed func(context.Context, pgx.Tx, int64, int64) error) *Repository {
	r.changed = changed
	return r
}

var _ supplierpay.ConnectionRepository = (*Repository)(nil)

// NewRepository builds the tenant-scoped repository.
func NewRepository(db *database.DB) *Repository { return &Repository{db: db} }

// writeAudit writes a supplierpay.Audit through the platform audit log, in the
// caller's transaction so it commits or rolls back with the change.
func writeAudit(ctx context.Context, tx pgx.Tx, a supplierpay.Audit) error {
	if a.ActorKind == "" && a.ActorUserID == 0 {
		a.ActorKind = "system"
	}
	org := a.OrganizationID
	entry := database.AuditEntry{
		OrganizationID: &org,
		ActorUserID:    a.ActorUserID,
		ActorKind:      a.ActorKind,
		Action:         a.Action,
		EntityType:     a.EntityType,
		EntityID:       a.EntityID,
	}
	if a.Before != nil {
		entry.Before = a.Before
	}
	if a.After != nil {
		entry.After = a.After
	}
	return database.WriteAudit(ctx, tx, entry)
}

const connectionColumns = `
	c.id, c.organization_id, c.status, c.admin_suspended_at, c.admin_suspension_reason,
	c.client_id_hint, c.connected_by, c.connected_at, c.updated_at, c.last_ok_at, c.last_error_at,
	COALESCE(c.last_error_code, ''), c.credentials_version, c.pending_version, c.pending_effective_at, c.pending_by,
	COALESCE((SELECT v.client_id_hint FROM supplierpay.credential_versions v
	           WHERE v.connection_id = c.id AND v.state = 'pending'), ''),
	(SELECT count(*) FROM supplierpay.invoices i
	  WHERE i.connection_id = c.id AND i.status IN ('needs_connection', 'preparing', 'awaiting_payment'))`

func scanConnection(row pgx.Row) (*supplierpay.Connection, error) {
	var (
		c      supplierpay.Connection
		status string
		reason []byte
	)
	if err := row.Scan(
		&c.ID, &c.OrganizationID, &status, &c.AdminSuspendedAt, &reason,
		&c.ClientIDHint, &c.ConnectedBy, &c.ConnectedAt, &c.UpdatedAt, &c.LastOKAt, &c.LastErrorAt,
		&c.LastErrorCode, &c.CredentialsVersion, &c.PendingVersion, &c.PendingEffectiveAt, &c.PendingBy,
		&c.PendingHint, &c.OpenInvoices,
	); err != nil {
		return nil, err
	}
	c.Status = supplierpay.ConnectionStatus(status)
	if len(reason) > 0 {
		_ = json.Unmarshal(reason, &c.SuspensionReason) // nolint:errswallow: an unreadable reason is shown as none
	}
	return &c, nil
}

// GetConnection returns the organization's connection, never any credential.
func (r *Repository) GetConnection(ctx context.Context, organizationID int64) (*supplierpay.Connection, error) {
	var c *supplierpay.Connection
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		c, err = scanConnection(tx.QueryRow(ctx,
			`SELECT `+connectionColumns+` FROM supplierpay.connections c WHERE c.organization_id = $1`, organizationID))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, supplierpay.ErrNoConnection
	}
	return c, err
}

// lockConnection reads and locks the organization's connection row.
func lockConnection(ctx context.Context, tx pgx.Tx, organizationID int64) (id int64, status string, version int, pending *int, suspended bool, err error) {
	var susp *time.Time
	err = tx.QueryRow(ctx, `
		SELECT id, status, credentials_version, pending_version, admin_suspended_at
		  FROM supplierpay.connections WHERE organization_id = $1 FOR UPDATE`, organizationID).
		Scan(&id, &status, &version, &pending, &susp)
	return id, status, version, pending, susp != nil, err
}

// CreateConnection only inserts a first connection; reconnects must wait out the hold.
func (r *Repository) CreateConnection(ctx context.Context, in supplierpay.NewConnection) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		id, _, _, _, _, err := lockConnection(ctx, tx, in.OrganizationID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if in.Sealed.Version != 1 {
				return supplierpay.ErrConnectionChanged
			}
			err = tx.QueryRow(ctx, `
				INSERT INTO supplierpay.connections (organization_id, status, client_id_hint, connected_by, credentials_version)
				VALUES ($1, 'active', $2, $3, 1) RETURNING id`,
				in.OrganizationID, in.Sealed.ClientIDHint, in.ActorUserID).Scan(&id)
			if database.IsUniqueViolation(err) {
				return supplierpay.ErrAlreadyConnected
			}
			if err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			return supplierpay.ErrAlreadyConnected
		}
		if err := insertCredentials(ctx, tx, id, in.OrganizationID, in.ActorUserID, in.Sealed, supplierpay.CredCurrent); err != nil {
			return err
		}
		return writeAudit(ctx, tx, in.Audit)
	})
}

// StagePending stores a replacement that waits out its hold.
func (r *Repository) StagePending(ctx context.Context, in supplierpay.StagePending) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		id, _, version, pending, suspended, err := lockConnection(ctx, tx, in.OrganizationID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return supplierpay.ErrNotConnected
		case err != nil:
			return err
		case suspended:
			return supplierpay.ErrSuspended
		case pending != nil:
			return supplierpay.ErrPendingExists
		case in.Sealed.Version != version+1:
			return supplierpay.ErrConnectionChanged
		}
		if err := insertCredentials(ctx, tx, id, in.OrganizationID, in.ActorUserID, in.Sealed, supplierpay.CredPending); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE supplierpay.connections
			   SET pending_version = $2, pending_effective_at = $3, pending_by = $4
			 WHERE id = $1`, id, in.Sealed.Version, in.EffectiveAt, in.ActorUserID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, in.Audit)
	})
}

// CancelPending deletes the waiting version.
func (r *Repository) CancelPending(ctx context.Context, organizationID int64, a supplierpay.Audit) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		id, _, _, pending, _, err := lockConnection(ctx, tx, organizationID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return supplierpay.ErrNoPending
		case err != nil:
			return err
		case pending == nil:
			return supplierpay.ErrNoPending
		}
		if _, err := tx.Exec(ctx, `DELETE FROM supplierpay.credential_versions WHERE connection_id = $1 AND state = 'pending'`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE supplierpay.connections SET pending_version = NULL, pending_effective_at = NULL, pending_by = NULL
			 WHERE id = $1`, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, a)
	})
}

// SetStatus switches between active and off.
func (r *Repository) SetStatus(ctx context.Context, organizationID int64, to supplierpay.ConnectionStatus, a supplierpay.Audit) error {
	if to != supplierpay.ConnActive && to != supplierpay.ConnOff {
		return supplierpay.ErrNotDisconnectedStatus
	}
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		id, status, _, _, _, err := lockConnection(ctx, tx, organizationID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return supplierpay.ErrNotConnected
		case err != nil:
			return err
		case status == string(supplierpay.ConnDisconnected):
			return supplierpay.ErrNotConnected
		}
		if _, err := tx.Exec(ctx, `UPDATE supplierpay.connections SET status = $2 WHERE id = $1`, id, string(to)); err != nil {
			return err
		}
		return writeAudit(ctx, tx, a)
	})
}

// Disconnect marks the connection disconnected. Credentials stay in place only
// while an unpaid invoice still needs them; the purge job destroys them after.
func (r *Repository) Disconnect(ctx context.Context, in supplierpay.DisconnectRequest) (supplierpay.DisconnectResult, error) {
	var res supplierpay.DisconnectResult
	err := r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		id, status, _, _, _, err := lockConnection(ctx, tx, in.OrganizationID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return supplierpay.ErrNotConnected
		case err != nil:
			return err
		case status == string(supplierpay.ConnDisconnected):
			return supplierpay.ErrNotConnected
		}
		var unpaid int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM supplierpay.invoices
			 WHERE connection_id = $1 AND status IN ('needs_connection', 'preparing', 'awaiting_payment')`, id).Scan(&unpaid); err != nil {
			return err
		}
		if unpaid > 0 {
			if !in.CancelUnpaid {
				return supplierpay.ErrOpenInvoices
			}
			cancel := requestCancellation
			if r.cancelUnpaid != nil {
				cancel = r.cancelUnpaid
			}
			n, err := cancel(ctx, tx, id, in.ActorUserID)
			if err != nil {
				return err
			}
			res.CancelRequested = n
		}
		if _, err := tx.Exec(ctx, `DELETE FROM supplierpay.credential_versions WHERE connection_id = $1 AND state = 'pending'`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE supplierpay.connections
			   SET status = 'disconnected', client_id_hint = '',
			       pending_version = NULL, pending_effective_at = NULL, pending_by = NULL
			 WHERE id = $1`, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, in.Audit)
	})
	return res, err
}

// requestCancellation flags a connection's unpaid invoices for cancellation.
// An invoice that never reached Stryve (needs_connection) is cancelled at once;
// the others keep their credentials until the cancel job has told Stryve (US5).
func requestCancellation(ctx context.Context, tx pgx.Tx, connectionID, actor int64) (int, error) {
	rows, err := tx.Query(ctx, `
		UPDATE supplierpay.invoices
		   SET status = 'cancelled', cancelled_at = now(), cancel_requested_at = now()
		 WHERE connection_id = $1 AND status = 'needs_connection'
		RETURNING id`, connectionID)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		var supplierOrgID int64
		if err := tx.QueryRow(ctx, `SELECT supplier_org_id FROM supplierpay.invoices WHERE id=$1 AND connection_id=$2`, id, connectionID).Scan(&supplierOrgID); err != nil {
			return 0, err
		}
		if err := invoiceTransition(ctx, tx, invoiceChange{ID: id, OrgID: supplierOrgID, ActorID: actor, From: "needs_connection", To: "cancelled", Source: supplierpay.SourceSupplier, Note: map[string]string{"reason": "disconnected"}}); err != nil {
			return 0, err
		}
	}
	tag, err := tx.Exec(ctx, `
		UPDATE supplierpay.invoices SET cancel_requested_at = COALESCE(cancel_requested_at, now())
		 WHERE connection_id = $1 AND status IN ('preparing', 'awaiting_payment')`, connectionID)
	if err != nil {
		return 0, err
	}
	return len(ids) + int(tag.RowsAffected()), nil
}

// MarkOK records a successful call to Stryve.
func (r *Repository) MarkOK(ctx context.Context, organizationID int64, at time.Time) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE supplierpay.connections SET last_ok_at = $2, last_error_at = NULL, last_error_code = NULL
			 WHERE organization_id = $1`, organizationID, at)
		return err
	})
}

// MarkError records a failed call to Stryve by our own code, never its text.
func (r *Repository) MarkError(ctx context.Context, organizationID int64, code string, at time.Time) error {
	if len(code) > 64 {
		code = code[:64]
	}
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE supplierpay.connections SET last_error_at = $3, last_error_code = $2
			 WHERE organization_id = $1`, organizationID, code, at)
		return err
	})
}

// CountAudit counts audit rows for the step-up lockout and the attempt limit.
func (r *Repository) CountAudit(ctx context.Context, q supplierpay.AuditCount) (int, error) {
	var n int
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT count(*) FROM platform.audit_log
			 WHERE action = ANY($1) AND created_at > $2
			   AND ($3::bigint = 0 OR organization_id = $3)
			   AND ($4::bigint = 0 OR actor_user_id = $4)`,
			q.Actions, q.Since, q.OrganizationID, q.ActorUserID).Scan(&n)
	})
	return n, err
}

// RecordAudit writes one audit row on its own.
func (r *Repository) RecordAudit(ctx context.Context, a supplierpay.Audit) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error { return writeAudit(ctx, tx, a) })
}
