package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/supplierpay"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

func (r *Repository) NumberCandidates(ctx context.Context, target supplierpay.NumberTarget) ([]supplierpay.NumberCandidate, error) {
	var remembered, branch, user string
	var rememberedConfirmed bool
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT COALESCE(n.mobile_number,''),COALESCE(n.confirmed_at IS NOT NULL,false),COALESCE(b.phone,''),COALESCE(u.phone,'')
   FROM org.branches b JOIN commerce.orders o ON o.branch_id=b.id AND o.id=$3 AND o.organization_id=$1
   LEFT JOIN supplierpay.buyer_numbers n ON n.buyer_branch_id=b.id AND n.buyer_org_id=$1
   LEFT JOIN identity.users u ON u.id=o.customer_id WHERE b.id=$2 AND b.organization_id=$1`, target.BuyerOrgID, target.BuyerBranchID, target.OrderID).Scan(&remembered, &rememberedConfirmed, &branch, &user)
	})
	return []supplierpay.NumberCandidate{{Mobile: remembered, Source: "remembered", Confirmed: rememberedConfirmed}, {Mobile: branch, Source: "branch"}, {Mobile: user, Source: "user"}}, err
}

func (r *Repository) NumberConfirmed(ctx context.Context, target supplierpay.NumberTarget) (bool, error) {
	var confirmed bool
	err := r.db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM supplierpay.buyer_numbers WHERE buyer_org_id=$1 AND buyer_branch_id=$2 AND confirmed_at IS NOT NULL)`, target.BuyerOrgID, target.BuyerBranchID).Scan(&confirmed)
	})
	return confirmed, err
}

func (r *Repository) ReserveNumberLookup(ctx context.Context, in supplierpay.NumberLookup) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockBuyerBranch(ctx, tx, in.Target); err != nil {
			return err
		}
		window, limit := time.Hour, 10
		if in.Kind == "typed" {
			window, limit = 10*time.Minute, 3
		} else if in.Kind != "auto" {
			return apperr.NotFound("lookup")
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM supplierpay.lookup_attempts WHERE buyer_org_id=$1 AND buyer_branch_id=$2 AND kind=$3 AND created_at>$4`, in.Target.BuyerOrgID, in.Target.BuyerBranchID, in.Kind, in.At.Add(-window)).Scan(&count); err != nil {
			return err
		}
		if count >= limit {
			wait := "ساعة"
			waitEN := "an hour"
			if in.Kind == "typed" {
				wait, waitEN = "10 دقائق", "10 minutes"
			}
			return apperr.New(apperr.KindRateLimited, supplierpay.NumberRateLimitCode,
				"محاولات كثيرة للتحقق من الرقم. حاول مرة أخرى بعد "+wait+". Too many number checks; try again in "+waitEN+".")
		}
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.lookup_attempts(buyer_org_id,buyer_branch_id,number_suffix,kind,created_at)VALUES($1,$2,$3,$4,$5)`, in.Target.BuyerOrgID, in.Target.BuyerBranchID, in.Suffix, in.Kind, in.At)
		return err
	})
}

func (r *Repository) SaveBuyerNumber(ctx context.Context, target supplierpay.NumberTarget, candidate supplierpay.NumberCandidate, at time.Time) error {
	return r.db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockBuyerBranch(ctx, tx, target); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.buyer_numbers(buyer_org_id,buyer_branch_id,mobile_number,source,confirmed_at,updated_by)
   VALUES($1,$2,$3,$4,CASE WHEN $5 THEN $6::timestamptz ELSE NULL END,$7)
   ON CONFLICT(buyer_branch_id)DO UPDATE SET mobile_number=excluded.mobile_number,source=excluded.source,confirmed_at=excluded.confirmed_at,updated_by=excluded.updated_by
   WHERE supplierpay.buyer_numbers.buyer_org_id=$1`, target.BuyerOrgID, target.BuyerBranchID, candidate.Mobile, candidate.Source, candidate.Confirmed, at, target.ActorUserID)
		return err
	})
}

func lockBuyerBranch(ctx context.Context, tx pgx.Tx, target supplierpay.NumberTarget) error {
	var id int64
	return tx.QueryRow(ctx, `SELECT id FROM org.branches WHERE id=$1 AND organization_id=$2 AND deleted_at IS NULL FOR UPDATE`, target.BuyerBranchID, target.BuyerOrgID).Scan(&id)
}
