package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// linkedProductSQL reads the public catalog details of the variants a
// supplier's codes are linked to. The product usually belongs to the master
// catalog, not to the supplier, so the tenant cannot see it under RLS; the
// read runs as system and returns catalog fields only. $1 is the supplier
// (the variant must be its own), $2 the variant ids.
const linkedProductSQL = `SELECT v.id, p.name,
	COALESCE(NULLIF(v.barcode, ''), p.barcode, ''),
	COALESCE(NULLIF(v.sku, ''), p.sku, ''),
	COALESCE(NULLIF(p.company, ''), p.manufacturing_companies, ''),
	COALESCE(p.scientific_name, ''), COALESCE(p.active, ''),
	COALESCE(p.dosage_form, ''), COALESCE(p.concentration, ''),
	COALESCE(NULLIF(v.unit, ''), p.unit, ''),
	c.name
FROM catalog.product_variants v
JOIN catalog.products p ON p.id = v.product_id
LEFT JOIN catalog.categories c ON c.id = p.category_id AND c.deleted_at IS NULL
WHERE v.organization_id = $1 AND v.id = ANY($2)`

// linkedDetails is one variant's linked product: its {ar,en} name and details.
type linkedDetails struct {
	name    []byte
	product erp.LinkedProduct
}

// linkedProductsAsSystem reads the linked product of each of the supplier's
// variants, keyed by variant id. plan.md E10: the product usually belongs to
// the master catalog, which the supplier cannot see under its own tenant. The
// statement is limited to the supplier's own variants and returns catalog
// fields only. It serves the sync item results and the product links list.
func (r *Repository) linkedProductsAsSystem(ctx context.Context, orgID int64, variantIDs []int64) (map[int64]linkedDetails, error) {
	out := make(map[int64]linkedDetails, len(variantIDs))
	if len(variantIDs) == 0 {
		return out, nil
	}
	err := r.db.InReadTx(database.AsSystem(ctx), func(ctx context.Context, tx pgx.Tx) error {
		cursor, err := tx.Query(ctx, linkedProductSQL, orgID, variantIDs)
		if err != nil {
			return err
		}
		defer cursor.Close()
		for cursor.Next() {
			var id int64
			var d linkedDetails
			p := &d.product
			if err := cursor.Scan(&id, &d.name, &p.Barcode, &p.SKU, &p.Company, &p.ScientificName,
				&p.ActiveIngredient, &p.DosageForm, &p.Concentration, &p.Unit, &p.Category); err != nil {
				return err
			}
			out[id] = d
		}
		return cursor.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("erp: load linked products: %w", err)
	}
	return out, nil
}

// attachLinkedProducts fills ProductName and Product on the linked sync items.
func (r *Repository) attachLinkedProducts(ctx context.Context, orgID int64, items []erp.SyncItemRow) error {
	var ids []int64
	for _, item := range items {
		if item.VariantID != nil {
			ids = append(ids, *item.VariantID)
		}
	}
	found, err := r.linkedProductsAsSystem(ctx, orgID, ids)
	if err != nil {
		return err
	}
	for i := range items {
		if items[i].VariantID == nil {
			continue
		}
		if d, ok := found[*items[i].VariantID]; ok {
			product := d.product
			items[i].ProductName, items[i].Product = d.name, &product
		}
	}
	return nil
}
