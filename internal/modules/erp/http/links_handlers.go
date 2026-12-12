package http

import (
	"net/http"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
)

// listProductLinks is GET /products/links: the codes of the key's ERP linked
// to Dawa24, in link order, each with the supplier's own offer and the linked
// product's details. The organization and integration come from the key.
func (h *Handler) listProductLinks(w http.ResponseWriter, r *http.Request) {
	principal, ok := principalFromContext(r.Context())
	if !ok {
		writeError(w, r, erp.NewError("ERP_AUTH_MISSING", 401, nil))
		return
	}
	cursor, err := decodeCursorParam(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	limit, err := itemsLimit(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	rows, err := h.svc.ListProductLinks(r.Context(), principal, erp.LinkFilter{
		AfterID: cursor, Code: r.URL.Query().Get("code"), Limit: limit,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	var lastID int64
	if len(rows) == limit {
		lastID = rows[len(rows)-1].ID
	}
	writePage(w, r, linkRows(rows), pageJSON(limit, lastID))
}

// linkRows is the wire shape fixed by the OpenAPI ProductLink schema. Money is
// a decimal string; dates are YYYY-MM-DD; absent values are null.
func linkRows(rows []erp.LinkedOffer) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, o := range rows {
		var tax, productID, expiry, quota, lastSynced any
		if o.TaxPercent != nil {
			tax = *o.TaxPercent
		}
		if o.ProductID != nil {
			productID = *o.ProductID
		}
		if o.ExpiryDate != nil {
			expiry = o.ExpiryDate.Format("2006-01-02")
		}
		if o.QuotaLimit != nil {
			quota = *o.QuotaLimit
		}
		if o.LastSyncedAt != nil {
			lastSynced = *o.LastSyncedAt
		}
		var offerName any
		if name := decodeProductName(o.OfferName); name != nil {
			offerName = name
		}
		status := o.Status
		if o.Deleted {
			status = "deleted"
		}
		out = append(out, map[string]any{
			"externalProductCode": o.ExternalCode,
			"linkSource":          o.LinkSource,
			"taxPercent":          tax,
			"linkedAt":            o.LinkedAt,
			"lastSyncedAt":        lastSynced,
			"dawa24VariantId":     o.VariantID,
			"dawa24ProductId":     productID,
			"offer": map[string]any{
				"name":        offerName,
				"sku":         orNull(o.SKU),
				"barcode":     orNull(o.Barcode),
				"unit":        orNull(o.Unit),
				"batchNumber": orNull(o.BatchNumber),
				"publicPrice": o.Price,
				"discount":    o.Discount,
				"stock":       o.Stock,
				"expiryDate":  expiry,
				"minOrderQty": o.MinOrderQty,
				"quotaLimit":  quota,
				"status":      status,
				"active":      o.Active(),
				"updatedAt":   o.UpdatedAt,
			},
			"product": productBlock(o.ProductName, o.Product),
		})
	}
	return out
}
