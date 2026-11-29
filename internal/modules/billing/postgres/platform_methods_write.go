package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/apperr"
)

func (r *Repository) SavePlatformPaymentMethod(ctx context.Context, method *billing.PlatformPaymentMethod) error {
	if err := method.Normalize(); err != nil {
		return err
	}
	return r.db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		// New IDs have no row to lock. Serialize saves of the same ID so the audit
		// before-snapshot describes the value this transaction actually replaces.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('billing.platform_method:'||$1,0))`, method.ID); err != nil {
			return err
		}
		before, err := scanPlatformMethod(tx.QueryRow(ctx, `SELECT `+platformMethodColumns+` FROM billing.platform_payment_methods WHERE id=$1 FOR UPDATE`, method.ID))
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if before != nil && before.ArchivedAt != nil {
			return archivedMethod()
		}
		_, err = tx.Exec(ctx, `INSERT INTO billing.platform_payment_methods(id,name_ar,name_en,provider_type,description_ar,description_en,
   account_name,bank_name,account_number,iban,swift_code,branch_name,instapay_handle,phone_number,
   is_active,is_deposit_enabled,is_checkout_enabled,display_order,kind)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
   ON CONFLICT(id)DO UPDATE SET name_ar=excluded.name_ar,name_en=excluded.name_en,provider_type=excluded.provider_type,
   description_ar=excluded.description_ar,description_en=excluded.description_en,account_name=excluded.account_name,bank_name=excluded.bank_name,
   account_number=excluded.account_number,iban=excluded.iban,swift_code=excluded.swift_code,branch_name=excluded.branch_name,
   instapay_handle=excluded.instapay_handle,phone_number=excluded.phone_number,is_active=excluded.is_active,
   is_deposit_enabled=excluded.is_deposit_enabled,is_checkout_enabled=excluded.is_checkout_enabled,display_order=excluded.display_order,kind=excluded.kind,updated_at=now()`,
			method.ID, method.Name.Get("ar"), method.Name.Get("en"), method.ProviderType, method.Description.Get("ar"), method.Description.Get("en"),
			method.AccountName, method.BankName, method.AccountNumber, method.IBAN, method.SwiftCode, method.BranchName, method.InstaPayHandle, method.PhoneNumber,
			method.IsActive, method.IsDepositEnabled, method.IsCheckoutEnabled, method.DisplayOrder, method.Kind)
		if err != nil {
			return err
		}
		after, err := lockedPlatformMethod(ctx, tx, method.ID)
		if err != nil {
			return err
		}
		action := "updated"
		if before == nil {
			action = "created"
		}
		return recordPlatformMethodAudit(ctx, tx, platformMethodChange{ID: method.ID, Action: action, Before: before, After: after})
	})
}

type platformMethodChange struct {
	ID, Action    string
	Before, After *billing.PlatformPaymentMethod
}

func recordPlatformMethodAudit(ctx context.Context, tx pgx.Tx, in platformMethodChange) error {
	actorID := database.AuditActorIDFrom(ctx)
	kind := "user"
	if actorID == 0 {
		kind = "system"
	}
	return database.WriteAudit(ctx, tx, database.AuditEntry{ActorUserID: actorID, ActorKind: kind, Action: "billing.platform_payment_method." + in.Action, EntityType: "platform_payment_method", EntityID: in.ID, Before: in.Before, After: in.After})
}
func archivedMethod() error {
	return apperr.Conflict("payment_method.archived", "وسيلة الدفع مؤرشفة ولا يمكن تفعيلها أو تعديلها. This payment method is archived and cannot be enabled or edited.")
}
