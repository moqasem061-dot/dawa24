package http

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/modules/erp"
)

// syncItemRows builds the wire rows shared by GET /items and the status
// `results` groups. Shape fixed by the OpenAPI SyncItem schema: internal ids
// stay on the server; code and message are null on success; the linked
// product fields are null for an item that is not linked.
func syncItemRows(items []erp.SyncItemRow) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		var code, message any
		if item.Code != nil && *item.Code != "" {
			code, message = *item.Code, itemMessage(item)
		}
		var variantID, productName any
		if item.VariantID != nil {
			variantID = *item.VariantID
		}
		if name := decodeProductName(item.ProductName); name != nil {
			productName = name
		}
		out = append(out, map[string]any{
			"position":            item.Position,
			"externalProductCode": item.ExternalCode,
			"state":               item.State,
			"linked":              erp.IsLinkedState(item.State),
			"dawa24VariantId":     variantID,
			"productName":         productName,
			"product":             linkedProduct(item),
			"code":                code,
			"message":             message,
		})
	}
	return out
}

// linkedProduct is the `product` block of a sync item.
func linkedProduct(item erp.SyncItemRow) any {
	return productBlock(item.ProductName, item.Product)
}

// productBlock is the `product` block: the details of the Dawa24 product a
// code is linked to, each field null when the catalog has no value. The whole
// block is null when there is no linked product.
func productBlock(rawName []byte, p *erp.LinkedProduct) any {
	if p == nil {
		return nil
	}
	name := decodeProductName(rawName)
	var category any
	if c := decodeProductName(p.Category); c != nil {
		category = c
	}
	return map[string]any{
		"nameAr":           orNull(name["ar"]),
		"nameEn":           orNull(name["en"]),
		"company":          orNull(p.Company),
		"barcode":          orNull(p.Barcode),
		"sku":              orNull(p.SKU),
		"scientificName":   orNull(p.ScientificName),
		"activeIngredient": orNull(p.ActiveIngredient),
		"dosageForm":       orNull(p.DosageForm),
		"concentration":    orNull(p.Concentration),
		"unit":             orNull(p.Unit),
		"category":         category,
	}
}

// orNull trims s and returns nil for an empty value.
func orNull(s string) any {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

// decodeProductName reads the {ar,en} name; nil when absent or unreadable.
func decodeProductName(raw []byte) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	name := map[string]string{}
	if err := json.Unmarshal(raw, &name); err != nil || len(name) == 0 {
		return nil
	}
	return map[string]string{"ar": name["ar"], "en": name["en"]}
}

// syncResults is the status `results` block: the first SyncResultsPerGroup
// rows of each group (linked, needsReview, failed) with the batch counter as
// the count, a `more` flag and the `next` URL of the full list.
func (h *Handler) syncResults(r *http.Request, orgID int64, batch erp.SyncBatch) (map[string]any, error) {
	groups := []struct {
		key, state string
		count      int
	}{
		{"linked", erp.StateLinked, batch.CreatedCount + batch.UpdatedCount + batch.UnchangedCount},
		{"needsReview", "needs_review", batch.NeedsReviewCount},
		{"failed", "failed", batch.FailedCount},
	}
	out := make(map[string]any, len(groups))
	for _, g := range groups {
		rows := []map[string]any{}
		if g.count > 0 {
			items, err := h.svc.BatchItems(r.Context(), orgID, batch.ID, 0, g.state, erp.SyncResultsPerGroup)
			if err != nil {
				return nil, err
			}
			rows = syncItemRows(items)
		}
		out[g.key] = map[string]any{
			"count": g.count,
			"items": rows,
			"more":  g.count > len(rows),
			"next":  "/erp/v1/products/sync/" + batch.PublicID + "/items?state=" + g.state,
		}
	}
	return out, nil
}
