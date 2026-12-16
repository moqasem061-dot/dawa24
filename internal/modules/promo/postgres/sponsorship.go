package postgres

import (
	"context"
	"fmt"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/promo"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

// CreateSponsorshipPurchase inserts a new sponsorship package purchase.
func (r *Repository) CreateSponsorshipPurchase(ctx context.Context, p *promo.SponsorshipPurchase) error {
	return r.db.InTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		return insertSponsorshipPurchaseTx(txCtx, tx, p)
	})
}

// GetSponsorshipPurchaseByID retrieves a purchase by ID.
func (r *Repository) GetSponsorshipPurchaseByID(ctx context.Context, id int64) (*promo.SponsorshipPurchase, error) {
	var p promo.SponsorshipPurchase
	err := r.db.InReadTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		query := `
			SELECT id, public_id, organization_id, package_id, credits_total, credits_used,
			       starts_at, expires_at, status, auto_renew, billing_cycle, amount,
			       payment_id, source_system, source_id, approved_by, approved_at, created_at, updated_at
			FROM promo.sponsorship_purchases WHERE id = $1;
		`
		return tx.QueryRow(txCtx, query, id).Scan(
			&p.ID, &p.PublicID, &p.OrganizationID, &p.PackageID, &p.CreditsTotal, &p.CreditsUsed,
			&p.StartsAt, &p.ExpiresAt, &p.Status, &p.AutoRenew, &p.BillingCycle, &p.Amount,
			&p.PaymentID, &p.SourceSystem, &p.SourceID, &p.ApprovedBy, &p.ApprovedAt, &p.CreatedAt, &p.UpdatedAt,
		)
	})
	if err != nil {
		if database.IsNotFound(err) {
			return nil, apperr.NotFound("sponsorship_purchase")
		}
		return nil, err
	}
	return &p, nil
}

// ListSponsorshipPurchasesByOrg returns all purchases for an organization.
func (r *Repository) ListSponsorshipPurchasesByOrg(ctx context.Context, orgID int64) ([]*promo.SponsorshipPurchase, error) {
	return r.listSponsorshipPurchases(ctx, orgID, false)
}

// ListActiveSponsorshipPurchasesByOrg returns only active purchases.
func (r *Repository) ListActiveSponsorshipPurchasesByOrg(ctx context.Context, orgID int64) ([]*promo.SponsorshipPurchase, error) {
	return r.listSponsorshipPurchases(ctx, orgID, true)
}

func (r *Repository) listSponsorshipPurchases(ctx context.Context, orgID int64, activeOnly bool) ([]*promo.SponsorshipPurchase, error) {
	var list []*promo.SponsorshipPurchase
	err := r.db.InReadTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		query := `
			SELECT id, public_id, organization_id, package_id, credits_total, credits_used,
			       starts_at, expires_at, status, auto_renew, billing_cycle, amount,
			       payment_id, source_system, source_id, approved_by, approved_at, created_at, updated_at
			FROM promo.sponsorship_purchases
			WHERE organization_id = $1
		`
		if activeOnly {
			query += ` AND status = 'active' AND expires_at > now()`
		}
		query += ` ORDER BY created_at DESC;`
		rows, err := tx.Query(txCtx, query, orgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p promo.SponsorshipPurchase
			if err := rows.Scan(
				&p.ID, &p.PublicID, &p.OrganizationID, &p.PackageID, &p.CreditsTotal, &p.CreditsUsed,
				&p.StartsAt, &p.ExpiresAt, &p.Status, &p.AutoRenew, &p.BillingCycle, &p.Amount,
				&p.PaymentID, &p.SourceSystem, &p.SourceID, &p.ApprovedBy, &p.ApprovedAt, &p.CreatedAt, &p.UpdatedAt,
			); err != nil {
				return err
			}
			list = append(list, &p)
		}
		return rows.Err()
	})
	return list, err
}

