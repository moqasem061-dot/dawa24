package postgres

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// seedAllTables writes one row in every supplierpay table, owned by the
// supplier/buyer pair of the fixture. It returns the id of each row by table.
func seedAllTables(t *testing.T, db *database.DB, fx *fixture) map[string]int64 {
	t.Helper()
	ids := map[string]int64{}
	err := db.InTx(database.AsSystem(context.Background()), func(ctx context.Context, tx pgx.Tx) error {
		insert := func(table, sql string, args ...any) error {
			var id int64
			if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
				return fmt.Errorf("%s: %w", table, err)
			}
			ids[table] = id
			return nil
		}
		if err := insert("connections", `INSERT INTO supplierpay.connections (organization_id, connected_by, client_id_hint)
			VALUES ($1, $2, 'abcd') RETURNING id`, fx.SupplierOrg, fx.SupplierUser); err != nil {
			return err
		}
		connID := ids["connections"]
		if err := insert("credential_versions", `INSERT INTO supplierpay.credential_versions
			(connection_id, organization_id, version, state, client_id_enc, client_secret_enc, signing_key_enc, key_id, client_id_hint)
			VALUES ($1, $2, 1, 'current', '', '', '', 'v1', 'abcd') RETURNING id`, connID, fx.SupplierOrg); err != nil {
			return err
		}
		if err := insert("invoices", `INSERT INTO supplierpay.invoices
			(supplier_org_id, buyer_org_id, buyer_branch_id, order_id, shipment_id, connection_id, credentials_version,
			 supplier_reference, amount, status, return_token_hash)
			VALUES ($1, $2, $3, $4, $5, $6, 1, $7, 125.10, 'preparing', decode(repeat('ab', 32), 'hex')) RETURNING id`,
			fx.SupplierOrg, fx.BuyerOrg, fx.BuyerBranch, fx.OrderID, fx.ShipmentID, connID,
			fmt.Sprintf("D24-%s-ABCDEFGH", fx.ShipmentNumber)); err != nil {
			return err
		}
		invID := ids["invoices"]
		if err := insert("invoice_events", `INSERT INTO supplierpay.invoice_events (invoice_id, to_status, source)
			VALUES ($1, 'preparing', 'accept') RETURNING id`, invID); err != nil {
			return err
		}
		if err := insert("refunds", `INSERT INTO supplierpay.refunds (invoice_id, amount, reason)
			VALUES ($1, 125.10, 'cancelled') RETURNING id`, invID); err != nil {
			return err
		}
		if err := insert("buyer_numbers", `INSERT INTO supplierpay.buyer_numbers (buyer_org_id, buyer_branch_id, mobile_number, source)
			VALUES ($1, $2, '01012345678', 'typed') RETURNING id`, fx.BuyerOrg, fx.BuyerBranch); err != nil {
			return err
		}
		if err := insert("callback_receipts", `INSERT INTO supplierpay.callback_receipts(connection_id,organization_id,kind,signature_ok,invoice_id,outcome)VALUES($1,$2,'callback',false,$3,'bad_signature')RETURNING id`, connID, fx.SupplierOrg, invID); err != nil {
			return err
		}
		return insert("lookup_attempts", `INSERT INTO supplierpay.lookup_attempts (buyer_org_id, buyer_branch_id, number_suffix, kind)
			VALUES ($1, $2, '678', 'typed') RETURNING id`, fx.BuyerOrg, fx.BuyerBranch)
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	return ids
}

func countAs(t *testing.T, db *database.DB, org int64, table string, id int64) int {
	t.Helper()
	var n int
	err := db.InReadTx(database.WithTenant(context.Background(), org), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM supplierpay."+table+" WHERE id = $1", id).Scan(&n)
	})
	if err != nil {
		t.Fatalf("count %s as org %d: %v", table, org, err)
	}
	return n
}

