package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
	"github.com/moqasem061-dot/dawa24/internal/platform/database"
)

// productLinksSQL pages the supplier's links of one integration with the
// supplier's own offer: its variant and the stock its warehouses hold. Every
// table here is the supplier's own and is read under its tenant. $1 org, $2
// integration, $3 keyset (link id), $4 optional exact code, $5 limit.
const productLinksSQL = `SELECT l.id, l.external_code, l.link_source, l.tax_percent, l.created_at, l.last_synced_at,
	v.id, l.product_id, v.name, COALESCE(v.sku, ''), COALESCE(v.barcode, ''), COALESCE(v.unit, ''), v.batch_number,
	v.price, v.discount,
	COALESCE((SELECT SUM(st.quantity) FROM inventory.stocks st
	          WHERE st.product_variant_id = v.id AND st.organization_id = l.organization_id
	            AND st.deleted_at IS NULL), 0)::bigint,
	v.expiry_date, v.min_order_qty, v.quota_limit, v.status, v.deleted_at IS NOT NULL, v.updated_at
FROM erp.product_links l
JOIN catalog.product_variants v ON v.id = l.variant_id AND v.organization_id = l.organization_id
WHERE l.organization_id = $1 AND l.integration_id = $2 AND l.id > $3
  AND ($4::text = '' OR l.external_code = $4::text)
ORDER BY l.id
LIMIT $5`

// ListProductLinks pages one integration's links in link order, then adds the
// linked product of each offer (plan.md E10, through linkedProductsAsSystem).
func (r *Repository) ListProductLinks(ctx context.Context, orgID, integrationID int64, f erp.LinkFilter) ([]erp.LinkedOffer, error) {
	limit := f.Limit
	if limit <= 0 || limit > erp.SyncItemsPageMax {
		limit = erp.SyncItemsPageMax
	}
	var out []erp.LinkedOffer
	err := r.db.InReadTx(database.WithTenant(ctx, orgID), func(ctx context.Context, tx pgx.Tx) error {
		cursor, err := tx.Query(ctx, productLinksSQL, orgID, integrationID, f.AfterID, f.Code, limit)
		if err != nil {
			return err
		}
		defer cursor.Close()
		for cursor.Next() {
			var o erp.LinkedOffer
			if err := cursor.Scan(&o.ID, &o.ExternalCode, &o.LinkSource, &o.TaxPercent, &o.LinkedAt, &o.LastSyncedAt,
				&o.VariantID, &o.ProductID, &o.OfferName, &o.SKU, &o.Barcode, &o.Unit, &o.BatchNumber,
				&o.Price, &o.Discount, &o.Stock,
				&o.ExpiryDate, &o.MinOrderQty, &o.QuotaLimit, &o.Status, &o.Deleted, &o.UpdatedAt); err != nil {
				return err
			}
			out = append(out, o)
		}
		return cursor.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("erp: list product links: %w", err)
	}
	ids := make([]int64, 0, len(out))
	for _, o := range out {
		ids = append(ids, o.VariantID)
	}
	found, err := r.linkedProductsAsSystem(ctx, orgID, ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if d, ok := found[out[i].VariantID]; ok {
			product := d.product
			out[i].ProductName, out[i].Product = d.name, &product
		}
	}
	return out, nil
}
