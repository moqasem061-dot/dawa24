package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
)

const platformMethodColumns = `id,name_ar,name_en,provider_type,description_ar,description_en,
 account_name,bank_name,account_number,iban,swift_code,branch_name,instapay_handle,phone_number,
 is_active,is_deposit_enabled,is_checkout_enabled,display_order,created_at,updated_at,kind,archived_at`

type platformMethodRow interface{ Scan(...any) error }

func scanPlatformMethod(row platformMethodRow) (*billing.PlatformPaymentMethod, error) {
	var method billing.PlatformPaymentMethod
	var nameAR, nameEN, descriptionAR, descriptionEN string
	err := row.Scan(&method.ID, &nameAR, &nameEN, &method.ProviderType, &descriptionAR, &descriptionEN,
		&method.AccountName, &method.BankName, &method.AccountNumber, &method.IBAN, &method.SwiftCode, &method.BranchName, &method.InstaPayHandle, &method.PhoneNumber,
		&method.IsActive, &method.IsDepositEnabled, &method.IsCheckoutEnabled, &method.DisplayOrder, &method.CreatedAt, &method.UpdatedAt, &method.Kind, &method.ArchivedAt)
	if err != nil {
		return nil, err
	}
	method.Name = i18n.New(nameAR, nameEN)
	method.Description = i18n.New(descriptionAR, descriptionEN)
	method.ScopeFieldsToProvider()
	return &method, nil
}

func (r *Repository) ListPlatformPaymentMethods(ctx context.Context, onlyActive bool) ([]*billing.PlatformPaymentMethod, error) {
	var methods []*billing.PlatformPaymentMethod
	err := r.db.InReadTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+platformMethodColumns+` FROM billing.platform_payment_methods
   WHERE (NOT $1::boolean OR (is_active AND archived_at IS NULL)) ORDER BY display_order,id`, onlyActive)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			method, err := scanPlatformMethod(rows)
			if err != nil {
				return err
			}
			methods = append(methods, method)
		}
		return rows.Err()
	})
	return methods, err
}

func (r *Repository) GetPlatformPaymentMethod(ctx context.Context, id string) (*billing.PlatformPaymentMethod, error) {
	var method *billing.PlatformPaymentMethod
	err := r.db.InReadTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		method, err = scanPlatformMethod(tx.QueryRow(ctx, `SELECT `+platformMethodColumns+` FROM billing.platform_payment_methods WHERE id=$1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("platform_payment_method")
		}
		return err
	})
	return method, err
}

func lockedPlatformMethod(ctx context.Context, tx pgx.Tx, id string) (*billing.PlatformPaymentMethod, error) {
	method, err := scanPlatformMethod(tx.QueryRow(ctx, `SELECT `+platformMethodColumns+` FROM billing.platform_payment_methods WHERE id=$1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("platform_payment_method")
	}
	return method, err
}