// TestTenantIsolation proves, for every supplierpay table, that a cross-tenant
// read returns zero rows, and that the two sides of a payment see exactly what
// the design says they see.
func TestTenantIsolation(t *testing.T) {
	db := testDB(t)
	fx := seedFixture(t, db)
	ids := seedAllTables(t, db, fx)

	// who sees what: supplier, buyer, a third unrelated organization.
	type want struct{ supplier, buyer, other int }
	expect := map[string]want{
		"callback_receipts":   {1, 0, 0},
		"connections":         {1, 0, 0}, // the buyer never sees a supplier's connection
		"credential_versions": {1, 0, 0},
		"invoices":            {1, 1, 0}, // both parties to the payment
		"invoice_events":      {1, 1, 0},
		"refunds":             {1, 1, 0},
		"buyer_numbers":       {0, 1, 0}, // a supplier can never read a buyer's number
		"lookup_attempts":     {0, 1, 0},
	}
	for table, w := range expect {
		id, ok := ids[table]
		if !ok {
			t.Fatalf("no seeded row for %s", table)
		}
		for who, tc := range map[string]struct {
			org  int64
			want int
		}{
			"supplier": {fx.SupplierOrg, w.supplier},
			"buyer":    {fx.BuyerOrg, w.buyer},
			"other":    {fx.OtherOrg, w.other},
		} {
			if got := countAs(t, db, tc.org, table, id); got != tc.want {
				t.Errorf("%s: %s sees %d rows, want %d", table, who, got, tc.want)
			}
		}
		// No tenant at all (an unscoped request) must also see nothing.
		var n int
		if err := db.InReadTx(context.Background(), func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM supplierpay."+table).Scan(&n)
		}); err != nil {
			t.Fatalf("%s unscoped: %v", table, err)
		}
		if n != 0 {
			t.Errorf("%s: a context with no tenant sees %d rows, want 0", table, n)
		}
	}
}

// TestTenantIsolation_WritesAreScoped proves a tenant cannot write rows it
// could not read: a third organization cannot insert a connection for the
// supplier, and the buyer cannot insert a buyer number for another buyer.
func TestTenantIsolation_WritesAreScoped(t *testing.T) {
	db := testDB(t)
	fx := seedFixture(t, db)
	err := db.InTx(database.WithTenant(context.Background(), fx.OtherOrg), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.connections (organization_id, connected_by) VALUES ($1, $2)`,
			fx.SupplierOrg, fx.SupplierUser)
		return err
	})
	if err == nil {
		t.Fatal("a third organization inserted a connection for the supplier")
	}
	err = db.InTx(database.WithTenant(context.Background(), fx.SupplierOrg), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO supplierpay.buyer_numbers (buyer_org_id, buyer_branch_id, mobile_number, source)
			VALUES ($1, $2, '01012345678', 'typed')`, fx.BuyerOrg, fx.BuyerBranch)
		return err
	})
	if err == nil {
		t.Fatal("the supplier inserted a buyer number for the buyer")
	}
}

// The admin repository is the one deliberate cross-tenant read of connections:
// it sees every supplier's connection, and never a credential column.
func TestAdminRepositoryListsEveryConnectionWithoutSecrets(t *testing.T) {
	db := testDB(t)
	fx := seedFixture(t, db)
	seedAllTables(t, db, fx)
	list, err := NewAdminRepository(db).ListConnections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range list {
		if c.OrganizationID == fx.SupplierOrg {
			found = true
			if c.ClientIDHint != "abcd" {
				t.Errorf("hint = %q", c.ClientIDHint)
			}
		}
	}
	if !found {
		t.Fatal("the admin list does not include the supplier's connection")
	}
	// A tenant's own context sees only its own connection.
	var n int
	err = db.InReadTx(database.WithTenant(context.Background(), fx.OtherOrg), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM supplierpay.connections`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("another organization sees %d connections (%v)", n, err)
	}
}