// IncrementSponsorshipPurchaseCreditsUsed atomically increments the credits
// used on a purchase, refusing if the result would exceed credits_total.
func (r *Repository) IncrementSponsorshipPurchaseCreditsUsed(ctx context.Context, purchaseID int64, credits int) error {
	return r.db.InTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(txCtx, `
			UPDATE promo.sponsorship_purchases
			SET credits_used = credits_used + $2, updated_at = now()
			WHERE id = $1
			  AND status = 'active'
			  AND credits_used + $2 <= credits_total
			  AND expires_at > now();
		`, purchaseID, credits)
		if err != nil {
			return fmt.Errorf("increment sponsorship credits: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("sponsorship.insufficient_credits", i18n.TDefault("w4_mod.w4str_253_253"))
		}
		return nil
	})
}

// ExpireSponsorshipPurchases marks purchases past their expiry as expired.
func (r *Repository) ExpireSponsorshipPurchases(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.InTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(txCtx, `
			UPDATE promo.sponsorship_purchases
			SET status = 'expired', updated_at = now()
			WHERE status = 'active' AND expires_at < now();
		`)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		return nil
	})
	return n, err
}

// --- Sponsorship requests ---

// CreateSponsorshipRequest inserts a new sponsorship request in pending status.
func (r *Repository) CreateSponsorshipRequest(ctx context.Context, sr *promo.SponsorshipRequest) error {
	return r.db.InTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		return insertSponsorshipRequestTx(txCtx, tx, sr)
	})
}

// GetSponsorshipRequestByID retrieves a sponsorship request by ID.
func (r *Repository) GetSponsorshipRequestByID(ctx context.Context, id int64) (*promo.SponsorshipRequest, error) {
	var sr promo.SponsorshipRequest
	err := r.db.InReadTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		return scanSponsorshipRequest(tx.QueryRow(txCtx, sponsorshipRequestColumns+` WHERE sr.id = $1;`, id), &sr)
	})
	if err != nil {
		if database.IsNotFound(err) {
			return nil, apperr.NotFound("sponsorship_request")
		}
		return nil, err
	}
	return &sr, nil
}

// ListSponsorshipRequestsByOrg returns pagated requests for an organization.
func (r *Repository) ListSponsorshipRequestsByOrg(ctx context.Context, orgID int64, limit, offset int) ([]*promo.SponsorshipRequest, error) {
	return r.listSponsorshipRequests(ctx, `WHERE sr.organization_id = $1`, orgID, limit, offset)
}

// ListAllSponsorshipRequests returns all requests for admin moderation.
func (r *Repository) ListAllSponsorshipRequests(ctx context.Context, limit, offset int) ([]*promo.SponsorshipRequest, error) {
	return r.listSponsorshipRequests(database.AsSystem(ctx), ``, int64(0), limit, offset)
}

// ListPendingSponsorshipRequests returns only pending requests.
func (r *Repository) ListPendingSponsorshipRequests(ctx context.Context, limit, offset int) ([]*promo.SponsorshipRequest, error) {
	return r.listSponsorshipRequests(database.AsSystem(ctx), `WHERE sr.admin_status = 'pending'`, int64(0), limit, offset)
}

func (r *Repository) listSponsorshipRequests(ctx context.Context, where string, orgID int64, limit, offset int) ([]*promo.SponsorshipRequest, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []*promo.SponsorshipRequest
	err := r.db.InReadTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		query := sponsorshipRequestColumns + ` ` + where + ` ORDER BY sr.created_at DESC, sr.id DESC LIMIT $` + whereParam(orgID) + ` OFFSET $` + whereParam2(orgID) + `;`
		var rows pgx.Rows
		var err error
		if orgID > 0 {
			rows, err = tx.Query(txCtx, query, orgID, limit, offset)
		} else {
			rows, err = tx.Query(txCtx, query, limit, offset)
		}
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sr promo.SponsorshipRequest
			if err := scanSponsorshipRequest(rows, &sr); err != nil {
				return err
			}
			list = append(list, &sr)
		}
		return rows.Err()
	})
	return list, err
}

