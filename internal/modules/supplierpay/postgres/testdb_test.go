package postgres

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/platform/config"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// testDB opens the integration database as the least-privilege application
// role. It skips when no database is configured, and when the role bypasses
// row-level security (a superuser would report leaks that do not exist in
// production and hide the ones that do).
func testDB(t *testing.T) *database.DB {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping database integration test in short mode")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("DATABASE_URL or TEST_DATABASE_URL must be set in CI")
		}
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := database.Open(ctx, config.Database{
		URL: dsn, MaxConns: 8, MinConns: 1, MaxConnLifetime: time.Hour,
		MaxConnIdleTime: 30 * time.Minute, StatementTimeout: 20 * time.Second,
	})
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("cannot connect to the database: %v", err)
		}
		t.Skipf("cannot connect to the database: %v", err)
	}
	t.Cleanup(db.Close)
	var super bool
	if err := db.Pool().QueryRow(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&super); err == nil && super {
		t.Skip("connected as a role that bypasses row-level security; point TEST_DATABASE_URL at dawa24_app")
	}
	var present bool
	if err := db.Pool().QueryRow(ctx, `SELECT to_regclass('supplierpay.invoices') IS NOT NULL`).Scan(&present); err != nil || !present {
		t.Fatalf("supplierpay schema is missing: run `cli migrate` as an admin role first (err=%v)", err)
	}
	return db
}

var seedCounter atomic.Int64

// fixture is one supplier, one buyer organization with a branch and user, and
// a pending order with a single shipment from the supplier. Every id is time
// based so concurrent packages never collide.
type fixture struct {
	SupplierOrg, BuyerOrg, OtherOrg int64
	SupplierUser, BuyerUser         int64
	BuyerBranch                     int64
	OrderID, ShipmentID             int64
	ShipmentNumber                  string
}

// seedFixture writes the rows through the system context and removes them when
// the test ends.
func seedFixture(t *testing.T, db *database.DB) *fixture {
	t.Helper()
	ctx := database.AsSystem(context.Background())
	base := time.Now().UnixNano()/1000 + seedCounter.Add(10)
	fx := &fixture{
		SupplierOrg: base, BuyerOrg: base + 1, OtherOrg: base + 2,
		SupplierUser: base, BuyerUser: base + 1,
		ShipmentNumber: fmt.Sprintf("SPY-%d-1", base),
	}
	err := db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO org.organizations (id, name) VALUES
			($1, '{"en":"SPY supplier"}'), ($2, '{"en":"SPY buyer"}'), ($3, '{"en":"SPY other"}')`,
			fx.SupplierOrg, fx.BuyerOrg, fx.OtherOrg); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO identity.users (id, email, password_hash) VALUES
			($1, $3, 'x'), ($2, $4, 'x')`, fx.SupplierUser, fx.BuyerUser,
			fmt.Sprintf("spy-s-%d@example.test", base), fmt.Sprintf("spy-b-%d@example.test", base)); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO org.branches (organization_id, name) VALUES ($1, '{"en":"SPY branch"}') RETURNING id`,
			fx.BuyerOrg).Scan(&fx.BuyerBranch); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO commerce.orders (order_number, customer_id, organization_id, status, subtotal, shipping_fee, total_amount, payment_method)
			VALUES ($1, $2, $3, 'pending', 100.10, 25.00, 125.10, 'stryve') RETURNING id`,
			fmt.Sprintf("SPY-%d", base), fx.BuyerUser, fx.BuyerOrg).Scan(&fx.OrderID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO commerce.order_shipments (order_id, organization_id, shipment_number, status, subtotal, shipping_fee, total_amount)
			VALUES ($1, $2, $3, 'pending', 100.10, 25.00, 125.10) RETURNING id`,
			fx.OrderID, fx.SupplierOrg, fx.ShipmentNumber).Scan(&fx.ShipmentID)
	})
	if err != nil {
		t.Fatalf("seed fixture: %v", err)
	}
	t.Cleanup(func() { fx.cleanup(db) })
	return fx
}

func (fx *fixture) cleanup(db *database.DB) {
	ctx := database.AsSystem(context.Background())
	_ = db.InTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		for _, q := range []string{
			`DELETE FROM public.river_job WHERE kind IN ('supplierpay.create_invoice','supplierpay.cancel_invoice','supplierpay.check_invoice') AND (args->>'supplier_org_id')::bigint=$1`,
			`DELETE FROM supplierpay.invoices WHERE supplier_org_id = $1`,
			`DELETE FROM supplierpay.connections WHERE organization_id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, fx.SupplierOrg); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM commerce.orders WHERE id = $1`, fx.OrderID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM identity.users WHERE id IN ($1, $2)`, fx.SupplierUser, fx.BuyerUser); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM org.organizations WHERE id IN ($1, $2, $3)`, fx.SupplierOrg, fx.BuyerOrg, fx.OtherOrg)
		return err
	})
}
