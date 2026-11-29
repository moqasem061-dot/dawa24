package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// AdminRepository serves the platform admin's Stryve page.
//
// It is the second of the two places in this module allowed to use
// database.AsSystem (the other is jobs_repo.go): an admin oversees every
// supplier, so the page reads across tenants. Nothing here returns a
// credential, ciphertext or token; the connection read model has no such field.
type AdminRepository struct {
	db *database.DB
}

// NewAdminRepository builds the cross-tenant repository for the admin page.
func NewAdminRepository(db *database.DB) *AdminRepository { return &AdminRepository{db: db} }

func (r *AdminRepository) adminReadTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	// AsSystem: platform.payment.stryve.manage oversees supplier connections,
	// invoices and changes across organizations; projections omit all secrets.
	return r.db.InReadTx(database.AsSystem(ctx), fn)
}
func (r *AdminRepository) adminWriteTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	// AsSystem: an authorized platform operator changes one named connection or
	// records a recheck; explicit targets and audit commit in this transaction.
	return r.db.InTx(database.AsSystem(ctx), fn)
}

func (r *AdminRepository) paymentReadTx(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
	// AsSystem: verified ERP principals need their own payment projections across
	// buyer headers/supplier shipments. Each query requires the principal's org
	// and the already owned order/shipment IDs; no private payment data is selected.
	return r.db.InReadTx(database.AsSystem(ctx), fn)
}

func (r *AdminRepository) ConnectionsReady(ctx context.Context, suppliers []int64) (map[int64]bool, error) {
	ready := map[int64]bool{}
	// AsSystem: checkout exposes only availability booleans for the named suppliers,
	// never their private connection metadata or credentials.
	err := r.db.InReadTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.organization_id FROM supplierpay.connections c
			WHERE c.organization_id=ANY($1) AND c.status='active' AND c.admin_suspended_at IS NULL
			AND EXISTS(SELECT 1 FROM supplierpay.credential_versions v WHERE v.connection_id=c.id AND v.version=c.credentials_version AND v.state='current')`, suppliers)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ready[id] = true
		}
		return rows.Err()
	})
	return ready, err
}

// ListConnections returns every supplier's connection, newest first.
func (r *AdminRepository) ListConnections(ctx context.Context) ([]supplierpay.Connection, error) {
	var out []supplierpay.Connection
	// AsSystem: the admin overview spans all suppliers; the caller has already
	// been authorised by platform.payment.stryve.manage.
	err := r.db.InReadTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+connectionColumns+` FROM supplierpay.connections c ORDER BY c.updated_at DESC`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanConnection(rows)
			if err != nil {
				return err
			}
			out = append(out, *c)
		}
		return rows.Err()
	})
	return out, err
}