func whereParam(orgID int64) string {
	if orgID > 0 {
		return "2"
	}
	return "1"
}
func whereParam2(orgID int64) string {
	if orgID > 0 {
		return "3"
	}
	return "2"
}

// UpdateSponsorshipRequestAdminStatus sets the admin status (approve/reject).
//
// A reject withdraws the request and gives its credit back in the same
// transaction, and only when the UPDATE matched a request that was still
// pending or approved and not already withdrawn. A second reject, or a reject
// after the vendor cancelled, matches nothing and refunds nothing (audit M2).
// An approve here only records notes on a request ActivateSponsorshipRequest
// already approved; it can never approve a pending one by itself.
func (r *Repository) UpdateSponsorshipRequestAdminStatus(ctx context.Context, id int64, status promo.AdminStatus, notes string, reviewerID int64) error {
	var guard string
	switch status {
	case promo.AdminRejected:
		guard = `admin_status IN ('pending','approved') AND status IN ('pending','active')`
	case promo.AdminApproved:
		guard = `admin_status = 'approved'`
	default:
		return apperr.Validation("sponsorship.invalid_admin_status", "Unsupported admin status.", nil)
	}
	return r.db.InTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		var (
			orgID      *int64
			purchaseID *int64
			credits    int
			itemType   string
		)
		err := tx.QueryRow(txCtx, `
			UPDATE promo.sponsorship_requests
			SET admin_status = $1,
			    status = CASE WHEN $1 = 'rejected' THEN 'cancelled' ELSE status END,
			    admin_notes = $2, reviewed_by = $3, reviewed_at = now(), updated_at = now()
			WHERE id = $4 AND `+guard+`
			RETURNING organization_id, purchase_id, credits_used, item_type;
		`, string(status), notes, reviewerID, id).Scan(&orgID, &purchaseID, &credits, &itemType)
		if database.IsNotFound(err) {
			return apperr.Conflict("sponsorship.already_reviewed", i18n.TDefault("w4_mod.w4str_250_250"))
		}
		if err != nil {
			return err
		}

		if status == promo.AdminRejected && orgID != nil {
			actor := reviewerID
			if in, ok := promo.WithdrawalRefund(1, *orgID, id, purchaseID, credits,
				promo.SponsorshipItemType(itemType), &actor,
				i18n.TDefault("promo.credits.note.request_rejected")); ok {
				if _, err := consumeCreditsTx(txCtx, tx, in); err != nil {
					return fmt.Errorf("promo postgres: refund rejected sponsorship: %w", err)
				}
			}
		}

		if status == promo.AdminRejected {
			_ = database.SoftExec(txCtx, tx, `
				UPDATE promo.offer_sponsorships
				SET status = 'cancelled', admin_status = 'rejected'
				WHERE sponsorship_request_id = $1;
			`, id)
		}

		auditAction := "promo.sponsorship.reject"
		if status == promo.AdminApproved {
			auditAction = "promo.sponsorship.approve"
		}
		_ = database.WriteAudit(txCtx, tx, database.AuditEntry{
			OrganizationID: orgID,
			ActorUserID:    reviewerID,
			Action:         auditAction,
			EntityType:     "sponsorship_request",
			EntityID:       strconv.FormatInt(id, 10),
			After:          map[string]any{"status": string(status), "notes": notes},
		})

		return nil
	})
}

