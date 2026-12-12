package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	erppg "github.com/moqasem061-dot/dawa24/internal/modules/erp/postgres"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// TestERPProductLinks_ListsOfferAndMasterProduct runs GET /products/links' SQL
// against real Postgres: a supplier's code linked to its own variant whose
// product sits in another organization's (the master) catalog. The supplier
// gets its offer, the stock of its warehouses and the master product's
// details (plan.md E10); another organization reads zero links.
func TestERPProductLinks_ListsOfferAndMasterProduct(t *testing.T) {
	db := getTestDB(t)
	if db == nil {
		t.Fatal("product links test requires a database")
	}
	t.Cleanup(db.Close)
	ctx := context.Background()
	supplier := time.Now().UnixNano()/1000 + 700
	master, other := supplier+1, supplier+2
	var integration, otherIntegration, variant, product int64
	err := db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO org.organizations (id, name) VALUES
			($1, '{"en":"Links supplier"}'), ($2, '{"en":"Links master"}'), ($3, '{"en":"Links other"}')`, supplier, master, other); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO erp.integrations (organization_id, provider) VALUES ($1, 'orgasoft') RETURNING id`, supplier).Scan(&integration); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO erp.integrations (organization_id, provider) VALUES ($1, 'orgasoft') RETURNING id`, other).Scan(&otherIntegration); err != nil {
			return err
		}
		var category int64
		if err := tx.QueryRow(ctx, `INSERT INTO catalog.categories (name) VALUES ('{"ar":"مسكنات","en":"Pain relief"}') RETURNING id`).Scan(&category); err != nil {
			return err
		}
		t.Cleanup(func() {
			_ = db.InTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `DELETE FROM catalog.categories WHERE id = $1`, category)
				return err
			})
		})
		if err := tx.QueryRow(ctx, `INSERT INTO catalog.products (organization_id, category_id, name, barcode, company, scientific_name, dosage_form)
			VALUES ($1, $2, '{"ar":"بانادول اكسترا","en":"Panadol Extra"}', '6221024000123', 'GSK', 'Paracetamol', 'Tablet') RETURNING id`,
			master, category).Scan(&product); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO catalog.product_variants (organization_id, product_id, name, sku, price, discount, expiry_date, quota_limit)
			VALUES ($1, $2, '{"ar":"بانادول اكسترا","en":"بانادول اكسترا"}', 'L-100245', 62.50, 12.50, '2027-09-30', 20) RETURNING id`,
			supplier, product).Scan(&variant); err != nil {
			return err
		}
		var warehouse int64
		if err := tx.QueryRow(ctx, `INSERT INTO inventory.warehouses (organization_id, name) VALUES ($1, 'Links warehouse') RETURNING id`, supplier).Scan(&warehouse); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO inventory.stocks (organization_id, warehouse_id, product_id, product_variant_id, quantity) VALUES ($1, $2, $3, $4, 340)`,
			supplier, warehouse, product, variant); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO erp.product_links (organization_id, integration_id, external_code, variant_id, product_id, link_source, tax_percent, last_synced_at)
			VALUES ($1, $2, '100245', $3, $4, 'engine', 14, now())`, supplier, integration, variant, product)
		return err
	})
	if err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	cleanupERPOrgs(t, db, ctx, supplier, master, other)

	repo := erppg.New(db)
	rows, err := repo.ListProductLinks(ctx, supplier, integration, erp.LinkFilter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("links = %d, want 1", len(rows))
	}
	o := rows[0]
	if o.ExternalCode != "100245" || o.VariantID != variant || o.ProductID == nil || *o.ProductID != product || o.LinkSource != "engine" {
		t.Errorf("link = %+v", o)
	}
	if o.Price.String() != "62.50" || o.Discount.String() != "12.50" || o.Stock != 340 {
		t.Errorf("offer price, discount, stock = %s, %s, %d", o.Price, o.Discount, o.Stock)
	}
	if o.TaxPercent == nil || o.TaxPercent.String() != "14.00" {
		t.Errorf("tax = %v, want 14.00", o.TaxPercent)
	}
	if o.ExpiryDate == nil || o.ExpiryDate.Format("2006-01-02") != "2027-09-30" || o.QuotaLimit == nil || *o.QuotaLimit != 20 || !o.Active() {
		t.Errorf("offer expiry, quota, active = %v, %v, %v", o.ExpiryDate, o.QuotaLimit, o.Active())
	}
	if o.Product == nil || o.Product.Company != "GSK" || o.Product.ScientificName != "Paracetamol" || o.Product.Barcode != "6221024000123" || len(o.Product.Category) == 0 {
		t.Fatalf("master product details missing: %+v", o.Product)
	}
	if string(o.ProductName) == "" {
		t.Error("master product name missing")
	}

	if rows, err := repo.ListProductLinks(ctx, supplier, integration, erp.LinkFilter{Code: "nope", Limit: 10}); err != nil || len(rows) != 0 {
		t.Errorf("unknown code: rows %d, err %v", len(rows), err)
	}
	// Another organization, even naming the supplier's integration, reads nothing.
	for _, integ := range []int64{otherIntegration, integration} {
		if rows, err := repo.ListProductLinks(ctx, other, integ, erp.LinkFilter{Limit: 10}); err != nil || len(rows) != 0 {
			t.Errorf("other org via integration %d: rows %d, err %v", integ, len(rows), err)
		}
	}
}
