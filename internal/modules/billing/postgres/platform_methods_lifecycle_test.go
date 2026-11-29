package postgres_test

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing"
	"github.com/moqasem061-dot/dawa24/internal/modules/billing/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
	"github.com/moqasem061-dot/dawa24/internal/shared/i18n"
	"testing"
	"time"
)

func TestPlatformMethodLifecycleAuditAndUsedArchive(t *testing.T) {
	db := getTestDB(t)
	t.Cleanup(db.Close)
	repo := postgres.NewRepository(db)
	base := time.Now().UnixNano() / 1000
	methodID := fmt.Sprintf("audit_method_%d", base)
	ctx := database.WithAuditActorID(database.AsSystem(context.Background()), base)
	var orderID int64
	if err := db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO identity.users(id,email,password_hash)VALUES($1,$2,'test')`, base, methodID+"@example.test"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO org.organizations(id,name)VALUES($1,'{"ar":"منشأة","en":"Organization"}')`, base)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `DELETE FROM commerce.orders WHERE id=$1`, orderID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM billing.platform_payment_methods WHERE id IN ($1,$2)`, methodID, methodID+"_unused"); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM identity.users WHERE id=$1`, base); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `DELETE FROM org.organizations WHERE id=$1`, base)
			return err
		})
	})
	pm := &billing.PlatformPaymentMethod{ID: methodID, Name: i18n.New("حوالة", "Transfer"), ProviderType: "bank", IsActive: true, IsCheckoutEnabled: true}
	if err := repo.SavePlatformPaymentMethod(ctx, pm); err != nil {
		t.Fatal(err)
	}
	pm.Name = i18n.New("حوالة محدثة", "Updated transfer")
	if err := repo.SavePlatformPaymentMethod(ctx, pm); err != nil {
		t.Fatal(err)
	}
	if err := repo.TogglePlatformPaymentMethod(ctx, methodID, false); err != nil {
		t.Fatal(err)
	}
	if err := repo.TogglePlatformPaymentMethodCheckout(ctx, methodID, false); err != nil {
		t.Fatal(err)
	}
	if err := db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO commerce.orders(order_number,customer_id,organization_id,payment_method)VALUES($1,$2,$2,$1)RETURNING id`, methodID, base).Scan(&orderID)
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeletePlatformPaymentMethod(ctx, methodID); err != nil {
		t.Fatal(err)
	}
	archived, err := repo.GetPlatformPaymentMethod(ctx, methodID)
	if err != nil || archived.ArchivedAt == nil || archived.IsActive || archived.IsCheckoutEnabled {
		t.Fatalf("used method not archived: %+v err=%v", archived, err)
	}
	if err := repo.DeletePlatformPaymentMethod(ctx, "wallet"); err == nil {
		t.Fatal("integrated wallet deleted")
	}
	var count int
	if err := db.InReadTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM platform.audit_log WHERE entity_id=$1 AND action LIKE 'billing.platform_payment_method.%' AND "after" IS NOT NULL AND actor_user_id=$2`, methodID, base).Scan(&count)
	}); err != nil || count != 5 {
		t.Fatalf("audit rows=%d want=5 err=%v", count, err)
	}
	pm.ID = methodID + "_unused"
	if err := repo.SavePlatformPaymentMethod(ctx, pm); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeletePlatformPaymentMethod(ctx, pm.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetPlatformPaymentMethod(ctx, pm.ID); err == nil {
		t.Fatal("unused method retained after delete")
	}
}