// ActivateSponsorshipRequest approves a request, deducts credits from the
// purchase, and creates an offer_sponsorship row so the ranking query finds it.
func (r *Repository) ActivateSponsorshipRequest(ctx context.Context, id int64, reviewerID int64) (*promo.SponsorshipRequest, error) {
	var sr *promo.SponsorshipRequest
	err := r.db.InTx(database.AsSystem(ctx), func(txCtx context.Context, tx pgx.Tx) error {
		row := tx.QueryRow(txCtx, sponsorshipRequestColumns+` WHERE sr.id = $1 FOR UPDATE OF sr;`, id)
		sr = &promo.SponsorshipRequest{}
		if err := scanSponsorshipRequest(row, sr); err != nil {
			if database.IsNotFound(err) {
				return apperr.NotFound("sponsorship_request")
			}
			return err
		}
		if sr.AdminStatus != "pending" {
			return apperr.Conflict("sponsorship.already_reviewed", i18n.TDefault("w4_mod.w4str_250_250"))
		}

		// Credits are NOT taken here. They were reserved when the vendor
		// submitted the request (SubmitBatchSponsorshipRequests increments
		// credits_used), and they are released again if the request is rejected
		// or cancelled. Charging a second time on approval meant every
		// sponsorship cost two credits, and a vendor who had spent their
		// balance exactly could not be approved at all: the admin pressed
		// approve and got "رصيد الرعاية غير كافٍ" on a request the vendor had
		// already paid for.
		//
		// Approval is a decision, not a purchase.

		// Mark as approved + active.
		tag, err := tx.Exec(txCtx, `
			UPDATE promo.sponsorship_requests
			SET admin_status = 'approved', status = 'active', reviewed_by = $2, reviewed_at = now(), updated_at = now()
			WHERE id = $1 AND admin_status = 'pending' AND status = 'pending';
		`, id, reviewerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			// A withdrawn request keeps no reservation; activating it would
			// run a sponsorship whose credit was already given back.
			return apperr.Conflict("sponsorship.already_reviewed", i18n.TDefault("w4_mod.w4str_250_250"))
		}

		// Create the offer_sponsorship row for ranking.
		var offerID *int64
		if sr.ItemType == "offer" {
			offerID = &sr.ItemID
		}
		_, err = tx.Exec(txCtx, `
			INSERT INTO promo.offer_sponsorships (
				organization_id, offer_id, package_id, starts_at, expires_at,
				status, item_type, item_id, credits_used, admin_status,
				reviewed_by, reviewed_at, sponsorship_request_id
			) VALUES ($1, $2, $3, $4, $5, 'active', $6, $7, $8, 'approved', $9, now(), $10)
			ON CONFLICT DO NOTHING;
		`, sr.OrganizationID, offerID, sr.PackageID, sr.StartsAt, sr.ExpiresAt,
			string(sr.ItemType), sr.ItemID, sr.CreditsUsed, reviewerID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return sr, nil
}

// CancelSponsorshipRequest withdraws a pending request owned by the org and
// gives its reserved credit back, in one transaction.
//
// The UPDATE moves admin_status off 'pending' as well as status, so the row
// never matches again: a repeated cancel affects zero rows, returns not-found
// and refunds nothing (audit H1). The refund runs only when exactly one row was
// withdrawn; if the refund fails the cancel rolls back with it.
func (r *Repository) CancelSponsorshipRequest(ctx context.Context, id, orgID int64) error {
	return r.db.InTx(ctx, func(txCtx context.Context, tx pgx.Tx) error {
		var (
			purchaseID *int64
			credits    int
			itemType   string
		)
		err := tx.QueryRow(txCtx, `
			UPDATE promo.sponsorship_requests
			SET status = 'cancelled', admin_status = 'cancelled', updated_at = now()
			WHERE id = $1 AND organization_id = $2
			  AND status = 'pending' AND admin_status = 'pending'
			RETURNING purchase_id, credits_used, item_type;
		`, id, orgID).Scan(&purchaseID, &credits, &itemType)
		if database.IsNotFound(err) {
			return apperr.NotFound("sponsorship_request")
		}
		if err != nil {
			return err
		}
		in, ok := promo.WithdrawalRefund(1, orgID, id, purchaseID, credits,
			promo.SponsorshipItemType(itemType), nil,
			i18n.TDefault("promo.credits.note.request_cancelled"))
		if !ok {
			return nil
		}
		if _, err := consumeCreditsTx(txCtx, tx, in); err != nil {
			return fmt.Errorf("promo postgres: refund cancelled sponsorship: %w", err)
		}
		return nil
	})
}
